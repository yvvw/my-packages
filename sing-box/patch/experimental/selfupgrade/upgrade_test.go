package selfupgrade

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReplaceBinary(t *testing.T) {
	tmpDir := t.TempDir()

	targetFile := filepath.Join(tmpDir, "sing-box")
	if err := os.WriteFile(targetFile, []byte("old-binary-content"), 0o755); err != nil {
		t.Fatal(err)
	}

	newTmpFile := filepath.Join(tmpDir, "sing-box.tmp")
	if err := os.WriteFile(newTmpFile, []byte("new-binary-content"), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := replaceBinary(newTmpFile, targetFile); err != nil {
		t.Fatalf("replaceBinary failed: %v", err)
	}

	content, err := os.ReadFile(targetFile)
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != "new-binary-content" {
		t.Fatalf("content mismatch, got %s", string(content))
	}
}

func TestRun_EndToEnd(t *testing.T) {
	archiveBytes := buildTestTarGz(t, map[string]string{
		"sing-box-1.15.0-linux-amd64/sing-box": "new-sing-box-binary",
	})
	sum := sha256.Sum256(archiveBytes)
	goodHash := hex.EncodeToString(sum[:])
	const assetName = "sing-box-1.15.0-linux-amd64.tar.gz"

	checksumBody := fmt.Sprintf("%s  %s\n", goodHash, assetName)

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/yvvw/my-packages/releases/tags/sing-box":
			_ = json.NewEncoder(w).Encode(githubRelease{
				TagName: "sing-box",
				Assets: []githubAsset{
					{Name: assetName, BrowserDownloadURL: srv.URL + "/download/" + assetName},
					{Name: "checksums.txt", BrowserDownloadURL: srv.URL + "/download/checksums.txt"},
				},
			})
		case "/download/" + assetName:
			_, _ = w.Write(archiveBytes)
		case "/download/checksums.txt":
			_, _ = w.Write([]byte(checksumBody))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client := &releaseClient{baseURL: srv.URL, httpClient: srv.Client()}

	t.Run("skips when version matches", func(t *testing.T) {
		target := filepath.Join(t.TempDir(), "sing-box")
		if err := os.WriteFile(target, []byte("existing"), 0o755); err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		err := run(context.Background(), Options{CurrentVersion: "1.15.0", Out: &out}, client, "linux", "amd64", target)
		if err != nil {
			t.Fatalf("run failed: %v", err)
		}
		if !strings.Contains(out.String(), "already up to date") {
			t.Fatalf("expected skip message, got %q", out.String())
		}
		got, _ := os.ReadFile(target)
		if string(got) != "existing" {
			t.Fatalf("binary should not have been replaced")
		}
	})

	t.Run("upgrades when newer or forced", func(t *testing.T) {
		target := filepath.Join(t.TempDir(), "sing-box")
		if err := os.WriteFile(target, []byte("old"), 0o755); err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		err := run(context.Background(), Options{CurrentVersion: "1.15.0", Force: true, Out: &out}, client, "linux", "amd64", target)
		if err != nil {
			t.Fatalf("run failed: %v", err)
		}
		got, err := os.ReadFile(target)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != "new-sing-box-binary" {
			t.Fatalf("got %q, want new-sing-box-binary", string(got))
		}
	})

	t.Run("aborts without replacing when checksum mismatches", func(t *testing.T) {
		checksumBody = fmt.Sprintf("%s  %s\n", strings.Repeat("a", 64), assetName)
		target := filepath.Join(t.TempDir(), "sing-box")
		if err := os.WriteFile(target, []byte("old"), 0o755); err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		err := run(context.Background(), Options{CurrentVersion: "1.14.0", Out: &out}, client, "linux", "amd64", target)
		if err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
			t.Fatalf("expected checksum mismatch error, got %v", err)
		}
		got, _ := os.ReadFile(target)
		if string(got) != "old" {
			t.Fatalf("binary should remain untouched on checksum error")
		}
	})
}
