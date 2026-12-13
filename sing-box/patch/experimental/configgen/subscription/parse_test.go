package subscription

import (
	"context"
	"strings"
	"testing"

	C "github.com/sagernet/sing-box/constant"
)

func TestParse_DetectsAllFormats(t *testing.T) {
	ctx := context.Background()

	tests := []struct {
		name     string
		content  string
		wantTag  string
		wantType string
	}{
		{
			name:     "sing-box JSON",
			content:  `{"outbounds":[{"type":"shadowsocks","tag":"box-1","server":"a.example.com","server_port":8388,"method":"aes-128-gcm","password":"p"}]}`,
			wantTag:  "box-1",
			wantType: C.TypeShadowsocks,
		},
		{
			name:     "clash YAML",
			content:  "proxies:\n  - name: clash-1\n    type: trojan\n    server: b.example.com\n    port: 443\n    password: p\n",
			wantTag:  "clash-1",
			wantType: C.TypeTrojan,
		},
		{
			name:     "sip008 JSON",
			content:  `{"version":1,"servers":[{"remarks":"sip-1","server":"c.example.com","server_port":8388,"method":"aes-256-gcm","password":"p"}]}`,
			wantTag:  "sip-1",
			wantType: C.TypeShadowsocks,
		},
		{
			name:     "links plain",
			content:  "ss://aes-128-gcm:pass@d.example.com:8388#link-1",
			wantTag:  "link-1",
			wantType: C.TypeShadowsocks,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			outbounds, err := Parse(ctx, []byte(tc.content))
			if err != nil {
				t.Fatalf("Parse failed: %v", err)
			}
			if len(outbounds) != 1 {
				t.Fatalf("got %d outbounds, want 1", len(outbounds))
			}
			if outbounds[0].Tag != tc.wantTag || outbounds[0].Type != tc.wantType {
				t.Fatalf("got (%s, %s), want (%s, %s)", outbounds[0].Type, outbounds[0].Tag, tc.wantType, tc.wantTag)
			}
		})
	}
}

func TestParse_AllFailJoinsErrors(t *testing.T) {
	_, err := Parse(context.Background(), []byte("not a valid subscription"))
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	for _, name := range []string{"sing-box:", "clash:", "sip008:", "links:"} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("error %q missing parser label %q", err.Error(), name)
		}
	}
}
