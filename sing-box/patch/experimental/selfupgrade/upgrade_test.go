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

func TestResolveToken(t *testing.T) {
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv("GH_TOKEN", "gh-env-token")
	if got := resolveToken("  "); got != "" {
		t.Fatalf("expected empty token (GH_TOKEN should be ignored), got %q", got)
	}

	t.Setenv("GITHUB_TOKEN", " github-env-token  ")
	if got := resolveToken(""); got != "github-env-token" {
		t.Fatalf("expected GITHUB_TOKEN, got %q", got)
	}

	if got := resolveToken("  cli-token "); got != "cli-token" {
		t.Fatalf("expected explicit token to take precedence, got %q", got)
	}
}

func TestRun_EndToEnd(t *testing.T) {
	t.Setenv("GITHUB_TOKEN", "")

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

	t.Run("authenticates release and asset requests via flag and env", func(t *testing.T) {
		validChecksum := fmt.Sprintf("%s  %s\n", goodHash, assetName)
		cases := []struct {
			name        string
			optToken    string
			githubToken string
			wantAuth    string
		}{
			{name: "explicit token", optToken: "cli-tok", githubToken: "env-tok", wantAuth: "Bearer cli-tok"},
			{name: "GITHUB_TOKEN", githubToken: "github-tok", wantAuth: "Bearer github-tok"},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Setenv("GITHUB_TOKEN", tc.githubToken)

				var seenPaths []string
				var authSrv *httptest.Server
				authSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.Header.Get("Authorization") != tc.wantAuth {
						http.Error(w, "unauthorized", http.StatusUnauthorized)
						return
					}
					seenPaths = append(seenPaths, r.URL.Path)
					switch r.URL.Path {
					case "/repos/yvvw/my-packages/releases/tags/sing-box":
						_ = json.NewEncoder(w).Encode(githubRelease{
							TagName: "sing-box",
							Assets: []githubAsset{
								{Name: assetName, URL: authSrv.URL + "/api/assets/1", BrowserDownloadURL: authSrv.URL + "/browser/1"},
								{Name: "checksums.txt", URL: authSrv.URL + "/api/assets/2", BrowserDownloadURL: authSrv.URL + "/browser/2"},
							},
						})
					case "/api/assets/1":
						if r.Header.Get("Accept") != "application/octet-stream" {
							http.Error(w, "bad accept", http.StatusBadRequest)
							return
						}
						_, _ = w.Write(archiveBytes)
					case "/api/assets/2":
						if r.Header.Get("Accept") != "application/octet-stream" {
							http.Error(w, "bad accept", http.StatusBadRequest)
							return
						}
						_, _ = w.Write([]byte(validChecksum))
					default:
						http.NotFound(w, r)
					}
				}))
				defer authSrv.Close()

				sharedClient := &releaseClient{baseURL: authSrv.URL, httpClient: authSrv.Client()}
				target := filepath.Join(t.TempDir(), "sing-box")
				if err := os.WriteFile(target, []byte("old"), 0o755); err != nil {
					t.Fatal(err)
				}
				var out bytes.Buffer
				err := run(context.Background(), Options{CurrentVersion: "1.14.0", Token: tc.optToken, Out: &out}, sharedClient, "linux", "amd64", target)
				if err != nil {
					t.Fatalf("authenticated run failed: %v", err)
				}
				if sharedClient.token != "" {
					t.Fatalf("run must not mutate caller releaseClient token, got %q", sharedClient.token)
				}
				if strings.Contains(out.String(), strings.TrimPrefix(tc.wantAuth, "Bearer ")) {
					t.Fatalf("output must not leak token: %q", out.String())
				}
				if len(seenPaths) != 3 {
					t.Fatalf("expected 3 authenticated requests, got %v", seenPaths)
				}
			})
		}
	})
}

func TestRun_VersionAndChannelPolicy(t *testing.T) {
	t.Setenv("GITHUB_TOKEN", "")

	newPolicyServer := func(t *testing.T, version string) (*releaseClient, func()) {
		t.Helper()
		assetName := fmt.Sprintf("sing-box-%s-linux-amd64.tar.gz", version)
		archiveBytes := buildTestTarGz(t, map[string]string{
			fmt.Sprintf("sing-box-%s-linux-amd64/sing-box", version): "binary-" + version,
		})
		sum := sha256.Sum256(archiveBytes)
		checksumBody := fmt.Sprintf("%s  %s\n", hex.EncodeToString(sum[:]), assetName)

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
		return &releaseClient{baseURL: srv.URL, httpClient: srv.Client()}, srv.Close
	}

	writeOld := func(t *testing.T) string {
		t.Helper()
		target := filepath.Join(t.TempDir(), "sing-box")
		if err := os.WriteFile(target, []byte("old"), 0o755); err != nil {
			t.Fatal(err)
		}
		return target
	}

	t.Run("skips downgrade and leaves binary untouched", func(t *testing.T) {
		client, cleanup := newPolicyServer(t, "1.14.1")
		defer cleanup()
		target := writeOld(t)
		var out bytes.Buffer
		if err := run(context.Background(), Options{CurrentVersion: "1.15.0", Out: &out}, client, "linux", "amd64", target); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(out.String(), "older than current") {
			t.Fatalf("expected downgrade skip message, got %q", out.String())
		}
		got, _ := os.ReadFile(target)
		if string(got) != "old" {
			t.Fatalf("binary modified on skipped downgrade: %q", string(got))
		}
	})

	t.Run("remote alpha gated by --alpha", func(t *testing.T) {
		const ver = "1.15.0-alpha.11-SNAPSHOT-6afeff4"
		client, cleanup := newPolicyServer(t, ver)
		defer cleanup()

		target := writeOld(t)
		var out bytes.Buffer
		if err := run(context.Background(), Options{CurrentVersion: "1.14.1", Out: &out}, client, "linux", "amd64", target); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(out.String(), "--alpha") {
			t.Fatalf("expected --alpha hint, got %q", out.String())
		}
		got, _ := os.ReadFile(target)
		if string(got) != "old" {
			t.Fatalf("binary should not be replaced without --alpha")
		}

		out.Reset()
		if err := run(context.Background(), Options{CurrentVersion: "1.14.1", Alpha: true, Out: &out}, client, "linux", "amd64", target); err != nil {
			t.Fatalf("unexpected error with --alpha: %v", err)
		}
		got, _ = os.ReadFile(target)
		if string(got) != "binary-"+ver {
			t.Fatalf("got %q, want %q", string(got), "binary-"+ver)
		}
	})

	t.Run("remote beta gated by --beta or --alpha", func(t *testing.T) {
		const ver = "1.15.0-beta.2-SNAPSHOT-6afeff4"
		client, cleanup := newPolicyServer(t, ver)
		defer cleanup()

		target := writeOld(t)
		var out bytes.Buffer
		if err := run(context.Background(), Options{CurrentVersion: "1.14.1", Out: &out}, client, "linux", "amd64", target); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(out.String(), "--beta") {
			t.Fatalf("expected --beta hint, got %q", out.String())
		}
		got, _ := os.ReadFile(target)
		if string(got) != "old" {
			t.Fatalf("binary should not be replaced without --beta/--alpha")
		}

		for _, tc := range []struct {
			name string
			opts Options
		}{
			{name: "with --beta", opts: Options{CurrentVersion: "1.14.1", Beta: true}},
			{name: "with --alpha", opts: Options{CurrentVersion: "1.14.1", Alpha: true}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				subTarget := writeOld(t)
				var subOut bytes.Buffer
				tc.opts.Out = &subOut
				if err := run(context.Background(), tc.opts, client, "linux", "amd64", subTarget); err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				got, _ := os.ReadFile(subTarget)
				if string(got) != "binary-"+ver {
					t.Fatalf("got %q, want %q", string(got), "binary-"+ver)
				}
			})
		}
	})

	t.Run("remote rc upgrades without extra flags", func(t *testing.T) {
		const ver = "1.15.0-rc.1"
		client, cleanup := newPolicyServer(t, ver)
		defer cleanup()
		target := writeOld(t)
		var out bytes.Buffer
		if err := run(context.Background(), Options{CurrentVersion: "1.14.1", Out: &out}, client, "linux", "amd64", target); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		got, _ := os.ReadFile(target)
		if string(got) != "binary-"+ver {
			t.Fatalf("got %q, want %q", string(got), "binary-"+ver)
		}
	})

	t.Run("unparseable local version errors without -f and upgrades with -f", func(t *testing.T) {
		const ver = "1.15.0"
		client, cleanup := newPolicyServer(t, ver)
		defer cleanup()

		for _, localVer := range []string{"unknown", ""} {
			target := writeOld(t)
			var out bytes.Buffer
			err := run(context.Background(), Options{CurrentVersion: localVer, Out: &out}, client, "linux", "amd64", target)
			if err == nil || !strings.Contains(err.Error(), "--force") {
				t.Fatalf("local=%q: expected invalid version error with --force hint, got %v", localVer, err)
			}
			got, _ := os.ReadFile(target)
			if string(got) != "old" {
				t.Fatalf("local=%q: binary should remain untouched", localVer)
			}

			out.Reset()
			err = run(context.Background(), Options{CurrentVersion: localVer, Force: true, Out: &out}, client, "linux", "amd64", target)
			if err != nil {
				t.Fatalf("local=%q with --force: unexpected error: %v", localVer, err)
			}
			got, _ = os.ReadFile(target)
			if string(got) != "binary-"+ver {
				t.Fatalf("local=%q with --force: got %q, want %q", localVer, string(got), "binary-"+ver)
			}
		}
	})
}
