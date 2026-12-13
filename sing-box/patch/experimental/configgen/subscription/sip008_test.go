package subscription

import (
	"context"
	"testing"

	"github.com/sagernet/sing-box/option"
)

func TestParseSIP008(t *testing.T) {
	content := `{
		"version": 1,
		"servers": [
			{
				"id": "1",
				"remarks": "sip-node",
				"server": "sip.example.com",
				"server_port": 8388,
				"password": "secret",
				"method": "aes-256-gcm",
				"plugin": "v2ray-plugin",
				"plugin_opts": "tls;host=sip.example.com"
			}
		]
	}`

	outbounds, err := parseSIP008(context.Background(), []byte(content))
	if err != nil {
		t.Fatalf("parseSIP008 failed: %v", err)
	}
	if len(outbounds) != 1 {
		t.Fatalf("got %d outbounds, want 1", len(outbounds))
	}
	opts := outbounds[0].Options.(*option.ShadowsocksOutboundOptions)
	if outbounds[0].Tag != "sip-node" || opts.Server != "sip.example.com" || opts.ServerPort != 8388 || opts.PluginOptions != "tls;host=sip.example.com" {
		t.Fatalf("unexpected sip008 outbound: tag=%q opts=%+v", outbounds[0].Tag, opts)
	}
}

func TestParseSIP008_EmptyServers(t *testing.T) {
	if _, err := parseSIP008(context.Background(), []byte(`{"version":1,"servers":[]}`)); err == nil {
		t.Fatal("expected error for empty servers")
	}
}
