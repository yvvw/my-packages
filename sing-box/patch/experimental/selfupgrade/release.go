package selfupgrade

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	defaultGitHubAPIBaseURL = "https://api.github.com"
	apiRequestTimeout       = 30 * time.Second
)

type githubAsset struct {
	Name               string `json:"name"`
	URL                string `json:"url"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Size               int64  `json:"size"`
}

type githubRelease struct {
	TagName string        `json:"tag_name"`
	Assets  []githubAsset `json:"assets"`
}

type releaseClient struct {
	baseURL    string
	httpClient *http.Client
	token      string
}

func defaultReleaseClient() *releaseClient {
	return &releaseClient{
		baseURL:    defaultGitHubAPIBaseURL,
		httpClient: &http.Client{Timeout: downloadTimeout},
	}
}

func (c *releaseClient) fetchRelease(ctx context.Context, repo, tag string) (*githubRelease, error) {
	reqCtx, cancel := context.WithTimeout(ctx, apiRequestTimeout)
	defer cancel()

	apiURL := fmt.Sprintf("%s/repos/%s/releases/tags/%s", strings.TrimRight(c.baseURL, "/"), repo, tag)
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, apiURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch release: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		bodyText := strings.TrimSpace(string(body))
		if (resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests) && c.token == "" &&
			(resp.Header.Get("X-RateLimit-Remaining") == "0" || strings.Contains(strings.ToLower(bodyText), "rate limit")) {
			return nil, fmt.Errorf("fetch release failed: HTTP %s (%s); hint: pass --github-token or set GITHUB_TOKEN", resp.Status, bodyText)
		}
		return nil, fmt.Errorf("fetch release failed: HTTP %s (%s)", resp.Status, bodyText)
	}

	var release githubRelease
	if err := json.NewDecoder(resp.Body).Decode(&release); err != nil {
		return nil, fmt.Errorf("decode release JSON failed: %w", err)
	}
	return &release, nil
}

func findAsset(release *githubRelease, targetOS, targetArch string) (*githubAsset, string, error) {
	matchSubstr := fmt.Sprintf("-%s-%s.", targetOS, targetArch)
	for i := range release.Assets {
		asset := &release.Assets[i]
		if strings.HasPrefix(asset.Name, "sing-box-") && strings.Contains(asset.Name, matchSubstr) {
			return asset, parseAssetVersion(asset.Name, targetOS, targetArch), nil
		}
	}
	return nil, "", fmt.Errorf("no matching asset found for %s-%s in release %s", targetOS, targetArch, release.TagName)
}

func findNamedAsset(release *githubRelease, name string) (*githubAsset, error) {
	for i := range release.Assets {
		if release.Assets[i].Name == name {
			return &release.Assets[i], nil
		}
	}
	return nil, fmt.Errorf("asset %q not found in release %s", name, release.TagName)
}

func parseAssetVersion(assetName, targetOS, targetArch string) string {
	const prefix = "sing-box-"
	after, ok := strings.CutPrefix(assetName, prefix)
	if !ok {
		return ""
	}
	suffix := fmt.Sprintf("-%s-%s", targetOS, targetArch)
	idx := strings.LastIndex(after, suffix)
	if idx == -1 {
		return ""
	}
	return after[:idx]
}
