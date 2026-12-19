package selfupgrade

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

const downloadTimeout = 10 * time.Minute

func newAssetDownloadRequest(ctx context.Context, asset *githubAsset, token string) (*http.Request, error) {
	if token != "" && asset.URL != "" {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, asset.URL, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Accept", "application/octet-stream")
		return req, nil
	}
	return http.NewRequestWithContext(ctx, http.MethodGet, asset.BrowserDownloadURL, nil)
}

func fetchChecksums(ctx context.Context, client *http.Client, asset *githubAsset, token string) (map[string]string, error) {
	reqCtx, cancel := context.WithTimeout(ctx, apiRequestTimeout)
	defer cancel()

	req, err := newAssetDownloadRequest(reqCtx, asset, token)
	if err != nil {
		return nil, err
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("download checksums failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download checksums failed: HTTP %s", resp.Status)
	}

	return parseChecksums(resp.Body)
}

func parseChecksums(r io.Reader) (map[string]string, error) {
	checksums := make(map[string]string)
	scanner := bufio.NewScanner(r)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			return nil, fmt.Errorf("malformed checksum line: %q", line)
		}
		hash := strings.ToLower(fields[0])
		name := strings.TrimPrefix(fields[1], "*")
		checksums[name] = hash
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read checksums failed: %w", err)
	}
	if len(checksums) == 0 {
		return nil, errors.New("checksums file is empty")
	}
	return checksums, nil
}

func downloadAndVerify(ctx context.Context, client *http.Client, asset *githubAsset, token, expectedSHA256 string) (string, func(), error) {
	reqCtx, cancel := context.WithTimeout(ctx, downloadTimeout)
	defer cancel()

	req, err := newAssetDownloadRequest(reqCtx, asset, token)
	if err != nil {
		return "", nil, err
	}

	resp, err := client.Do(req)
	if err != nil {
		return "", nil, fmt.Errorf("download failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", nil, fmt.Errorf("download failed: HTTP %s", resp.Status)
	}

	tmpFile, err := os.CreateTemp("", "sing-box-archive-*")
	if err != nil {
		return "", nil, fmt.Errorf("create temp archive failed: %w", err)
	}
	tmpPath := tmpFile.Name()
	cleanup := func() {
		_ = os.Remove(tmpPath)
	}

	hasher := sha256.New()
	if _, err := io.Copy(io.MultiWriter(tmpFile, hasher), resp.Body); err != nil {
		_ = tmpFile.Close()
		cleanup()
		return "", nil, fmt.Errorf("download archive failed: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		cleanup()
		return "", nil, fmt.Errorf("close temp archive failed: %w", err)
	}

	actualSHA256 := hex.EncodeToString(hasher.Sum(nil))
	wantSHA256 := strings.ToLower(strings.TrimSpace(expectedSHA256))
	if actualSHA256 != wantSHA256 {
		cleanup()
		return "", nil, fmt.Errorf("checksum mismatch: got %s, want %s", actualSHA256, wantSHA256)
	}

	return tmpPath, cleanup, nil
}
