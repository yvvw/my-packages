package selfupgrade

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestParseAssetVersion(t *testing.T) {
	tests := []struct {
		assetName string
		os        string
		arch      string
		want      string
	}{
		{
			assetName: "sing-box-1.15.0-alpha.11-SNAPSHOT-6afeff4-linux-amd64.tar.gz",
			os:        "linux",
			arch:      "amd64",
			want:      "1.15.0-alpha.11-SNAPSHOT-6afeff4",
		},
		{
			assetName: "sing-box-1.14.0-linux-arm64.tar.gz",
			os:        "linux",
			arch:      "arm64",
			want:      "1.14.0",
		},
		{
			assetName: "sing-box-1.14.1-windows-amd64.zip",
			os:        "windows",
			arch:      "amd64",
			want:      "1.14.1",
		},
		{
			assetName: "other-1.0.0-linux-amd64.tar.gz",
			os:        "linux",
			arch:      "amd64",
			want:      "",
		},
	}

	for _, tc := range tests {
		if got := parseAssetVersion(tc.assetName, tc.os, tc.arch); got != tc.want {
			t.Errorf("parseAssetVersion(%q, %q, %q) = %q, want %q", tc.assetName, tc.os, tc.arch, got, tc.want)
		}
	}
}

func TestFindAsset(t *testing.T) {
	rel := &githubRelease{
		TagName: "sing-box",
		Assets: []githubAsset{
			{
				Name:               "sing-box-1.15.0-alpha.11-SNAPSHOT-6afeff4-linux-amd64.tar.gz",
				BrowserDownloadURL: "http://example.com/amd64",
			},
			{
				Name:               "sing-box-1.15.0-alpha.11-SNAPSHOT-6afeff4-linux-arm64.tar.gz",
				BrowserDownloadURL: "http://example.com/arm64",
			},
			{
				Name:               "checksums.txt",
				BrowserDownloadURL: "http://example.com/checksums.txt",
			},
		},
	}

	asset, ver, err := findAsset(rel, "linux", "arm64")
	if err != nil {
		t.Fatalf("findAsset failed: %v", err)
	}
	if asset.Name != "sing-box-1.15.0-alpha.11-SNAPSHOT-6afeff4-linux-arm64.tar.gz" {
		t.Errorf("unexpected asset name: %s", asset.Name)
	}
	if ver != "1.15.0-alpha.11-SNAPSHOT-6afeff4" {
		t.Errorf("unexpected version: %s", ver)
	}

	cs, err := findNamedAsset(rel, "checksums.txt")
	if err != nil || cs.BrowserDownloadURL != "http://example.com/checksums.txt" {
		t.Fatalf("findNamedAsset failed: %+v, err=%v", cs, err)
	}

	if _, _, err := findAsset(rel, "darwin", "amd64"); err == nil {
		t.Fatal("expected error for missing OS/arch")
	}
}

func TestFetchRelease(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/yvvw/my-packages/releases/tags/sing-box":
			_ = json.NewEncoder(w).Encode(githubRelease{
				TagName: "sing-box",
				Assets:  []githubAsset{{Name: "sing-box-1.14.1-linux-amd64.tar.gz"}},
			})
		default:
			http.Error(w, "Not Found", http.StatusNotFound)
		}
	}))
	defer srv.Close()

	client := &releaseClient{baseURL: srv.URL, httpClient: srv.Client()}

	rel, err := client.fetchRelease(context.Background(), "yvvw/my-packages", "sing-box")
	if err != nil {
		t.Fatalf("fetchRelease failed: %v", err)
	}
	if rel.TagName != "sing-box" || len(rel.Assets) != 1 {
		t.Fatalf("unexpected release: %+v", rel)
	}

	_, err = client.fetchRelease(context.Background(), "yvvw/other", "sing-box")
	if err == nil || !strings.Contains(err.Error(), "404") {
		t.Fatalf("expected 404 error, got %v", err)
	}
}

func TestFetchRelease_AuthAndRateLimitHint(t *testing.T) {
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		switch r.URL.Path {
		case "/repos/yvvw/my-packages/releases/tags/sing-box":
			_ = json.NewEncoder(w).Encode(githubRelease{TagName: "sing-box"})
		case "/repos/yvvw/limited/releases/tags/sing-box":
			w.Header().Set("X-RateLimit-Remaining", "0")
			http.Error(w, `{"message":"API rate limit exceeded"}`, http.StatusForbidden)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	unauthClient := &releaseClient{baseURL: srv.URL, httpClient: srv.Client()}
	if _, err := unauthClient.fetchRelease(context.Background(), "yvvw/my-packages", "sing-box"); err != nil {
		t.Fatalf("unauthenticated fetchRelease failed: %v", err)
	}
	if gotAuth != "" {
		t.Fatalf("expected no Authorization header, got %q", gotAuth)
	}

	authClient := &releaseClient{baseURL: srv.URL, httpClient: srv.Client(), token: "ghp_secret"}
	if _, err := authClient.fetchRelease(context.Background(), "yvvw/my-packages", "sing-box"); err != nil {
		t.Fatalf("authenticated fetchRelease failed: %v", err)
	}
	if gotAuth != "Bearer ghp_secret" {
		t.Fatalf("expected Bearer auth header, got %q", gotAuth)
	}

	_, err := unauthClient.fetchRelease(context.Background(), "yvvw/limited", "sing-box")
	if err == nil || !strings.Contains(err.Error(), "--github-token") || !strings.Contains(err.Error(), "GITHUB_TOKEN") {
		t.Fatalf("expected rate-limit hint in error, got %v", err)
	}

	_, err = authClient.fetchRelease(context.Background(), "yvvw/limited", "sing-box")
	if err == nil {
		t.Fatal("expected error for 403 response with token")
	}
	if strings.Contains(err.Error(), "hint:") {
		t.Fatalf("did not expect token hint when token is already set, got %v", err)
	}
}
