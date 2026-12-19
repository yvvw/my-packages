package selfupgrade

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestParseChecksums(t *testing.T) {
	input := `
# comment
AABBCCDDEEFF00112233445566778899AABBCCDDEEFF00112233445566778899  sing-box-1.14.1-linux-amd64.tar.gz

00112233445566778899AABBCCDDEEFF00112233445566778899AABBCCDDEEFF *sing-box-1.14.1-windows-amd64.zip
`
	got, err := parseChecksums(strings.NewReader(input))
	if err != nil {
		t.Fatalf("parseChecksums failed: %v", err)
	}
	if got["sing-box-1.14.1-linux-amd64.tar.gz"] != "aabbccddeeff00112233445566778899aabbccddeeff00112233445566778899" {
		t.Fatalf("unexpected linux checksum: %q", got["sing-box-1.14.1-linux-amd64.tar.gz"])
	}
	if got["sing-box-1.14.1-windows-amd64.zip"] != "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff" {
		t.Fatalf("unexpected windows checksum: %q", got["sing-box-1.14.1-windows-amd64.zip"])
	}

	if _, err := parseChecksums(strings.NewReader("badline")); err == nil {
		t.Fatal("expected error for malformed checksum line")
	}
	if _, err := parseChecksums(strings.NewReader("\n\n")); err == nil {
		t.Fatal("expected error for empty checksums")
	}
}

func TestDownloadAndVerify(t *testing.T) {
	payload := []byte("archive-bytes-payload")
	sum := sha256.Sum256(payload)
	wantHash := hex.EncodeToString(sum[:])

	var gotAuth, gotAccept string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotAccept = r.Header.Get("Accept")
		switch r.URL.Path {
		case "/ok", "/api/asset":
			_, _ = w.Write(payload)
		default:
			http.Error(w, "missing", http.StatusNotFound)
		}
	}))
	defer srv.Close()

	archivePath, cleanup, err := downloadAndVerify(context.Background(), srv.Client(), &githubAsset{BrowserDownloadURL: srv.URL + "/ok"}, "", wantHash)
	if err != nil {
		t.Fatalf("downloadAndVerify failed: %v", err)
	}
	got, err := os.ReadFile(archivePath)
	cleanup()
	if err != nil || string(got) != string(payload) {
		t.Fatalf("archive payload mismatch: got=%q err=%v", string(got), err)
	}
	if _, err := os.Stat(archivePath); !os.IsNotExist(err) {
		t.Fatalf("expected temp archive to be cleaned up")
	}
	if gotAuth != "" {
		t.Fatalf("expected empty Authorization header for unauthenticated download, got %q", gotAuth)
	}

	authAsset := &githubAsset{URL: srv.URL + "/api/asset", BrowserDownloadURL: srv.URL + "/404"}
	archivePath, cleanup, err = downloadAndVerify(context.Background(), srv.Client(), authAsset, "ghp_testtoken", wantHash)
	if err != nil {
		t.Fatalf("authenticated downloadAndVerify failed: %v", err)
	}
	cleanup()
	if gotAuth != "Bearer ghp_testtoken" || gotAccept != "application/octet-stream" {
		t.Fatalf("unexpected auth download headers: Authorization=%q Accept=%q", gotAuth, gotAccept)
	}

	if _, _, err := downloadAndVerify(context.Background(), srv.Client(), &githubAsset{BrowserDownloadURL: srv.URL + "/ok"}, "", strings.Repeat("0", 64)); err == nil || !strings.Contains(err.Error(), "mismatch") {
		t.Fatalf("expected checksum mismatch error, got %v", err)
	}

	if _, _, err := downloadAndVerify(context.Background(), srv.Client(), &githubAsset{BrowserDownloadURL: srv.URL + "/404"}, "", wantHash); err == nil || !strings.Contains(err.Error(), "404") {
		t.Fatalf("expected 404 error, got %v", err)
	}
}
