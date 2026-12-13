package subscription

import (
	"context"
	"testing"

	C "github.com/sagernet/sing-box/constant"
)

func TestParseSingBox_FiltersBuiltIns(t *testing.T) {
	content := `{
		"outbounds": [
			{"type": "direct", "tag": "direct"},
			{"type": "block", "tag": "block"},
			{"type": "selector", "tag": "sel", "outbounds": ["node-1"]},
			{"type": "urltest", "tag": "auto", "outbounds": ["node-1"]},
			{"type": "shadowsocks", "tag": "node-1", "server": "s.example.com", "server_port": 8388, "method": "aes-128-gcm", "password": "pwd"}
		]
	}`

	outbounds, err := parseSingBox(context.Background(), []byte(content))
	if err != nil {
		t.Fatalf("parseSingBox failed: %v", err)
	}
	if len(outbounds) != 1 || outbounds[0].Tag != "node-1" || outbounds[0].Type != C.TypeShadowsocks {
		t.Fatalf("unexpected outbounds: %+v", outbounds)
	}
}

func TestParseSingBox_EmptyAfterFilter(t *testing.T) {
	content := `{"outbounds": [{"type": "direct", "tag": "direct"}]}`
	if _, err := parseSingBox(context.Background(), []byte(content)); err == nil {
		t.Fatal("expected error when only built-in outbounds exist")
	}
}
