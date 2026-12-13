package configgen

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/sagernet/sing-box/experimental/configgen/subscription"
	"github.com/sagernet/sing-box/option"
	"golang.org/x/sync/errgroup"
)

const (
	fetchTimeout = 30 * time.Second
	userAgent    = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/129.0.0.0 Safari/537.36"
)

// fetchSubscriptions loads and parses all subscriptions concurrently.
// Result index i corresponds to cfg.Subscriptions[i].
func fetchSubscriptions(ctx context.Context, cfg *Config, client *http.Client) ([][]option.Outbound, error) {
	if client == nil {
		client = &http.Client{Timeout: fetchTimeout}
	}

	results := make([][]option.Outbound, len(cfg.Subscriptions))
	g, gctx := errgroup.WithContext(ctx)

	for i, sub := range cfg.Subscriptions {
		g.Go(func() error {
			raw, err := readSubscriptionSource(gctx, cfg.baseDir, sub, client)
			if err != nil {
				return fmt.Errorf("subscription %q: %w", sub.Name, err)
			}
			outbounds, err := subscription.Parse(gctx, raw)
			if err != nil {
				return fmt.Errorf("subscription %q: %w", sub.Name, err)
			}
			if len(outbounds) == 0 {
				return fmt.Errorf("subscription %q: no outbounds found", sub.Name)
			}
			results[i] = outbounds
			return nil
		})
	}

	if err := g.Wait(); err != nil {
		return nil, err
	}
	return results, nil
}

func readSubscriptionSource(ctx context.Context, baseDir string, sub Subscription, client *http.Client) ([]byte, error) {
	switch {
	case sub.URL != "":
		return httpGet(ctx, client, sub.URL)
	case sub.Content != "":
		return []byte(sub.Content), nil
	case sub.File != "":
		return readInput(baseDir, sub.File)
	default:
		return nil, fmt.Errorf("no source configured")
	}
}

func httpGet(ctx context.Context, client *http.Client, rawURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
		if msg := strings.TrimSpace(string(snippet)); msg != "" {
			return nil, fmt.Errorf("fetch %s: HTTP %s (%s)", rawURL, resp.Status, msg)
		}
		return nil, fmt.Errorf("fetch %s: HTTP %s", rawURL, resp.Status)
	}
	return io.ReadAll(resp.Body)
}
