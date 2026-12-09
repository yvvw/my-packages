#!/usr/bin/env python3
"""ImmortalWrt builder."""

from __future__ import annotations

import argparse
import hashlib
import json
import os
import re
import shlex
import shutil
import subprocess
import sys
import tempfile
import tomllib
from dataclasses import dataclass, field
from datetime import date
from pathlib import Path
from typing import Any

# ==============================================================================
# Configuration
# ==============================================================================

BUILD_VERSION = "25.12"
VERSION_REPO_TEMPLATE = "https://dl.openwrt.ai/releases/{version}"

REMOVED_FEEDS = [
    "telephony",
    "video",
]

EXTRA_FEEDS: list[str] = []

DEFAULT_OPTIONS: dict[str, Any] = {
    "build_debug": False,
    "build_packages": [],
}

DEFAULT_VARS: dict[str, str] = {
    "M_NAME": "openwrt",
    "M_PASSWORD": "password",
    "M_LAN_PREFIX": "192.168.1",
    "M_HOME_DOMAIN_SUFFIX": "home.arpa",
    "M_WAN_PROTO": "dhcp",
    "M_WAN_PPPOE_USER": "",
    "M_WAN_PPPOE_PASS": "",
}

DEFAULT_TLS: dict[str, Any] = {
    "enabled": False,
    "ca_cn": "OpenWrt Root CA",
    "ca_org": "OpenWrt",
    "cert_org": "OpenWrt",
}

TLS_CA_DAYS = 36500
TLS_CA_BITS = 4096
TLS_CA_OUT = Path("root/ca.cer")
TLS_CERT_DIR = Path("etc/nginx/conf.d")
TLS_CERT_DAYS = 36500
TLS_CERT_CURVE = "prime256v1"

# ==============================================================================
# Implementation
# ==============================================================================

BUILDER_DIR = Path(__file__).resolve().parent
SHARED_DIR = BUILDER_DIR / "shared"
TARGETS_DIR = BUILDER_DIR / "targets"
TEMPLATE_TARGETS = {"example"}
STATE_FILE_NAME = ".builder-state.json"

SECRET_KEY_MARKERS = ("PASS", "SECRET", "TOKEN")
PLACEHOLDER_RE = re.compile(r"<(M_[A-Za-z0-9_]+)>")
DOMAIN_SUFFIX_RE = re.compile(
    r"^[A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?(?:\.[A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?)*$"
)


def _validate_domain_suffix(value: str) -> str:
    domain = value.strip()
    if not domain or not DOMAIN_SUFFIX_RE.fullmatch(domain):
        raise BuilderError(f"Invalid M_HOME_DOMAIN_SUFFIX: {value!r}")
    return domain


class BuilderError(RuntimeError):
    """Raised when a builder step or validation fails."""


@dataclass
class BuildConfig:
    target: str
    root_dir: Path
    options: dict[str, Any] = field(default_factory=dict)
    variables: dict[str, str] = field(default_factory=dict)
    tls: dict[str, Any] = field(default_factory=dict)
    github_actions: bool = False
    sync: bool = False
    dry_run: bool = False

    @property
    def target_dir(self) -> Path:
        return TARGETS_DIR / self.target

    @property
    def make_env(self) -> dict[str, str]:
        version_code = date.today().strftime("%Y.%m.%d")
        name = self.variables.get("M_NAME", "openwrt")
        env: dict[str, str] = {
            "BUILD_TARGET": self.target,
            "BUILD_VERSION": BUILD_VERSION,
            "CONFIG_VERSION_NUMBER": BUILD_VERSION,
            "CONFIG_VERSION_CODE": version_code,
            "CONFIG_VERSION_DIST": name,
            "CONFIG_VERSION_MANUFACTURER": f"{name} {BUILD_VERSION}",
            "CONFIG_VERSION_REPO": VERSION_REPO_TEMPLATE.format(version=BUILD_VERSION),
            "GITHUB_ACTIONS": "true" if self.github_actions else "false",
        }
        env.update(self.variables)
        return env


def log(msg: str) -> None:
    print(f"==> {msg}", flush=True)


def warn(msg: str) -> None:
    print(f"Warning: {msg}", file=sys.stderr, flush=True)


def parse_bool(value: Any) -> bool:
    if isinstance(value, bool):
        return value
    if isinstance(value, (int, float)):
        return bool(value)
    text = str(value).strip().lower()
    if text in ("1", "true", "yes", "on"):
        return True
    if text in ("0", "false", "no", "off", ""):
        return False
    raise BuilderError(f"Invalid boolean value: {value!r}")


def parse_str_list(value: Any) -> list[str]:
    if value is None:
        return []
    if isinstance(value, list):
        return [str(item).strip() for item in value if str(item).strip()]
    if isinstance(value, str):
        return [part for part in re.split(r"[\s,]+", value.strip()) if part]
    raise BuilderError(f"Invalid list value: {value!r}")


def _render_placeholders(text: str, variables: dict[str, str], source: Path | str) -> str:
    rendered = PLACEHOLDER_RE.sub(lambda m: variables.get(m.group(1), m.group(0)), text)
    unresolved = sorted(set(PLACEHOLDER_RE.findall(rendered)))
    if unresolved:
        warn(f"Unresolved placeholder(s) {unresolved} in {source}")
    return rendered


def mask_value(key: str, value: Any) -> Any:
    upper_key = key.upper()
    if any(marker in upper_key for marker in SECRET_KEY_MARKERS) and value:
        return "******"
    return value


def load_toml_file(path: Path) -> dict[str, Any]:
    return tomllib.loads(path.read_text(encoding="utf-8"))


def apply_toml_layer(
    data: dict[str, Any],
    options: dict[str, Any],
    variables: dict[str, str],
    tls: dict[str, Any],
) -> None:
    opt_sec = data.get("options")
    if isinstance(opt_sec, dict):
        for key, val in opt_sec.items():
            if key not in DEFAULT_OPTIONS:
                raise BuilderError(f"Unknown option in settings.toml: {key}")
            if isinstance(DEFAULT_OPTIONS[key], bool):
                options[key] = parse_bool(val)
            elif isinstance(DEFAULT_OPTIONS[key], list):
                options[key] = parse_str_list(val)
            else:
                options[key] = val

    var_sec = data.get("vars")
    if isinstance(var_sec, dict):
        for key, val in var_sec.items():
            norm_key = key if key.startswith("M_") else f"M_{key.upper()}"
            variables[norm_key] = str(val)

    tls_sec = data.get("tls")
    if isinstance(tls_sec, dict):
        for key, val in tls_sec.items():
            if key not in DEFAULT_TLS:
                raise BuilderError(f"Unknown tls option in settings.toml: {key}")
            if isinstance(DEFAULT_TLS[key], bool):
                tls[key] = parse_bool(val)
            else:
                tls[key] = str(val).strip()


def list_targets(include_templates: bool = False) -> list[str]:
    if not TARGETS_DIR.is_dir():
        return []
    return sorted(
        p.name
        for p in TARGETS_DIR.iterdir()
        if p.is_dir()
        and not p.name.startswith(".")
        and (include_templates or p.name not in TEMPLATE_TARGETS)
    )


def validate_root_dir(root_dir: Path) -> None:
    if not (root_dir / "feeds.conf.default").is_file() or not (root_dir / "scripts" / "feeds").is_file():
        raise BuilderError(
            f"'{root_dir}' is not an ImmortalWrt/OpenWrt root directory "
            "(missing feeds.conf.default or scripts/feeds)"
        )


def resolve_target(target: str) -> str:
    target_dir = TARGETS_DIR / target
    if not target_dir.is_dir():
        available = ", ".join(list_targets(include_templates=True)) or "(none)"
        raise BuilderError(f"Target '{target}' not found under {TARGETS_DIR}. Available: {available}")
    return target


def load_config(
    target: str,
    root_dir: Path,
    args: argparse.Namespace,
) -> BuildConfig:
    options: dict[str, Any] = {
        k: list(v) if isinstance(v, list) else v for k, v in DEFAULT_OPTIONS.items()
    }
    variables: dict[str, str] = dict(DEFAULT_VARS)
    tls: dict[str, Any] = dict(DEFAULT_TLS)

    target_dir = TARGETS_DIR / target
    toml_path = target_dir / "settings.toml"
    local_toml_path = target_dir / "settings.local.toml"

    if toml_path.is_file():
        apply_toml_layer(load_toml_file(toml_path), options, variables, tls)

    if local_toml_path.is_file():
        apply_toml_layer(load_toml_file(local_toml_path), options, variables, tls)

    variables["M_HOME_DOMAIN_SUFFIX"] = _validate_domain_suffix(
        variables.get("M_HOME_DOMAIN_SUFFIX", "")
    )

    if tls.get("enabled"):
        for key, val in list(tls.items()):
            if isinstance(val, str):
                tls[key] = _render_placeholders(val, variables, f"tls.{key}")

    if getattr(args, "debug", False):
        options["build_debug"] = True

    github_actions = parse_bool(os.environ.get("GITHUB_ACTIONS", "false"))

    return BuildConfig(
        target=target,
        root_dir=root_dir,
        options=options,
        variables=variables,
        tls=tls,
        github_actions=github_actions,
        sync=bool(getattr(args, "sync", False)),
        dry_run=bool(getattr(args, "dry_run", False)),
    )


def run_cmd(
    cmd: list[str],
    *,
    cwd: Path,
    env: dict[str, str] | None = None,
    dry_run: bool = False,
    check: bool = True,
    capture: bool = False,
    quiet: bool = False,
) -> subprocess.CompletedProcess[str]:
    if dry_run:
        log(f"[dry-run] ({cwd}) {shlex.join(cmd)}")
        return subprocess.CompletedProcess(cmd, 0, stdout="", stderr="")

    merged_env = os.environ.copy()
    if env:
        merged_env.update(env)

    stdout = subprocess.DEVNULL if quiet and not capture else (subprocess.PIPE if capture else None)
    stderr = subprocess.DEVNULL if quiet and not capture else (subprocess.PIPE if capture else None)

    return subprocess.run(
        cmd,
        cwd=str(cwd),
        env=merged_env,
        check=check,
        text=True,
        stdout=stdout,
        stderr=stderr,
    )


def git_toplevel(path: Path) -> Path | None:
    res = subprocess.run(
        ["git", "rev-parse", "--show-toplevel"],
        cwd=str(path),
        text=True,
        stdout=subprocess.PIPE,
        stderr=subprocess.DEVNULL,
    )
    if res.returncode != 0:
        return None
    return Path(res.stdout.strip()).resolve()


def git_head(repo_dir: Path) -> str | None:
    res = subprocess.run(
        ["git", "rev-parse", "HEAD"],
        cwd=str(repo_dir),
        text=True,
        stdout=subprocess.PIPE,
        stderr=subprocess.DEVNULL,
    )
    if res.returncode != 0:
        return None
    return res.stdout.strip() or None


def git_changed_files(repo_dir: Path, old_rev: str | None, new_rev: str | None) -> list[str]:
    if not old_rev or not new_rev or old_rev == new_rev:
        return []
    res = subprocess.run(
        ["git", "diff", "--name-only", old_rev, new_rev],
        cwd=str(repo_dir),
        text=True,
        stdout=subprocess.PIPE,
        stderr=subprocess.DEVNULL,
    )
    if res.returncode != 0:
        return []
    return [line.strip() for line in res.stdout.splitlines() if line.strip()]


def get_feed_heads(root_dir: Path, configured_feeds: set[str]) -> dict[str, str]:
    heads: dict[str, str] = {}
    feeds_dir = root_dir / "feeds"
    if not feeds_dir.is_dir():
        return heads
    for feed in sorted(configured_feeds):
        feed_dir = feeds_dir / feed
        if feed_dir.is_dir() and (feed_dir / ".git").exists():
            rev = git_head(feed_dir)
            if rev:
                heads[feed] = rev
    return heads


def base_files_signature(cfg: BuildConfig) -> str:
    env = cfg.make_env
    keys = (
        "CONFIG_VERSION_NUMBER",
        "CONFIG_VERSION_CODE",
        "CONFIG_VERSION_DIST",
        "CONFIG_VERSION_MANUFACTURER",
        "CONFIG_VERSION_REPO",
    )
    payload = "\0".join(f"{k}={env.get(k, '')}" for k in keys)
    return hashlib.sha256(payload.encode("utf-8")).hexdigest()


def remove_path(path: Path, dry_run: bool = False) -> None:
    if not path.exists() and not path.is_symlink():
        return
    if dry_run:
        log(f"[dry-run] rm -rf {path}")
        return
    if path.is_symlink() or path.is_file():
        path.unlink()
    else:
        shutil.rmtree(path)


def setup_git_excludes(root_dir: Path, dry_run: bool = False) -> None:
    repo_root = git_toplevel(root_dir)
    if repo_root is None:
        return
    res = subprocess.run(
        ["git", "rev-parse", "--git-path", "info/exclude"],
        cwd=str(root_dir),
        text=True,
        stdout=subprocess.PIPE,
        stderr=subprocess.DEVNULL,
    )
    if res.returncode != 0:
        return
    exclude_path = Path(res.stdout.strip())
    if not exclude_path.is_absolute():
        exclude_path = (root_dir / exclude_path).resolve()

    patterns = ["/.pc/", f"/{STATE_FILE_NAME}"]
    try:
        builder_rel = BUILDER_DIR.relative_to(repo_root).as_posix()
        patterns.append(f"/{builder_rel}/")
    except ValueError:
        pass

    if dry_run:
        log(f"[dry-run] ensure git excludes {patterns} in {exclude_path}")
        return

    exclude_path.parent.mkdir(parents=True, exist_ok=True)
    existing = exclude_path.read_text(encoding="utf-8").splitlines() if exclude_path.is_file() else []
    missing = [pat for pat in patterns if pat not in existing]
    if missing:
        prefix = "\n" if existing and not exclude_path.read_text(encoding="utf-8").endswith("\n") else ""
        with exclude_path.open("a", encoding="utf-8") as fh:
            if prefix:
                fh.write(prefix)
            for pat in missing:
                fh.write(f"{pat}\n")


def reset_feeds(root_dir: Path, dry_run: bool = False) -> None:
    feeds_dir = root_dir / "feeds"
    if not feeds_dir.is_dir():
        return
    for feed_dir in sorted(feeds_dir.iterdir()):
        if feed_dir.is_dir() and (feed_dir / ".git").exists():
            run_cmd(["git", "-C", str(feed_dir), "reset", "--hard", "HEAD"], cwd=root_dir, dry_run=dry_run)
            run_cmd(["git", "-C", str(feed_dir), "clean", "-fd"], cwd=root_dir, dry_run=dry_run)


CLEAN_PATHS = (
    "build_dir",
    "staging_dir",
    "bin",
    "tmp",
    "logs",
    ".pc",
    "files",
    "feeds.conf",
    ".config",
    ".config.old",
    ".toolchain_build_ver",
    "package/feeds",
    STATE_FILE_NAME,
)


def _remove_feed_indexes(root_dir: Path, dry_run: bool = False) -> None:
    feeds_dir = root_dir / "feeds"
    if not feeds_dir.is_dir():
        return
    for entry in sorted(feeds_dir.iterdir()):
        if entry.name.endswith((".index", ".targetindex", ".tmp")):
            remove_path(entry, dry_run=dry_run)


def _remove_globs(root_dir: Path, patterns: tuple[str, ...], dry_run: bool = False) -> None:
    for pattern in patterns:
        for match in sorted(root_dir.glob(pattern)):
            remove_path(match, dry_run=dry_run)


def load_state(root_dir: Path) -> dict[str, Any]:
    state_path = root_dir / STATE_FILE_NAME
    if not state_path.is_file():
        return {}
    try:
        data = json.loads(state_path.read_text(encoding="utf-8"))
        return data if isinstance(data, dict) else {}
    except (OSError, json.JSONDecodeError) as exc:
        warn(f"Failed to read {state_path}; ignoring stale state ({exc})")
        return {}


def save_state(root_dir: Path, state: dict[str, Any], dry_run: bool = False) -> None:
    state_path = root_dir / STATE_FILE_NAME
    if dry_run:
        log(f"[dry-run] write {state_path}")
        return
    state_path.write_text(json.dumps(state, indent=2, sort_keys=True) + "\n", encoding="utf-8")


def clean_workspace(root_dir: Path, *, dry_run: bool = False) -> None:
    """Clean all build caches and reset working trees while preserving dl/ and cloned feeds."""
    validate_root_dir(root_dir)
    log("Cleaning all build caches and resetting working trees (preserving dl/ and cloned feeds)...")
    repo_root = git_toplevel(root_dir)
    clean_args = ["git", "clean", "-fd"]
    if repo_root is not None:
        try:
            builder_rel = BUILDER_DIR.relative_to(repo_root).as_posix()
            clean_args.extend(["-e", f"/{builder_rel}"])
        except ValueError:
            pass

    if repo_root is not None:
        run_cmd(["git", "reset", "--hard", "HEAD"], cwd=root_dir, dry_run=dry_run)
        run_cmd(clean_args, cwd=root_dir, dry_run=dry_run)
    else:
        warn(f"'{root_dir}' is not a git repository; skipping git reset/clean")

    reset_feeds(root_dir, dry_run=dry_run)
    _remove_feed_indexes(root_dir, dry_run=dry_run)
    for rel_path in CLEAN_PATHS:
        remove_path(root_dir / rel_path, dry_run=dry_run)


def setup_feeds_conf(root_dir: Path, dry_run: bool = False) -> tuple[str, set[str]]:
    """Generate feeds.conf from feeds.conf.default without modifying tracked files."""
    default_conf = root_dir / "feeds.conf.default"
    target_conf = root_dir / "feeds.conf"
    lines = default_conf.read_text(encoding="utf-8").splitlines()

    removed_pattern = (
        re.compile("|".join(re.escape(feed) for feed in REMOVED_FEEDS))
        if REMOVED_FEEDS
        else None
    )
    filtered = [
        line for line in lines
        if removed_pattern is None or not removed_pattern.search(line)
    ]

    for extra in EXTRA_FEEDS:
        if extra not in filtered:
            filtered.append(extra)

    configured_feeds: set[str] = set()
    for line in filtered:
        stripped = line.strip()
        if not stripped or stripped.startswith("#"):
            continue
        parts = stripped.split()
        if len(parts) >= 2:
            configured_feeds.add(parts[1])

    content = "\n".join(filtered) + "\n"
    feeds_hash = hashlib.sha256(content.encode("utf-8")).hexdigest()

    if not (target_conf.is_file() and target_conf.read_text(encoding="utf-8") == content):
        if dry_run:
            log(f"[dry-run] write {target_conf} (removed={REMOVED_FEEDS}, extra={len(EXTRA_FEEDS)})")
        else:
            target_conf.write_text(content, encoding="utf-8")

    return feeds_hash, configured_feeds


def _discover_managed_packages(state: dict[str, Any]) -> set[str]:
    managed: set[str] = set(str(p) for p in state.get("custom_packages", []) if p)
    pkg_roots = [SHARED_DIR / "packages"]
    if TARGETS_DIR.is_dir():
        pkg_roots.extend(t / "packages" for t in TARGETS_DIR.iterdir() if t.is_dir())
    for pkg_root in pkg_roots:
        if pkg_root.is_dir():
            for entry in pkg_root.iterdir():
                if entry.is_dir() and not entry.name.startswith("."):
                    managed.add(entry.name)
    return managed


def _dir_digest(path: Path) -> str:
    hasher = hashlib.sha256()
    for entry in sorted(path.rglob("*")):
        rel = entry.relative_to(path).as_posix().encode("utf-8")
        hasher.update(rel)
        hasher.update(b"\0")
        if entry.is_symlink():
            hasher.update(b"L")
            hasher.update(os.readlink(entry).encode("utf-8"))
        elif entry.is_dir():
            hasher.update(b"D")
        elif entry.is_file():
            mode = entry.stat().st_mode & 0o111
            hasher.update(f"F:{mode:o}:".encode("utf-8"))
            hasher.update(entry.read_bytes())
        hasher.update(b"\0")
    return hasher.hexdigest()


def sync_custom_packages(cfg: BuildConfig, state: dict[str, Any]) -> bool:
    """Sync custom packages for the current target and remove packages from other targets."""
    packages = list(cfg.options["build_packages"])
    selected = set(packages)
    managed = _discover_managed_packages(state)
    changed = False

    for stale_pkg in sorted(managed - selected):
        stale_dst = cfg.root_dir / "package" / stale_pkg
        if stale_dst.exists() or stale_dst.is_symlink():
            log(f"Removing custom package not enabled for {cfg.target}: {stale_pkg}")
            remove_path(stale_dst, dry_run=cfg.dry_run)
            changed = True

    feeds_pkg_root = cfg.root_dir / "package" / "feeds"
    for pkg in packages:
        dst_pkg = cfg.root_dir / "package" / pkg

        if feeds_pkg_root.is_dir():
            for feed_subdir in feeds_pkg_root.iterdir():
                if feed_subdir.is_dir():
                    feed_pkg = feed_subdir / pkg
                    if feed_pkg.exists() or feed_pkg.is_symlink():
                        remove_path(feed_pkg, dry_run=cfg.dry_run)
                        changed = True

        src_pkg: Path | None = None
        for source_root in (cfg.target_dir / "packages", SHARED_DIR / "packages"):
            candidate = source_root / pkg
            if candidate.is_dir():
                src_pkg = candidate
                break

        if src_pkg is None:
            warn(f"package '{pkg}' not found in shared/packages or targets/{cfg.target}/packages")
            continue

        if dst_pkg.is_dir() and not dst_pkg.is_symlink() and _dir_digest(src_pkg) == _dir_digest(dst_pkg):
            continue

        remove_path(dst_pkg, dry_run=cfg.dry_run)
        if cfg.dry_run:
            log(f"[dry-run] copy package {src_pkg} -> {dst_pkg}")
        else:
            shutil.copytree(src_pkg, dst_pkg, symlinks=True)
        changed = True

    prev_packages = sorted(str(p) for p in state.get("custom_packages", []))
    return changed or prev_packages != sorted(packages)


def _find_stale_feed_paths(root_dir: Path, configured_feeds: set[str]) -> list[Path]:
    stale: list[Path] = []
    feeds_dir = root_dir / "feeds"
    if feeds_dir.is_dir():
        for entry in sorted(feeds_dir.iterdir()):
            if entry.name.startswith(".") or entry.name == "base":
                continue
            base_name = entry.name
            for suffix in (".targetindex", ".index", ".tmp"):
                if base_name.endswith(suffix):
                    base_name = base_name[: -len(suffix)]
                    break
            if base_name not in configured_feeds:
                stale.append(entry)

    feeds_pkg_root = root_dir / "package" / "feeds"
    if feeds_pkg_root.is_dir():
        for entry in sorted(feeds_pkg_root.iterdir()):
            if entry.name not in configured_feeds:
                stale.append(entry)
    return stale


def needs_feeds_sync(
    cfg: BuildConfig,
    state: dict[str, Any],
    feeds_hash: str,
    configured_feeds: set[str],
) -> bool:
    feeds_dir = cfg.root_dir / "feeds"
    if not feeds_dir.is_dir():
        return True
    if state.get("feeds_hash") != feeds_hash:
        return True
    return bool(_find_stale_feed_paths(cfg.root_dir, configured_feeds))


def install_feeds(
    cfg: BuildConfig,
    configured_feeds: set[str],
    *,
    force: bool,
    invalidate_tmp: bool,
) -> None:
    for stale_path in _find_stale_feed_paths(cfg.root_dir, configured_feeds):
        log(f"Removing stale feed entry: {stale_path.relative_to(cfg.root_dir)}")
        remove_path(stale_path, dry_run=cfg.dry_run)

    if not force:
        if invalidate_tmp:
            remove_path(cfg.root_dir / "tmp", dry_run=cfg.dry_run)
        return

    log("Updating and installing feeds (incremental)...")
    reset_feeds(cfg.root_dir, dry_run=cfg.dry_run)
    _remove_feed_indexes(cfg.root_dir, dry_run=cfg.dry_run)
    remove_path(cfg.root_dir / "package" / "feeds", dry_run=cfg.dry_run)
    remove_path(cfg.root_dir / "tmp", dry_run=cfg.dry_run)

    run_cmd(["./scripts/feeds", "update", "-a"], cwd=cfg.root_dir, dry_run=cfg.dry_run)
    run_cmd(["./scripts/feeds", "install", "-a"], cwd=cfg.root_dir, dry_run=cfg.dry_run)


def _iter_series_patches(series_file: Path) -> list[str]:
    if not series_file.is_file():
        return []
    entries: list[str] = []
    for line in series_file.read_text(encoding="utf-8").splitlines():
        stripped = line.split("#", 1)[0].strip()
        if stripped:
            entries.append(stripped.split()[0])
    return entries


def compute_series_digest(patches_dir: Path, series_name: str) -> str | None:
    series_file = patches_dir / series_name
    patch_names = _iter_series_patches(series_file)
    if not patch_names:
        return None
    hasher = hashlib.sha256()
    hasher.update(str(patches_dir).encode("utf-8"))
    hasher.update(b"\0")
    hasher.update(series_name.encode("utf-8"))
    hasher.update(b"\0")
    hasher.update(series_file.read_bytes())
    for patch_name in patch_names:
        hasher.update(b"\0")
        hasher.update(patch_name.encode("utf-8"))
        hasher.update(b"\0")
        patch_path = patches_dir / patch_name
        if patch_path.is_file():
            hasher.update(patch_path.read_bytes())
        else:
            hasher.update(b"<MISSING>")
    return hasher.hexdigest()


def pop_patch_stage(
    root_dir: Path,
    stage_key: str,
    stage_meta: dict[str, Any] | None,
    *,
    dry_run: bool = False,
) -> None:
    pc_dir = root_dir / ".pc" / stage_key
    if not pc_dir.is_dir():
        return

    if stage_meta and stage_meta.get("patches_dir") and stage_meta.get("series_name"):
        quilt_env = {
            "QUILT_PC": f".pc/{stage_key}",
            "QUILT_PATCHES": str(stage_meta["patches_dir"]),
            "QUILT_SERIES": str(stage_meta["series_name"]),
        }
        log(f"Reverting {stage_key} patches...")
        if dry_run:
            run_cmd(["quilt", "pop", "-a"], cwd=root_dir, env=quilt_env, dry_run=True)
        else:
            run_cmd(["quilt", "pop", "-a"], cwd=root_dir, env=quilt_env, check=False)
            applied = run_cmd(
                ["quilt", "applied"],
                cwd=root_dir,
                env=quilt_env,
                check=False,
                capture=True,
            )
            if (applied.stdout or "").strip():
                raise BuilderError(f"Failed reverting {stage_key} patches")

    remove_path(pc_dir, dry_run=dry_run)


def pop_all_recorded_patches(root_dir: Path, state: dict[str, Any], *, dry_run: bool = False) -> None:
    recorded = state.get("patches", {})
    if not isinstance(recorded, dict):
        recorded = {}
    for stage_key in ("target-diy", "shared-diy", "target-fix", "shared-fix"):
        meta = recorded.get(stage_key)
        pop_patch_stage(root_dir, stage_key, meta if isinstance(meta, dict) else None, dry_run=dry_run)


def apply_patch_series(
    root_dir: Path,
    workdir: Path,
    patch_type: str,
    scope: str,
    *,
    dry_run: bool = False,
) -> None:
    patches_dir = workdir / "patches"
    series_name = f"{patch_type}-series"
    series_file = patches_dir / series_name
    if not _iter_series_patches(series_file):
        return

    pc_rel = f".pc/{scope}-{patch_type}"
    quilt_env = {
        "QUILT_PC": pc_rel,
        "QUILT_PATCHES": str(patches_dir),
        "QUILT_SERIES": series_name,
    }

    log(f"Applying {scope} {patch_type} patches...")
    if dry_run:
        run_cmd(["quilt", "push", "-a"], cwd=root_dir, env=quilt_env, dry_run=True)
        return

    res = run_cmd(["quilt", "push", "-a"], cwd=root_dir, env=quilt_env, check=False)
    if res.returncode == 0:
        return

    unapplied = run_cmd(
        ["quilt", "unapplied"],
        cwd=root_dir,
        env=quilt_env,
        check=False,
        capture=True,
    )
    if not (unapplied.stdout or "").strip():
        return

    raise BuilderError(f"Failed applying {scope} {patch_type} patches ({series_file})")


def apply_all_patches(cfg: BuildConfig, state: dict[str, Any]) -> dict[str, Any]:
    stages = [
        ("shared-fix", SHARED_DIR, "fix", "shared"),
        ("target-fix", cfg.target_dir, "fix", "target"),
        ("shared-diy", SHARED_DIR, "diy", "shared"),
        ("target-diy", cfg.target_dir, "diy", "target"),
    ]
    prev_patches = state.get("patches", {})
    if not isinstance(prev_patches, dict):
        prev_patches = {}

    desired_meta: list[tuple[str, Path, str, str, dict[str, Any] | None]] = []
    earliest_diff_idx: int | None = None

    for idx, (stage_key, workdir, patch_type, scope) in enumerate(stages):
        patches_dir = workdir / "patches"
        series_name = f"{patch_type}-series"
        digest = compute_series_digest(patches_dir, series_name)
        meta: dict[str, Any] | None = (
            {
                "patches_dir": str(patches_dir),
                "series_name": series_name,
                "digest": digest,
            }
            if digest is not None
            else None
        )
        desired_meta.append((stage_key, workdir, patch_type, scope, meta))

        prev_meta = prev_patches.get(stage_key)
        pc_exists = (cfg.root_dir / ".pc" / stage_key).is_dir()
        if meta is None:
            if prev_meta is not None or pc_exists:
                if earliest_diff_idx is None:
                    earliest_diff_idx = idx
        else:
            if prev_meta != meta or not pc_exists:
                if earliest_diff_idx is None:
                    earliest_diff_idx = idx

    if earliest_diff_idx is not None:
        for idx in range(len(stages) - 1, earliest_diff_idx - 1, -1):
            stage_key = stages[idx][0]
            prev_meta = prev_patches.get(stage_key)
            pop_patch_stage(
                cfg.root_dir,
                stage_key,
                prev_meta if isinstance(prev_meta, dict) else None,
                dry_run=cfg.dry_run,
            )

        for idx in range(earliest_diff_idx, len(stages)):
            _, workdir, patch_type, scope, _ = desired_meta[idx]
            apply_patch_series(cfg.root_dir, workdir, patch_type, scope, dry_run=cfg.dry_run)

    if cfg.dry_run:
        log("[dry-run] clean *.rej and *.orig under feeds/, package/, target/")
    else:
        for subdir_name in ("feeds", "package", "target"):
            subdir = cfg.root_dir / subdir_name
            if not subdir.is_dir():
                continue
            for ext in ("*.rej", "*.orig"):
                for file_path in subdir.rglob(ext):
                    if file_path.is_file():
                        file_path.unlink()

    return {
        stage_key: meta
        for stage_key, _, _, _, meta in desired_meta
        if meta is not None
    }


def _copy_and_render_file(src: Path, dst: Path, variables: dict[str, str]) -> None:
    dst.parent.mkdir(parents=True, exist_ok=True)
    raw = src.read_bytes()
    try:
        text = raw.decode("utf-8")
    except UnicodeDecodeError:
        shutil.copy2(src, dst)
        return

    rendered = _render_placeholders(text, variables, src)
    dst.write_bytes(rendered.encode("utf-8"))
    shutil.copystat(src, dst)


def _validate_tls_value(key: str, value: str, *, allow_empty: bool = False) -> str:
    if "\n" in value or "\r" in value:
        raise BuilderError(f"tls.{key} must not contain newline characters")
    if not allow_empty and not value:
        raise BuilderError(f"tls.{key} must not be empty")
    return value


def _render_openssl_conf(
    cn: str,
    org: str,
    *,
    is_ca: bool = False,
    san: list[str] | None = None,
) -> str:
    lines = [
        "[req]",
        "prompt = no",
        "distinguished_name = dn",
    ]
    if is_ca:
        lines.append("x509_extensions = v3_ca")

    lines.extend(["", "[dn]", f"CN = {cn}"])
    if org:
        lines.append(f"O = {org}")

    if is_ca:
        lines.extend([
            "",
            "[v3_ca]",
            "subjectKeyIdentifier = hash",
            "basicConstraints = critical, CA:TRUE",
            "keyUsage = critical, keyCertSign, cRLSign",
        ])
    else:
        lines.extend([
            "",
            "[v3_server]",
            "basicConstraints = critical, CA:FALSE",
            "keyUsage = critical, digitalSignature",
            "extendedKeyUsage = serverAuth",
            "subjectKeyIdentifier = hash",
            "authorityKeyIdentifier = keyid,issuer",
            f"subjectAltName = {', '.join(san or ())}",
        ])

    return "\n".join(lines) + "\n"


def _run_openssl(args: list[str], cwd: Path) -> None:
    res = run_cmd(["openssl", *args], cwd=cwd, check=False, capture=True)
    if res.returncode != 0:
        detail = (res.stderr or res.stdout or "").strip()
        raise BuilderError(f"openssl {' '.join(args[:2])} failed: {detail}")


def prepare_tls_certs(cfg: BuildConfig, dest_root: Path) -> None:
    """Generate ephemeral CA and signed server certificate into the rootfs overlay."""
    if not cfg.tls.get("enabled"):
        return

    domain = _validate_domain_suffix(cfg.variables.get("M_HOME_DOMAIN_SUFFIX", ""))
    cert_cn = f"*.{domain}"
    cert_san = [f"DNS:*.{domain}", f"DNS:{domain}"]
    cert_out = TLS_CERT_DIR / f"{domain}.crt"
    key_out = TLS_CERT_DIR / f"{domain}.key"

    ca_cn = _validate_tls_value("ca_cn", cfg.tls["ca_cn"])
    ca_org = _validate_tls_value("ca_org", cfg.tls["ca_org"], allow_empty=True)
    cert_org = _validate_tls_value("cert_org", cfg.tls["cert_org"], allow_empty=True)
    sysupgrade_script = dest_root / "etc" / "uci-defaults" / f"99-tls-sysupgrade-{cfg.target}"

    if cfg.dry_run:
        log(
            "[dry-run] generate ephemeral CA "
            f"(CN={ca_cn!r}, rsa:{TLS_CA_BITS}, {TLS_CA_DAYS}d) "
            f"-> {dest_root / TLS_CA_OUT}"
        )
        log(
            "[dry-run] generate signed server cert "
            f"(CN={cert_cn!r}, {TLS_CERT_CURVE}, {TLS_CERT_DAYS}d, "
            f"SAN={cert_san}) -> {dest_root / cert_out}, {dest_root / key_out}"
        )
        log(f"[dry-run] write {sysupgrade_script}")
        return

    if not shutil.which("openssl"):
        raise BuilderError("openssl not found in PATH")

    log(f"Generating ephemeral CA and TLS certificate for {cfg.target} ({cert_cn})...")
    with tempfile.TemporaryDirectory(prefix="immortalwrt-tls-") as tmpdir_str:
        tmpdir = Path(tmpdir_str)
        ca_cnf = tmpdir / "ca.cnf"
        ca_key = tmpdir / "ca.key"
        ca_cer = tmpdir / "ca.cer"
        server_cnf = tmpdir / "server.cnf"
        server_key = tmpdir / "server.key"
        server_csr = tmpdir / "server.csr"
        server_crt = tmpdir / "server.crt"

        ca_cnf.write_text(_render_openssl_conf(ca_cn, ca_org, is_ca=True), encoding="utf-8")
        _run_openssl(
            [
                "req", "-x509", "-new", "-nodes",
                "-newkey", f"rsa:{TLS_CA_BITS}",
                "-sha256",
                "-days", str(TLS_CA_DAYS),
                "-config", str(ca_cnf),
                "-keyout", str(ca_key),
                "-out", str(ca_cer),
            ],
            cwd=tmpdir,
        )

        _run_openssl(
            [
                "genpkey", "-algorithm", "EC",
                "-pkeyopt", f"ec_paramgen_curve:{TLS_CERT_CURVE}",
                "-out", str(server_key),
            ],
            cwd=tmpdir,
        )

        server_cnf.write_text(
            _render_openssl_conf(cert_cn, cert_org, is_ca=False, san=cert_san),
            encoding="utf-8",
        )
        _run_openssl(
            ["req", "-new", "-key", str(server_key), "-config", str(server_cnf), "-out", str(server_csr)],
            cwd=tmpdir,
        )
        _run_openssl(
            [
                "x509", "-req",
                "-in", str(server_csr),
                "-CA", str(ca_cer),
                "-CAkey", str(ca_key),
                "-CAcreateserial",
                "-sha256",
                "-days", str(TLS_CERT_DAYS),
                "-extfile", str(server_cnf),
                "-extensions", "v3_server",
                "-out", str(server_crt),
            ],
            cwd=tmpdir,
        )

        for src_path, rel_path, mode in (
            (ca_cer, TLS_CA_OUT, 0o644),
            (server_crt, cert_out, 0o644),
            (server_key, key_out, 0o600),
        ):
            dst_path = dest_root / rel_path
            dst_path.parent.mkdir(parents=True, exist_ok=True)
            shutil.copy2(src_path, dst_path)
            os.chmod(dst_path, mode)

    quoted_paths = " ".join(
        shlex.quote(f"/{rel.as_posix()}") for rel in (cert_out, key_out, TLS_CA_OUT)
    )
    script_body = (
        "#!/bin/sh\n"
        "\n"
        'SYSUPGRADE_CONF="/etc/sysupgrade.conf"\n'
        "\n"
        f"for path in {quoted_paths}; do\n"
        '\tif ! grep -qxF "${path}" "${SYSUPGRADE_CONF}" 2>/dev/null; then\n'
        '\t\tprintf \'%s\\n\' "${path}" >>"${SYSUPGRADE_CONF}"\n'
        "\tfi\n"
        "done\n"
        "\n"
        "exit 0\n"
    )
    sysupgrade_script.parent.mkdir(parents=True, exist_ok=True)
    sysupgrade_script.write_bytes(script_body.encode("utf-8"))
    os.chmod(sysupgrade_script, 0o644)


def prepare_files(cfg: BuildConfig) -> None:
    """Populate OpenWrt's native $(TOPDIR)/files overlay with rendered files."""
    stale_uci_dir = cfg.root_dir / "package" / "base-files" / "files" / "etc" / "uci-defaults"
    if stale_uci_dir.is_dir():
        stale_files = sorted(
            p.name
            for p in stale_uci_dir.iterdir()
            if p.name.endswith("-shared") or p.name.startswith("99-sshkey-")
        )
        if stale_files:
            warn(f"Stale uci-defaults found in {stale_uci_dir}: {stale_files}")

    dest_root = cfg.root_dir / "files"
    remove_path(dest_root, dry_run=cfg.dry_run)
    if not cfg.dry_run:
        dest_root.mkdir(parents=True, exist_ok=True)

    sources = [
        (SHARED_DIR / "files", "shared"),
        (cfg.target_dir / "files", cfg.target),
    ]
    for src_root, suffix in sources:
        if not src_root.is_dir():
            continue
        for src_file in sorted(src_root.rglob("*")):
            if not src_file.is_file():
                continue
            rel = src_file.relative_to(src_root)
            if len(rel.parts) == 3 and rel.parts[:2] == ("etc", "uci-defaults"):
                dst_file = dest_root / "etc" / "uci-defaults" / f"{rel.name}-{suffix}"
            else:
                dst_file = dest_root / rel

            if cfg.dry_run:
                log(f"[dry-run] render {src_file} -> {dst_file}")
            else:
                _copy_and_render_file(src_file, dst_file, cfg.variables)

    prepare_tls_certs(cfg, dest_root)


def make_cmd(cfg: BuildConfig, *targets: str) -> list[str]:
    if cfg.options["build_debug"]:
        return ["make", "-j1", "V=s", *targets]
    threads = os.cpu_count() or 1
    return ["make", f"-j{threads}", *targets]


def merge_config_and_defconfig(cfg: BuildConfig) -> None:
    shared_cfg = SHARED_DIR / ".config"
    target_cfg = cfg.target_dir / ".config"
    out_cfg = cfg.root_dir / ".config"

    parts: list[str] = []
    for cfg_file in (shared_cfg, target_cfg):
        if cfg_file.is_file():
            text = cfg_file.read_text(encoding="utf-8")
            if text and not text.endswith("\n"):
                text += "\n"
            parts.append(text)

    if cfg.dry_run:
        log(f"[dry-run] write merged {out_cfg}")
    else:
        out_cfg.write_text("".join(parts), encoding="utf-8")

    run_cmd(make_cmd(cfg, "defconfig"), cwd=cfg.root_dir, env=cfg.make_env, dry_run=cfg.dry_run, quiet=True)
    if cfg.dry_run:
        log("[dry-run] strip '=m' -> '=n' in .config")
    else:
        stripped = re.sub(r"=m$", "=n", out_cfg.read_text(encoding="utf-8"), flags=re.MULTILINE)
        out_cfg.write_text(stripped, encoding="utf-8")

    run_cmd(make_cmd(cfg, "defconfig"), cwd=cfg.root_dir, env=cfg.make_env, dry_run=cfg.dry_run)

    if cfg.github_actions and not cfg.dry_run and out_cfg.is_file():
        print(out_cfg.read_text(encoding="utf-8"), end="", flush=True)


def sync_upstream(
    cfg: BuildConfig,
    state: dict[str, Any],
    configured_feeds: set[str],
) -> tuple[str, set[str], bool, bool]:
    """Pull latest upstream branch and feeds, selectively invalidating affected caches."""
    pop_all_recorded_patches(cfg.root_dir, state, dry_run=cfg.dry_run)

    old_repo_head = git_head(cfg.root_dir)
    old_feed_heads = get_feed_heads(cfg.root_dir, configured_feeds)

    log("Syncing repository from upstream...")
    upstream = subprocess.run(
        ["git", "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{u}"],
        cwd=str(cfg.root_dir),
        stdout=subprocess.DEVNULL,
        stderr=subprocess.DEVNULL,
    )
    if upstream.returncode == 0:
        run_cmd(["git", "fetch"], cwd=cfg.root_dir, dry_run=cfg.dry_run)
        run_cmd(["git", "reset", "--hard", "@{u}"], cwd=cfg.root_dir, dry_run=cfg.dry_run)
    else:
        run_cmd(["git", "pull", "--ff-only"], cwd=cfg.root_dir, dry_run=cfg.dry_run)

    feeds_hash, configured_feeds = setup_feeds_conf(cfg.root_dir, dry_run=cfg.dry_run)

    for stale_path in _find_stale_feed_paths(cfg.root_dir, configured_feeds):
        log(f"Removing stale feed entry: {stale_path.relative_to(cfg.root_dir)}")
        remove_path(stale_path, dry_run=cfg.dry_run)

    log("Updating feeds incrementally...")
    reset_feeds(cfg.root_dir, dry_run=cfg.dry_run)
    run_cmd(["./scripts/feeds", "update", "-a"], cwd=cfg.root_dir, dry_run=cfg.dry_run)

    if cfg.dry_run:
        log("[dry-run] skipping diff-based cache invalidation inference")
        return feeds_hash, configured_feeds, False, False

    new_repo_head = git_head(cfg.root_dir)
    new_feed_heads = get_feed_heads(cfg.root_dir, configured_feeds)
    changed_files = git_changed_files(cfg.root_dir, old_repo_head, new_repo_head)

    toolchain_changed = any(f.startswith("toolchain/") for f in changed_files)
    tools_changed = any(f.startswith("tools/") for f in changed_files)
    kernel_changed = any(f.startswith(("include/kernel-", "target/linux/")) for f in changed_files)
    meta_changed = any(f.startswith(("package/", "include/", "config/", "rules.mk")) for f in changed_files)
    feeds_changed = (old_feed_heads != new_feed_heads) or not (cfg.root_dir / "package" / "feeds").is_dir()

    tmp_invalidated = False
    feeds_reinstalled = False

    if tools_changed:
        log("Upstream tools/ changed; cleaning host build caches...")
        _remove_globs(cfg.root_dir, ("build_dir/host", "staging_dir/host"), dry_run=cfg.dry_run)

    if toolchain_changed:
        log("Upstream toolchain/ changed; cleaning toolchain and target build caches...")
        _remove_globs(
            cfg.root_dir,
            (
                "build_dir/toolchain-*",
                "staging_dir/toolchain-*",
                ".toolchain_build_ver",
                "build_dir/target-*",
                "staging_dir/target-*",
                "staging_dir/packages",
                "bin/targets/*/*/packages",
                "bin/packages",
                "tmp",
            ),
            dry_run=cfg.dry_run,
        )
        tmp_invalidated = True
    elif kernel_changed:
        log("Upstream kernel/target changed; cleaning kernel and rootfs caches...")
        _remove_globs(
            cfg.root_dir,
            (
                "build_dir/target-*/linux-*",
                "staging_dir/target-*/root-*",
                "tmp",
            ),
            dry_run=cfg.dry_run,
        )
        tmp_invalidated = True

    if feeds_changed:
        log("Feeds updated; refreshing feed links and package index...")
        _remove_feed_indexes(cfg.root_dir, dry_run=cfg.dry_run)
        remove_path(cfg.root_dir / "package" / "feeds", dry_run=cfg.dry_run)
        remove_path(cfg.root_dir / "tmp", dry_run=cfg.dry_run)
        run_cmd(["./scripts/feeds", "install", "-a"], cwd=cfg.root_dir, dry_run=cfg.dry_run)
        feeds_reinstalled = True
        tmp_invalidated = True
    elif meta_changed and not tmp_invalidated:
        log("Upstream package/build metadata changed; refreshing tmp/...")
        remove_path(cfg.root_dir / "tmp", dry_run=cfg.dry_run)
        tmp_invalidated = True

    if not any((tools_changed, toolchain_changed, kernel_changed, feeds_changed, meta_changed)):
        log("Upstream repository and feeds are already up to date; keeping all build caches.")

    return feeds_hash, configured_feeds, feeds_reinstalled, tmp_invalidated


def run_build(cfg: BuildConfig) -> None:
    validate_root_dir(cfg.root_dir)
    state = load_state(cfg.root_dir)

    setup_git_excludes(cfg.root_dir, dry_run=cfg.dry_run)
    feeds_hash, configured_feeds = setup_feeds_conf(cfg.root_dir, dry_run=cfg.dry_run)

    if cfg.sync:
        feeds_hash, configured_feeds, feeds_reinstalled, sync_cleared_tmp = sync_upstream(
            cfg, state, configured_feeds
        )
        state = {**state, "patches": {}}
        packages_changed = sync_custom_packages(cfg, state)
        if not feeds_reinstalled and (
            state.get("feeds_hash") != feeds_hash or not (cfg.root_dir / "feeds").is_dir()
        ):
            install_feeds(cfg, configured_feeds, force=True, invalidate_tmp=True)
        elif packages_changed and not sync_cleared_tmp:
            remove_path(cfg.root_dir / "tmp", dry_run=cfg.dry_run)
    else:
        packages_changed = sync_custom_packages(cfg, state)
        feeds_sync_needed = needs_feeds_sync(cfg, state, feeds_hash, configured_feeds)
        if feeds_sync_needed:
            pop_all_recorded_patches(cfg.root_dir, state, dry_run=cfg.dry_run)
            state = {**state, "patches": {}}
        install_feeds(
            cfg,
            configured_feeds,
            force=feeds_sync_needed,
            invalidate_tmp=packages_changed,
        )

    patches_state = apply_all_patches(cfg, state)

    base_sig = base_files_signature(cfg)
    prev_base_sig = state.get("base_files_sig")
    if prev_base_sig and prev_base_sig != base_sig:
        log("Base-files version metadata changed; refreshing base-files build cache...")
        _remove_globs(cfg.root_dir, ("build_dir/target-*/linux-*/base-files",), dry_run=cfg.dry_run)

    prepare_files(cfg)
    merge_config_and_defconfig(cfg)

    save_state(
        cfg.root_dir,
        {
            "target": cfg.target,
            "feeds_hash": feeds_hash,
            "custom_packages": list(cfg.options["build_packages"]),
            "patches": patches_state,
            "base_files_sig": base_sig,
        },
        dry_run=cfg.dry_run,
    )

    log("Downloading package sources...")
    run_cmd(make_cmd(cfg, "download"), cwd=cfg.root_dir, env=cfg.make_env, dry_run=cfg.dry_run)

    log("Building firmware...")
    run_cmd(make_cmd(cfg), cwd=cfg.root_dir, env=cfg.make_env, dry_run=cfg.dry_run)


def run_show(cfg: BuildConfig) -> None:
    print(f"target: {cfg.target}")
    print(f"root: {cfg.root_dir}")
    print(f"version: {BUILD_VERSION}")
    print(f"removed_feeds: {REMOVED_FEEDS}")
    print(f"extra_feeds: {EXTRA_FEEDS}")
    print("options:")
    for key, val in cfg.options.items():
        print(f"  {key} = {val!r}")
    print("vars:")
    for key, val in cfg.variables.items():
        print(f"  {key} = {mask_value(key, val)!r}")
    print("tls:")
    if cfg.tls.get("enabled"):
        for key, val in cfg.tls.items():
            print(f"  {key} = {val!r}")
    else:
        print("  enabled = False")


def build_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(
        prog="build.py",
        description="ImmortalWrt builder",
    )
    sub = parser.add_subparsers(dest="command", required=True)

    sub.add_parser("list", help="List available targets")

    p_show = sub.add_parser("show", help="Show resolved configuration for a target")
    p_show.add_argument("target", metavar="<target>", help="Target name under builder/targets/")

    p_build = sub.add_parser("build", help="Build firmware (reuses caches across targets automatically)")
    p_build.add_argument("target", metavar="<target>", help="Target name under builder/targets/")
    p_build.add_argument(
        "--sync",
        action="store_true",
        help="Pull latest upstream branch and feeds, invalidating only affected caches",
    )
    p_build.add_argument("--debug", action="store_true", help="Single-thread verbose build (-j1 V=s)")
    p_build.add_argument("--dry-run", action="store_true", help="Print planned actions without making changes")

    p_clean = sub.add_parser(
        "clean",
        help="Clean all build caches and reset working trees (preserves dl/ and cloned feeds)",
    )
    p_clean.add_argument("--dry-run", action="store_true", help="Print planned actions without making changes")

    return parser


def main(argv: list[str] | None = None) -> int:
    parser = build_parser()
    args = parser.parse_args(argv)

    if args.command == "list":
        for name in list_targets():
            print(name)
        return 0

    root_dir = Path.cwd().resolve()

    if args.command == "clean":
        clean_workspace(root_dir, dry_run=bool(getattr(args, "dry_run", False)))
        return 0

    target = resolve_target(args.target)
    cfg = load_config(target, root_dir, args)

    if args.command == "show":
        run_show(cfg)
        return 0

    run_build(cfg)
    return 0


if __name__ == "__main__":
    try:
        raise SystemExit(main())
    except BuilderError as exc:
        print(f"Error: {exc}", file=sys.stderr)
        raise SystemExit(1) from None
    except subprocess.CalledProcessError as exc:
        print(f"Error: command exited with status {exc.returncode}: {shlex.join(exc.cmd)}", file=sys.stderr)
        raise SystemExit(exc.returncode or 1) from None
