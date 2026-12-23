package selfupgrade

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const (
	DefaultRepo = "yvvw/my-packages"

	releaseTag         = "sing-box"
	checksumsAssetName = "checksums.txt"
)

type Options struct {
	Repo           string
	Token          string
	CurrentVersion string
	Force          bool
	Alpha          bool
	Beta           bool
	Out            io.Writer
}

func resolveToken(explicit string) string {
	for _, candidate := range []string{explicit, os.Getenv("GITHUB_TOKEN")} {
		if trimmed := strings.TrimSpace(candidate); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func Run(ctx context.Context, opts Options) error {
	return run(ctx, opts, defaultReleaseClient(), runtime.GOOS, runtime.GOARCH, "")
}

func run(ctx context.Context, opts Options, client *releaseClient, goos, goarch, targetOverride string) error {
	if opts.Repo == "" {
		opts.Repo = DefaultRepo
	}
	if token := resolveToken(opts.Token); token != "" {
		c := *client
		c.token = token
		client = &c
	}
	out := opts.Out
	if out == nil {
		out = os.Stdout
	}

	switch goarch {
	case "amd64", "arm64":
	default:
		return fmt.Errorf("unsupported architecture: %s", goarch)
	}

	fmt.Fprintln(out, "Checking releases...")
	rel, err := client.fetchRelease(ctx, opts.Repo, releaseTag)
	if err != nil {
		return err
	}

	asset, latestVersion, err := findAsset(rel, goos, goarch)
	if err != nil {
		return err
	}

	shouldUpgrade, msg, err := evaluateUpgrade(opts.CurrentVersion, latestVersion, opts)
	if err != nil {
		return err
	}
	if !shouldUpgrade {
		fmt.Fprintln(out, msg)
		return nil
	}

	localVersion := opts.CurrentVersion
	if localVersion == "" {
		localVersion = "unknown"
	}

	checksumAsset, err := findNamedAsset(rel, checksumsAssetName)
	if err != nil {
		return err
	}

	targetPath := targetOverride
	if targetPath == "" {
		targetPath, err = resolveTargetPath()
		if err != nil {
			return fmt.Errorf("resolve target path failed: %w", err)
		}
	}

	fmt.Fprintf(out, "Upgrading sing-box (%s -> %s)...\n", localVersion, latestVersion)
	fmt.Fprintf(out, "Target binary: %s\n", targetPath)
	fmt.Fprintf(out, "Downloading %s\n", asset.BrowserDownloadURL)

	checksums, err := fetchChecksums(ctx, client.httpClient, checksumAsset, client.token)
	if err != nil {
		return err
	}
	expectedHash, ok := checksums[asset.Name]
	if !ok {
		return fmt.Errorf("checksum for %s not found in %s", asset.Name, checksumsAssetName)
	}

	archivePath, cleanupArchive, err := downloadAndVerify(ctx, client.httpClient, asset, client.token, expectedHash)
	if err != nil {
		return err
	}
	defer cleanupArchive()

	if err := installFromArchive(archivePath, asset.Name, targetPath); err != nil {
		return err
	}

	fmt.Fprintf(out, "Successfully upgraded sing-box to %s\n", latestVersion)
	printRestartHint(out)
	return nil
}

func installFromArchive(archivePath, assetName, targetPath string) error {
	targetDir := filepath.Dir(targetPath)
	tmpFile, err := os.CreateTemp(targetDir, ".sing-box-upgrade-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary file in %s failed: %w", targetDir, err)
	}
	tmpPath := tmpFile.Name()
	defer func() {
		_ = os.Remove(tmpPath)
	}()

	if err := extractBinary(archivePath, assetName, tmpFile); err != nil {
		_ = tmpFile.Close()
		return err
	}
	if err := tmpFile.Chmod(0o755); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("chmod temporary binary failed: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return fmt.Errorf("close temporary file failed: %w", err)
	}

	return replaceBinary(tmpPath, targetPath)
}

func resolveTargetPath() (string, error) {
	execPath, err := os.Executable()
	if err == nil && execPath != "" {
		if evalPath, evalErr := filepath.EvalSymlinks(execPath); evalErr == nil {
			return evalPath, nil
		}
		return execPath, nil
	}
	return defaultBinaryPath()
}
