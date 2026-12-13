package subscription

import (
	"context"
	"encoding/base64"
	"testing"

	"github.com/sagernet/sing-box/option"
)

func TestParseLinks_Base64AndPlain(t *testing.T) {
	link1 := "ss://aes-256-gcm:pass:with:colon@one.example.com:8388/?plugin=simple-obfs%3Bobfs%3Dhttp#node-1"
	userInfo := base64.RawURLEncoding.EncodeToString([]byte("2022-blake3-aes-128-gcm:my:secret"))
	link2 := "ss://" + userInfo + "@two.example.com:8389#node-2"
	plain := link1 + "\r\n" + link2 + "\r\n"
	encoded := base64.StdEncoding.EncodeToString([]byte(plain)) + "\n"

	for _, tc := range []struct {
		name string
		body string
	}{
		{name: "base64", body: encoded},
		{name: "plain", body: plain},
	} {
		t.Run(tc.name, func(t *testing.T) {
			outbounds, err := parseLinks(context.Background(), []byte(tc.body))
			if err != nil {
				t.Fatalf("parseLinks failed: %v", err)
			}
			if len(outbounds) != 2 {
				t.Fatalf("got %d outbounds, want 2", len(outbounds))
			}

			opts1 := outbounds[0].Options.(*option.ShadowsocksOutboundOptions)
			if outbounds[0].Tag != "node-1" || opts1.Method != "aes-256-gcm" || opts1.Password != "pass:with:colon" || opts1.Plugin != "obfs-local" || opts1.PluginOptions != "obfs=http" {
				t.Fatalf("unexpected first outbound: tag=%q opts=%+v", outbounds[0].Tag, opts1)
			}

			opts2 := outbounds[1].Options.(*option.ShadowsocksOutboundOptions)
			if outbounds[1].Tag != "node-2" || opts2.Method != "2022-blake3-aes-128-gcm" || opts2.Password != "my:secret" || opts2.ServerPort != 8389 {
				t.Fatalf("unexpected second outbound: tag=%q opts=%+v", outbounds[1].Tag, opts2)
			}
		})
	}
}

func TestParseShadowsocksLink_Errors(t *testing.T) {
	cases := []string{
		"vmess://abc",
		"ss://no-userinfo.example.com:8388",
		"ss://invalidbase64@example.com:8388",
	}
	for _, link := range cases {
		if _, err := parseLink(link); err == nil {
			t.Errorf("expected error for %q", link)
		}
	}
}
