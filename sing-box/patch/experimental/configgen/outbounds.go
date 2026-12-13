package configgen

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/sagernet/sing-box/option"
)

const (
	nodeTagSeparator = "-"
	groupTagPrefix   = "out-"
	urlTestTag       = "out-proxy-auto"
)

type selectorGroup struct {
	Tag       string
	Default   string
	Outbounds []string
}

type outboundSet struct {
	Selector selectorGroup
	URLTest  *selectorGroup
	Groups   []selectorGroup
	Nodes    []json.RawMessage
	Servers  []string
}

func buildOutbounds(ctx context.Context, cfg *Config, subNodes [][]option.Outbound) (*outboundSet, error) {
	var (
		nodes       []json.RawMessage
		allNodeTags []string
		servers     []string
		groups      = make([]selectorGroup, 0, len(cfg.Subscriptions))
		groupTags   = make([]string, 0, len(cfg.Subscriptions)+1)
	)

	for i, sub := range cfg.Subscriptions {
		var subTags []string
		for _, node := range subNodes[i] {
			if !matchesKeywords(node.Tag, sub.Keywords) {
				continue
			}

			node.Tag = sub.Name + nodeTagSeparator + node.Tag
			if sub.DomainResolver != "" {
				applyDomainResolver(&node, sub.DomainResolver)
			}
			if cfg.Direct.IncludeServers {
				if server := extractServerHost(node); server != "" {
					servers = append(servers, server)
				}
			}

			raw, err := node.MarshalJSONContext(ctx)
			if err != nil {
				return nil, fmt.Errorf("subscription %q: marshal outbound %q: %w", sub.Name, node.Tag, err)
			}
			nodes = append(nodes, json.RawMessage(raw))
			subTags = append(subTags, node.Tag)
		}

		if len(subTags) == 0 {
			return nil, fmt.Errorf("subscription %q: no outbounds matched after filtering", sub.Name)
		}

		slices.Sort(subTags)
		allNodeTags = append(allNodeTags, subTags...)

		groupTag := groupTagPrefix + sub.Name
		groupTags = append(groupTags, groupTag)
		groups = append(groups, selectorGroup{
			Tag:       groupTag,
			Default:   resolveGroupDefault(sub.Name, sub.Default, subTags),
			Outbounds: subTags,
		})
	}

	var urlTest *selectorGroup
	if autoTags := buildURLTestTags(cfg.Outbounds.URLTest, allNodeTags); len(autoTags) > 1 {
		urlTest = &selectorGroup{
			Tag:       urlTestTag,
			Outbounds: autoTags,
		}
		groupTags = append([]string{urlTestTag}, groupTags...)
	}

	return &outboundSet{
		Selector: selectorGroup{
			Default:   resolveSelectorDefault(cfg.Outbounds.Default, groupTags),
			Outbounds: groupTags,
		},
		URLTest: urlTest,
		Groups:  groups,
		Nodes:   nodes,
		Servers: servers,
	}, nil
}

func matchesKeywords(tag string, keywords []string) bool {
	if len(keywords) == 0 {
		return true
	}
	return slices.ContainsFunc(keywords, func(kw string) bool {
		return strings.Contains(tag, kw)
	})
}

func applyDomainResolver(node *option.Outbound, resolver string) {
	wrapper, ok := node.Options.(option.DialerOptionsWrapper)
	if !ok {
		return
	}
	dialer := wrapper.TakeDialerOptions()
	dialer.DomainResolver = &option.DomainResolveOptions{Server: resolver}
	wrapper.ReplaceDialerOptions(dialer)
}

func extractServerHost(node option.Outbound) string {
	wrapper, ok := node.Options.(option.ServerOptionsWrapper)
	if !ok {
		return ""
	}
	return wrapper.TakeServerOptions().Server
}

func resolveGroupDefault(subName, want string, sortedTags []string) string {
	prefix := subName + nodeTagSeparator
	candidate := want
	if !strings.HasPrefix(candidate, prefix) {
		candidate = prefix + candidate
	}
	if slices.Contains(sortedTags, candidate) {
		return candidate
	}
	return sortedTags[0]
}

func buildURLTestTags(configured, available []string) []string {
	var filtered []string
	for _, tag := range configured {
		if slices.Contains(available, tag) {
			filtered = append(filtered, tag)
		}
	}
	return uniqueNonEmpty(filtered)
}

func resolveSelectorDefault(want string, groupTags []string) string {
	if slices.Contains(groupTags, want) {
		return want
	}
	if prefixed := groupTagPrefix + want; slices.Contains(groupTags, prefixed) {
		return prefixed
	}
	return groupTags[0]
}

func directDomains(cfg *Config, servers []string) []string {
	var subHosts []string
	for _, sub := range cfg.Subscriptions {
		if sub.URL == "" {
			continue
		}
		if u, err := url.Parse(sub.URL); err == nil {
			subHosts = append(subHosts, u.Hostname())
		}
	}
	return uniqueNonEmpty(cfg.Direct.Domain, subHosts, servers)
}

func uniqueNonEmpty(lists ...[]string) []string {
	seen := make(map[string]struct{})
	var result []string
	for _, list := range lists {
		for _, item := range list {
			if item == "" {
				continue
			}
			if _, ok := seen[item]; ok {
				continue
			}
			seen[item] = struct{}{}
			result = append(result, item)
		}
	}
	return result
}
