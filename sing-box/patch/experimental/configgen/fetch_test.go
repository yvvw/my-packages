package configgen

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFetchSubscriptions_HTTPSuccessAndFileFallback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") == "" {
			t.Error("expected User-Agent header")
		}
		_, _ = w.Write([]byte(`{"outbounds":[{"type":"shadowsocks","tag":"http-node","server":"h.example.com","server_port":8388,"method":"aes-128-gcm","password":"p"}]}`))
	}))
	defer srv.Close()

	root := t.TempDir()
	childDir := filepath.Join(root, "child")
	if err := os.MkdirAll(childDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(root, "sub.json"), `{"outbounds":[{"type":"shadowsocks","tag":"file-node","server":"f.example.com","server_port":8388,"method":"aes-128-gcm","password":"p"}]}`)

	cfg := &Config{
		baseDir: childDir,
		Subscriptions: []Subscription{
			{Name: "remote", URL: srv.URL},
			{Name: "local", File: "sub.json"},
		},
	}

	got, err := fetchSubscriptions(context.Background(), cfg, srv.Client())
	if err != nil {
		t.Fatalf("fetchSubscriptions failed: %v", err)
	}
	if len(got) != 2 || got[0][0].Tag != "http-node" || got[1][0].Tag != "file-node" {
		t.Fatalf("unexpected fetched outbounds: %+v", got)
	}
}

func TestFetchSubscriptions_HTTPStatusError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "not found here", http.StatusNotFound)
	}))
	defer srv.Close()

	cfg := &Config{
		baseDir: t.TempDir(),
		Subscriptions: []Subscription{
			{Name: "bad", URL: srv.URL},
		},
	}

	_, err := fetchSubscriptions(context.Background(), cfg, srv.Client())
	if err == nil || !strings.Contains(err.Error(), "404") {
		t.Fatalf("expected 404 error, got %v", err)
	}
}
