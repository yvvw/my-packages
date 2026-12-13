package configgen

import (
	"strings"
	"testing"
)

func TestParse_Defaults(t *testing.T) {
	tomlCfg := `
template = "config.template"
output = "config.json"

[[subscriptions]]
name = "sub1"
content = '{"outbounds":[{"type":"shadowsocks","tag":"n1","server":"s.example.com","server_port":8388,"method":"aes-128-gcm","password":"p"}]}'

[[rule_sets]]
tag = "rs1"
url = "https://example.com/rs1.srs"

[[route_rules]]
outbound = "out-direct"
domain_suffix = ["baidu.com"]

[[route_rules]]
action = "reject"
domain = ["ads.example.com"]
`
	cfg, err := Parse([]byte(tomlCfg), t.TempDir())
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	if len(cfg.RuleSets) != 1 || cfg.RuleSets[0].Type != "remote" || cfg.RuleSets[0].Format != "binary" {
		t.Fatalf("unexpected rule_sets defaults: %+v", cfg.RuleSets)
	}
	if len(cfg.RouteRules) != 2 || cfg.RouteRules[0].Action != "route" || cfg.RouteRules[1].Action != "reject" {
		t.Fatalf("unexpected route_rules defaults: %+v", cfg.RouteRules)
	}
}

func TestParse_ValidationErrors(t *testing.T) {
	base := `
template = "config.template"
output = "config.json"
`
	tests := []struct {
		name    string
		toml    string
		wantSub string
	}{
		{
			name:    "unknown key rejected",
			toml:    base + "[sing-box]\nclash_port = 9090\n[[subscriptions]]\nname = \"a\"\ncontent = \"x\"\n",
			wantSub: "unknown config keys",
		},
		{
			name:    "missing template",
			toml:    "output = \"out.json\"\n[[subscriptions]]\nname = \"a\"\ncontent = \"x\"\n",
			wantSub: "template is required",
		},
		{
			name:    "missing output",
			toml:    "template = \"t\"\n[[subscriptions]]\nname = \"a\"\ncontent = \"x\"\n",
			wantSub: "output is required",
		},
		{
			name:    "no subscriptions",
			toml:    base,
			wantSub: "at least one subscription",
		},
		{
			name:    "duplicate subscription names",
			toml:    base + "[[subscriptions]]\nname = \"a\"\ncontent = \"x\"\n[[subscriptions]]\nname = \"a\"\ncontent = \"y\"\n",
			wantSub: "duplicate name",
		},
		{
			name:    "no source set",
			toml:    base + "[[subscriptions]]\nname = \"a\"\n",
			wantSub: "exactly one of url, content, or file",
		},
		{
			name:    "multiple sources set",
			toml:    base + "[[subscriptions]]\nname = \"a\"\nurl = \"https://example.com\"\ncontent = \"x\"\n",
			wantSub: "exactly one of url, content, or file",
		},
		{
			name:    "invalid url scheme",
			toml:    base + "[[subscriptions]]\nname = \"a\"\nurl = \"ftp://example.com\"\n",
			wantSub: "invalid url",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Parse([]byte(tc.toml), t.TempDir())
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.wantSub)
			}
			if !strings.Contains(err.Error(), tc.wantSub) {
				t.Fatalf("error %q does not contain %q", err.Error(), tc.wantSub)
			}
		})
	}
}
