# AGENTS.md — ImmortalWrt Builder

Context and architectural reference for AI agents working on `builder/`. Keep changes strictly aligned with the current self-contained Python design and conventions below.

## 1. Overview & Core Principles

- **Self-contained repository**: `builder/` is managed as its own git repository inside the ImmortalWrt root directory (`openwrt-25.12`, `BUILD_VERSION = "25.12"`).
- **Do not pollute the parent ImmortalWrt tree**: Never edit tracked ImmortalWrt or `feeds/` source files directly. Source modifications must go through `quilt` patches under `builder/`. Runtime outputs managed by `build.py` in the parent root (`files/`, `feeds.conf`, `.pc/`, `package/<custom>`, `.builder-state.json`) are excluded via `.git/info/exclude`.
- **Execution root**: Always run `./builder/build.py` from the ImmortalWrt root directory (validated by presence of `feeds.conf.default` and `scripts/feeds`).
- **Zero third-party Python dependencies**: Standard library only (Python 3.11+ with `tomllib`).
- **Minimal firmware images**: All targets unconditionally strip `=m` to `=n` during config merge. Never enable `CONFIG_ALL_NONSHARED=y` or `CONFIG_ALL_KMODS=y`. Only explicitly declared packages are compiled; extras are installed at runtime via `opkg`.
- **Formatting** (`builder/.editorconfig`): UTF-8, LF line endings, trim trailing whitespace, insert final newline; 4-space indent for `.py`, 2-space for `.toml`, tabs for `.sh`, preserve trailing whitespace in `.patch`.

## 2. Directory Layout

```text
builder/
├── AGENTS.md                       # AI agent reference (this file)
├── README.md                       # Basic usage instructions
├── build.py                        # Main CLI & build orchestrator (top-level constants)
├── .editorconfig                   # Formatting rules
├── .gitignore                      # Ignores __pycache__/, *.pyc, *.pyo, .pc/, settings.local.toml
├── shared/                         # Shared configs, patches, packages, and rootfs files
│   ├── .config                     # Shared Kconfig (rootfs=256M, opkg, luci-nginx, bbr, fullcone)
│   ├── patches/
│   │   ├── fix-series              # Stage 1 (shared-fix) quilt series
│   │   ├── fix-build_firewall4.patch
│   │   ├── fix-build_nginx_ssl.patch
│   │   ├── fix-download_timeout.patch
│   │   ├── fix-feeds.patch
│   │   ├── diy-series              # Stage 3 (shared-diy) quilt series
│   │   ├── diy-banner.patch
│   │   ├── diy-remove_uhttpd.patch
│   │   └── diy-version_config.patch
│   ├── packages/                   # Shared custom packages (overridable per target)
│   │   ├── bemfa/                  # Makefile, prepare.sh, files/bemfa.{conf,init}
│   │   └── sing-box/               # Makefile, prepare.sh, files/sing-box.{conf,init}
│   └── files/                      # Shared rootfs overlay
│       └── etc/
│           ├── nginx/
│           │   └── proxy_params.inc      # Shared reverse-proxy headers & timeouts
│           ├── sysctl.d/
│           │   └── 99-net-optimize.conf  # Static sysctl tuning (buffers, conntrack, TCP)
│           └── uci-defaults/       # Shared first-boot scripts (deployed with -shared suffix)
│               ├── 99-bash
│               ├── 99-lan-services
│               ├── 99-optimism
│               ├── 99-optimism-luci-webui
│               ├── 99-optimism-nginx
│               ├── 99-pppoe
│               ├── 99-root-passwd
│               └── 99-z-upgrade-mark
└── targets/                        # Per-device/architecture target definitions
    ├── example/                    # Target template (TEMPLATE_TARGETS={"example"}, hidden in `list`)
    │   ├── .config
    │   ├── settings.toml           # Full default [vars], [options], and [tls] template
    │   └── files/etc/uci-defaults/99-disable-lan-led
    ├── r2s/                        # NanoPi R2S (rockchip/armv8, zram-swap)
    │   ├── .config
    │   ├── settings.toml           # build_packages=["sing-box"], [tls] enabled
    │   ├── files/
    │   │   ├── etc/nginx/          # lan_services.list
    │   │   ├── etc/sysctl.d/       # 99-net-optimize.conf (1GB RAM override)
    │   │   └── etc/uci-defaults/   # 99-disable-lan-led, 99-net-tuning, 99-sshkey
    │   └── install.sh              # Post-flash manual setup script on router
    ├── r5s/                        # NanoPi R5S (rockchip/armv8)
    │   ├── .config
    │   ├── settings.toml           # build_packages=["sing-box", "bemfa"], [tls] enabled
    │   ├── files/
    │   │   ├── etc/nginx/          # lan_services.list
    │   │   └── etc/uci-defaults/   # 99-disable-lan-led, 99-net-tuning, 99-sshkey, 99-static-dhcp
    │   └── install.sh              # Post-flash manual setup script on router
    └── vm/                         # x86_64 generic (GRUB_EFI_IMAGES=y)
        ├── .config                 # Includes irqbalance; trims unused display & legacy/cloud/USB NIC drivers
        ├── settings.toml           # build_packages=["sing-box", "bemfa"], [tls] enabled
        ├── files/
        │   ├── etc/nginx/          # lan_services.list
        │   └── etc/uci-defaults/   # 99-net-tuning, 99-sshkey
        └── install.sh              # Post-flash manual setup script on router
```

Note: No target currently defines `targets/<target>/patches/`, though `build.py` supports `targets/<target>/patches/{fix,diy}-series`.

## 3. CLI Interface

Supported commands:

```sh
./builder/build.py list
./builder/build.py show <target>
./builder/build.py build <target> [--sync] [--debug] [--dry-run]
./builder/build.py clean [--dry-run]
```

- `list`: Lists available non-template targets under `builder/targets/` (excluding `TEMPLATE_TARGETS`).
- `show <target>`: Displays resolved configuration; masks values whose keys contain `PASS`, `SECRET`, or `TOKEN` as `******`.
- `build <target>`: Incremental build with automatic cross-target state isolation and cache reuse. `--sync` pulls upstream repo + feeds and selectively invalidates affected caches; `--debug` runs `make -j1 V=s`; `--dry-run` prints planned commands.
- `clean`: Resets main repo (`git reset --hard HEAD`, `git clean -fd -e /builder`) and `feeds/*`, removes `CLEAN_PATHS` (`build_dir`, `staging_dir`, `bin`, `tmp`, `logs`, `.pc`, `files`, `feeds.conf`, `.config`, `.config.old`, `.toolchain_build_ver`, `package/feeds`, `.builder-state.json`) and `feeds/*.{index,targetindex,tmp}`, while **preserving `dl/` and cloned `feeds/*` repos**.

### CLI Conventions

- Always uses `cwd` as the ImmortalWrt root; `BUILD_VERSION` is configured in `build.py`.
- `build_packages` and `[tls]` are configured in `settings.toml`, not CLI flags.
- Concurrency defaults to `os.cpu_count() or 1` (`-j1 V=s` with `--debug`).
- Only `GITHUB_ACTIONS` is read from the environment (prints resolved `.config` in CI).

## 4. Configuration Layering, Rendering & Version Injection

### 4.1 Configuration Precedence

1. Top-level defaults in `build.py`: `DEFAULT_OPTIONS` (`build_debug=False`, `build_packages=[]`), `DEFAULT_VARS` (`M_NAME`, `M_PASSWORD`, `M_LAN_PREFIX`, `M_HOME_DOMAIN_SUFFIX`, `M_WAN_PROTO`, `M_WAN_PPPOE_USER`, `M_WAN_PPPOE_PASS`), and `DEFAULT_TLS` (`enabled=False`, `ca_cn`, `ca_org`, `cert_org`).
2. `targets/<target>/settings.toml` (`[options]` and `[tls]` reject unknown keys; `[vars]` keys normalize to uppercase `M_*`). When `[tls].enabled` is true, string fields (`ca_cn`, `ca_org`, `cert_org`) also substitute `<M_*>` placeholders. See `targets/example/settings.toml` for all keys with their defaults.
3. `targets/<target>/settings.local.toml` (optional, gitignored).
4. CLI `--debug` sets `options["build_debug"] = True`.

### 4.2 Config Merge & Minimal Stripping

- `merge_config_and_defconfig` concatenates `shared/.config` + `targets/<target>/.config` into `$(TOPDIR)/.config`.
- Always runs silent `make defconfig`, rewrites all `=m` entries to `=n`, and runs `make defconfig` again.

### 4.3 `files/` Overlay Rendering (`prepare_files`)

- Recreates `$(TOPDIR)/files/` cleanly on each build (never writes into `package/base-files`).
- Processes `shared/files/` then `targets/<target>/files/`:
  - Files under `etc/uci-defaults/` are suffixed `-shared` or `-<target>` to avoid collisions.
  - All other paths use target-overrides-shared semantics.
  - UTF-8 text files substitute `<M_*>` placeholders via `PLACEHOLDER_RE` (warns on unresolved `<M_*>`); non-UTF-8 files are copied verbatim.
  - When `[tls].enabled` is true, `prepare_tls_certs` requires host `openssl` in `PATH`, uses fixed `TLS_*` constants (`TLS_CA_DAYS=36500`, `TLS_CA_BITS=4096`, `TLS_CA_OUT=root/ca.cer`, `TLS_CERT_DIR=etc/nginx/conf.d`, `TLS_CERT_CURVE=prime256v1`, `TLS_CERT_DAYS=36500`), and derives `CN` (`*.<M_HOME_DOMAIN_SUFFIX>`), `SAN` (`DNS:*.<M_HOME_DOMAIN_SUFFIX>`, `DNS:<M_HOME_DOMAIN_SUFFIX>`), and output paths (`/etc/nginx/conf.d/<M_HOME_DOMAIN_SUFFIX>.crt`, `/etc/nginx/conf.d/<M_HOME_DOMAIN_SUFFIX>.key`) from `M_HOME_DOMAIN_SUFFIX`: it generates a fresh ephemeral Root CA and signed server certificate/key in a temporary directory (never keeping `ca.key`), writes `/root/ca.cer` (`0644`), `/etc/nginx/conf.d/<M_HOME_DOMAIN_SUFFIX>.crt` (`0644`), and `/etc/nginx/conf.d/<M_HOME_DOMAIN_SUFFIX>.key` (`0600`) into `$(TOPDIR)/files/`, and writes `etc/uci-defaults/99-tls-sysupgrade-<target>` to preserve those paths in `/etc/sysupgrade.conf`.

### 4.4 `make_env` Metadata

`BuildConfig.make_env` passes `BUILD_TARGET`, `BUILD_VERSION`, `CONFIG_VERSION_NUMBER`, `CONFIG_VERSION_CODE` (`YYYY.MM.DD`), `CONFIG_VERSION_DIST`, `CONFIG_VERSION_MANUFACTURER`, `CONFIG_VERSION_REPO` (`https://dl.openwrt.ai/releases/25.12`), `GITHUB_ACTIONS`, and all `M_*` vars to `make`.

## 5. Build Pipeline, State Isolation & Caching

`build.py` tracks state in `$(TOPDIR)/.builder-state.json` (`target`, `feeds_hash`, `custom_packages`, `patches`, `base_files_sig`) and ensures `/.pc/`, `/.builder-state.json`, and `/<builder_rel>/` are listed in `.git/info/exclude`.

### 5.1 Default Build & Cross-Target Switching (No `--sync`)

1. **Feeds**: `setup_feeds_conf` generates `feeds.conf` from `feeds.conf.default` excluding `REMOVED_FEEDS = ["telephony", "video"]` plus `EXTRA_FEEDS = []`. Re-runs `./scripts/feeds update -a` and `install -a` only when `feeds/` is missing, `feeds_hash` changed, or stale feed directories/symlinks exist.
2. **Custom packages (`sync_custom_packages`)**:
   - Discovers all managed packages across `shared/packages/`, `targets/*/packages/`, and `state["custom_packages"]`; deletes packages from `package/` not enabled for the current target (e.g., removes `package/<pkg>` when switching to a target that omits it).
   - Removes colliding symlinks under `package/feeds/*/<pkg>` so `builder` packages (`targets/<target>/packages` > `shared/packages`) take precedence.
   - Compares `_dir_digest` (contents + executable mode bits) and skips copying when unchanged to preserve `mtime` and avoid redundant `Build/Prepare` downloads/rebuilds.
3. **4-stage Quilt patches (`apply_all_patches`)**:
   - Order: `shared-fix` -> `target-fix` -> `shared-diy` -> `target-diy`, each isolated in `QUILT_PC=.pc/<stage>`.
   - Computes SHA256 digests of `series` + patch files; pops in reverse only from the earliest changed stage and re-pushes forward. Unchanged stages are skipped. Removes `*.rej` and `*.orig` under `feeds/`, `package/`, `target/`.
4. **Preserved caches**:
   - `dl/`, `build_dir/host*`, `staging_dir/host*`, `build_dir/toolchain-*`, `staging_dir/toolchain-*`, and arch-isolated `build_dir/target-*`/`staging_dir/target-*` are preserved (targets sharing the same architecture reuse toolchains and common package builds).
   - `build_dir/target-*/linux-*/base-files` is invalidated only when `base_files_sig` changes.
   - `tmp/` is invalidated only when custom package selection or contents change (not on bare target switches).

### 5.2 Upstream Sync (`build <target> --sync`)

`sync_upstream` pops all recorded patches, syncs the main repo (`git fetch && git reset --hard @{u}` or `git pull --ff-only`), regenerates `feeds.conf`, removes stale feeds, resets and incrementally updates feeds (`./scripts/feeds update -a` without deleting `feeds/*` repos), then invalidates caches strictly by `git diff --name-only` and feed HEAD changes:

| Changed Paths / State | Cache Invalidation / Action |
| :--- | :--- |
| `tools/` | Remove `build_dir/host`, `staging_dir/host` |
| `toolchain/` | Remove `build_dir/toolchain-*`, `staging_dir/toolchain-*`, `.toolchain_build_ver`, `build_dir/target-*`, `staging_dir/target-*`, `staging_dir/packages`, `bin/targets/*/*/packages`, `bin/packages`, `tmp` |
| `include/kernel-*` or `target/linux/` | Remove `build_dir/target-*/linux-*`, `staging_dir/target-*/root-*`, `tmp` (unless already wiped by `toolchain/`) |
| Feed git HEADs changed or `package/feeds` missing | Remove `feeds/*.{index,targetindex,tmp}`, `package/feeds`, `tmp`; run `./scripts/feeds install -a` |
| `package/`, `include/`, `config/`, `rules.mk` | Remove `tmp` |
| No upstream changes | Keep all build caches intact |

## 6. Shared Patches, Custom Packages & Init Scripts

### 6.1 `shared/patches/`

- `fix-series`:
  - `fix-build_firewall4.patch`: Updates `luci-app-firewall` depends to `+uci +firewall4` and `luci-app-upnp` depends to `+miniupnpd-nftables`.
  - `fix-build_nginx_ssl.patch`: Switches `luci-nginx`, `nginx-mod-luci`, and `nginx-mod-*` depends to `+nginx-ssl`.
  - `fix-download_timeout.patch`: Increases `scripts/download.pl` curl/wget timeouts from `5` to `10` seconds.
  - `fix-feeds.patch`: Adjusts `include/feeds.mk` (`core` path uses `$(LINUX_VERSION)` for `dl.openwrt.ai` and appends runtime `kiddin9` opkg feed), pins `include/kernel-defaults.mk` `.vermagic` to `1`, and removes `apk` feed rewriting in `99-default-settings-chinese`.
- `diy-series`:
  - `diy-banner.patch`: Replaces default banner with classic OpenWrt ASCII banner.
  - `diy-remove_uhttpd.patch`: Removes `+luci` dependency from `default-settings` (prevents pulling in `uhttpd`).
  - `diy-version_config.patch`: Appends `VERSION_CODE` to `REVISION` and sets `VERSION_DIST_SANITIZED` to `<BUILD_TARGET>-<VERSION_CODE>-<VERSION_DIST>` in `include/version.mk`.

### 6.2 `shared/packages/` (`sing-box`, `bemfa`)

- `Build/Prepare` runs `prepare.sh` to download prebuilt release tarballs from `https://api.github.com/repos/yvvw/my-packages/releases` (`x86_64` -> `amd64`, `aarch64` -> `arm64`); `Build/Compile` is empty.
- `procd` init scripts guard against infinite respawn loops: `sing-box.init` skips when `config` file is missing; `bemfa.init` skips when `token` is empty.

### 6.3 `uci-defaults` & `install.sh`

- **Upgrade guard**: All `uci-defaults` scripts except `99-bash`, `99-optimism-luci-webui`, `99-z-upgrade-mark`, and generated `99-tls-sysupgrade-<target>` check `[ -f "/etc/.upgrade" ] && exit 0` so sysupgrades keeping config are not overwritten.
- **`/etc/sysupgrade.conf` append pitfall (`99-z-upgrade-mark` / `99-tls-sysupgrade-<target>`)**: BusyBox `ash` `echo` without `-e` does not interpret `\n`, and `>` truncates `/etc/sysupgrade.conf`. Keep the current idempotent `printf` + `grep -qxF` + `>>` implementation.
- **Target-specific scripts**: Keep device-specific `uci-defaults` scripts under `targets/<target>/files/etc/uci-defaults/` (e.g., `99-sshkey`, `99-net-tuning`, `99-disable-lan-led`, `99-static-dhcp`) rather than `shared/` when they do not apply to all targets.
- **`targets/<target>/install.sh`**: Manual post-flash router script that sets up runtime service configs, starts `sing-box`/`bemfa`, runs `opkg update`, and installs `zsh` + `oh-my-zsh`.

## 7. Conventions & Caveats

1. **Networking & package trimming**: Native `kmod-tcp-bbr`, `kmod-nft-fullcone`, and `flow_offloading` are enabled (`shared/.config` + `99-optimism`), static sysctl tuning lives in `etc/sysctl.d/99-net-optimize.conf` (overridden for `r2s`), and `packet_steering`/`irqbalance` are configured per target in `99-net-tuning`; do not add `turboacc`. Disable unwanted default packages via `.config` (e.g., `CONFIG_PACKAGE_automount=n`) instead of patching Kconfig `FEATURES`.
2. **Runtime-only `kiddin9` feed**: Keep `kiddin9` configured only as a runtime opkg source in `fix-feeds.patch`, not in `EXTRA_FEEDS`.
3. **Harmless upstream `defconfig` warnings**: Ignore `gst1-plugins-base` missing `libmesa`/`libwayland`/`libgraphene` warnings and `tmp/.config-package.in` `recursive dependency detected!` messages for unselected packages (`dnsdist`, `luci-app-weechat`, `snort3`, `knot-resolver`, `openappid`).
4. **Adding a new target**: Copy `targets/example/` to `targets/<new_target>/`, customize `.config` (shared `CONFIG_TARGET_ROOTFS_PARTSIZE` is `256`), `settings.toml`, and optional `files/`/`install.sh`/`patches/`, then validate with `./builder/build.py show <new_target>` and `./builder/build.py build <new_target> --dry-run`.
