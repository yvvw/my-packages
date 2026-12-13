package configgen

import (
	"context"
	"slices"
	"testing"

	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/option"
)

func ssOutbound(tag, server string) option.Outbound {
	return option.Outbound{
		Type: C.TypeShadowsocks,
		Tag:  tag,
		Options: &option.ShadowsocksOutboundOptions{
			ServerOptions: option.ServerOptions{
				Server:     server,
				ServerPort: 8388,
			},
			Method:   "aes-128-gcm",
			Password: "secret",
		},
	}
}

func TestBuildOutbounds_FiltersKeywordsAndResolvesDefaults(t *testing.T) {
	cfg := &Config{
		Outbounds: OutboundConfig{
			Default: "subB",
			URLTest: []string{"subA-hk-2", "subA-hk-2", "missing-node", "subB-jp-1"},
		},
		Subscriptions: []Subscription{
			{Name: "subA", Default: "hk-2", Keywords: []string{"hk"}, DomainResolver: "dns-direct"},
			{Name: "subB", Default: "subB-nonexistent"},
		},
		Direct: DirectRules{IncludeServers: true},
	}
	nodes := [][]option.Outbound{
		{
			ssOutbound("hk-2", "hk2.example.com"),
			ssOutbound("us-1", "us1.example.com"),
			ssOutbound("hk-1", "hk1.example.com"),
		},
		{
			ssOutbound("jp-1", "jp1.example.com"),
			ssOutbound("sg-1", ""),
		},
	}

	set, err := buildOutbounds(context.Background(), cfg, nodes)
	if err != nil {
		t.Fatalf("buildOutbounds failed: %v", err)
	}

	if set.Selector.Default != "out-subB" {
		t.Fatalf("Selector.Default = %q, want out-subB", set.Selector.Default)
	}
	wantSelector := []string{"out-proxy-auto", "out-subA", "out-subB"}
	if !slices.Equal(set.Selector.Outbounds, wantSelector) {
		t.Fatalf("Selector.Outbounds = %v, want %v", set.Selector.Outbounds, wantSelector)
	}
	if set.URLTest == nil || !slices.Equal(set.URLTest.Outbounds, []string{"subA-hk-2", "subB-jp-1"}) {
		t.Fatalf("URLTest = %+v, want [subA-hk-2 subB-jp-1]", set.URLTest)
	}
	if set.Groups[0].Default != "subA-hk-2" || !slices.Equal(set.Groups[0].Outbounds, []string{"subA-hk-1", "subA-hk-2"}) {
		t.Fatalf("Groups[0] = %+v", set.Groups[0])
	}
	if set.Groups[1].Default != "subB-jp-1" {
		t.Fatalf("Groups[1].Default = %q, want subB-jp-1", set.Groups[1].Default)
	}
	if !slices.Equal(set.Servers, []string{"hk2.example.com", "hk1.example.com", "jp1.example.com"}) {
		t.Fatalf("Servers = %v (empty server should be skipped)", set.Servers)
	}
}

func TestBuildOutbounds_EmptyAfterKeywordFilterErrors(t *testing.T) {
	cfg := &Config{
		Subscriptions: []Subscription{
			{Name: "subA", Keywords: []string{"jp"}},
		},
	}
	nodes := [][]option.Outbound{{ssOutbound("hk-1", "hk1.example.com")}}

	if _, err := buildOutbounds(context.Background(), cfg, nodes); err == nil {
		t.Fatal("expected error when keyword filter leaves 0 outbounds")
	}
}

func TestBuildOutbounds_URLTestOmittedWhenFewerThanTwo(t *testing.T) {
	cfg := &Config{
		Outbounds: OutboundConfig{
			Default: "out-subA",
			URLTest: []string{"subA-hk-1", "missing"},
		},
		Subscriptions: []Subscription{{Name: "subA"}},
	}
	nodes := [][]option.Outbound{{ssOutbound("hk-1", "hk1.example.com")}}

	set, err := buildOutbounds(context.Background(), cfg, nodes)
	if err != nil {
		t.Fatalf("buildOutbounds failed: %v", err)
	}
	if set.URLTest != nil {
		t.Fatalf("expected URLTest to be nil, got %+v", set.URLTest)
	}
	if !slices.Equal(set.Selector.Outbounds, []string{"out-subA"}) {
		t.Fatalf("Selector.Outbounds = %v, want [out-subA]", set.Selector.Outbounds)
	}
}
