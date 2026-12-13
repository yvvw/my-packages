package subscription

import (
	"context"
	"testing"
	"time"

	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/option"
	N "github.com/sagernet/sing/common/network"
)

func TestParseClash_AllProtocolsAndSkips(t *testing.T) {
	yamlContent := `
proxies:
  - name: n-anytls
    type: anytls
    server: anytls.example.com
    port: 443
    password: pw
    sni: sni.example.com
    alpn: [h2, http/1.1]
    client-fingerprint: chrome
    ech-opts:
      enable: true
      query-server-name: ech.example.com
      config: ech-cfg
    certificate: cert
    private-key: key
    idle-session-check-interval: 30
    idle-session-timeout: 60
    min-idle-session: 4
  - name: n-ss
    type: ss
    server: ss.example.com
    port: 8388
    cipher: dummy
    password: pw
    plugin: obfs
    plugin-opts:
      host: obfs.example.com
      mode: tls
    udp: true
  - name: n-ss-v2ray
    type: shadowsocks
    server: ss2.example.com
    port: 8388
    cipher: aes-128-gcm
    password: pw
    plugin: v2ray-plugin
    plugin-opts:
      path: /v2
      host: v2.example.com
      tls: true
      mode: websocket
  - name: n-ss-skip
    type: ss
    server: skip.example.com
    port: 8388
    cipher: aes-128-gcm
    password: pw
    plugin: shadow-tls
  - name: n-ssr
    type: ssr
    server: ssr.example.com
    port: 8389
    cipher: dummy
    password: pw
    protocol: origin
    protocol-param: pp
    obfs: plain
    obfs-param: op
  - name: n-trojan
    type: trojan
    server: trojan.example.com
    port: 443
    password: pw
    sni: tsni.example.com
    skip-cert-verify: true
    network: ws
    ws-opts:
      path: /ws
      headers:
        Host: ws.example.com
      max-early-data: 1024
      early-data-header-name: Sec-WebSocket-Protocol
  - name: n-vmess-grpc
    type: vmess
    server: vmess.example.com
    port: 8443
    uuid: 11111111-1111-1111-1111-111111111111
    cipher: auto
    alter-id: 2
    tls: true
    servername: vsni.example.com
    network: grpc
    grpc-opts:
      grpc-service-name: gun
    udp: true
  - name: n-vmess-h2
    type: vmess
    server: vmess2.example.com
    port: 443
    uuid: 11111111-1111-1111-1111-111111111111
    network: h2
    h2-opts:
      path: /h2
      host: [h2.example.com]
  - name: n-socks
    type: socks5
    server: socks.example.com
    port: 1080
    user: u
    password: p
  - name: n-socks-tls-skip
    type: socks5
    server: socks-tls.example.com
    port: 1080
    tls: true
  - name: n-http
    type: http
    server: http.example.com
    port: 8080
    username: hu
    password: hp
  - name: n-http-tls-skip
    type: http
    server: http-tls.example.com
    port: 8080
    tls: true
  - name: n-unknown
    type: wireguard
    server: wg.example.com
    port: 51820
`

	outbounds, err := parseClash(context.Background(), []byte(yamlContent))
	if err != nil {
		t.Fatalf("parseClash failed: %v", err)
	}
	if len(outbounds) != 9 {
		t.Fatalf("got %d outbounds, want 9", len(outbounds))
	}

	anytls := outbounds[0].Options.(*option.AnyTLSOutboundOptions)
	if outbounds[0].Type != C.TypeAnyTLS || !anytls.TLS.Insecure || anytls.TLS.UTLS.Fingerprint != "chrome" ||
		anytls.TLS.ECH.QueryServerName != "ech.example.com" || time.Duration(anytls.IdleSessionCheckInterval) != 30*time.Second ||
		anytls.MinIdleSession != 4 {
		t.Fatalf("unexpected anytls options: %+v", anytls)
	}

	ss := outbounds[1].Options.(*option.ShadowsocksOutboundOptions)
	if ss.Method != "none" || ss.Plugin != "obfs-local" || ss.PluginOptions != "obfs=tls;obfs-host=obfs.example.com" || ss.Network != "" {
		t.Fatalf("unexpected ss options: %+v", ss)
	}

	ssV2 := outbounds[2].Options.(*option.ShadowsocksOutboundOptions)
	if ssV2.PluginOptions != "mode=websocket;tls=true;host=v2.example.com;path=/v2" {
		t.Fatalf("unexpected deterministic v2ray plugin_opts: %q", ssV2.PluginOptions)
	}

	ssr := outbounds[3].Options.(*option.ShadowsocksROutboundOptions)
	if ssr.Method != "none" || ssr.Network != N.NetworkTCP {
		t.Fatalf("unexpected ssr options: %+v", ssr)
	}

	trojan := outbounds[4].Options.(*option.TrojanOutboundOptions)
	if trojan.Transport == nil || trojan.Transport.Type != C.V2RayTransportTypeWebsocket || trojan.Transport.WebsocketOptions.MaxEarlyData != 1024 {
		t.Fatalf("unexpected trojan options: %+v", trojan)
	}

	vmess := outbounds[5].Options.(*option.VMessOutboundOptions)
	if vmess.AlterId != 2 || vmess.Transport.Type != C.V2RayTransportTypeGRPC || vmess.Transport.GRPCOptions.ServiceName != "gun" {
		t.Fatalf("unexpected vmess options: %+v", vmess)
	}

	vmessH2 := outbounds[6].Options.(*option.VMessOutboundOptions)
	if vmessH2.Transport.Type != C.V2RayTransportTypeHTTP || vmessH2.Transport.HTTPOptions.Path != "/h2" {
		t.Fatalf("unexpected vmess h2 options: %+v", vmessH2)
	}

	socks := outbounds[7].Options.(*option.SOCKSOutboundOptions)
	if socks.Username != "u" || socks.Network != N.NetworkTCP {
		t.Fatalf("unexpected socks options: %+v", socks)
	}

	httpOut := outbounds[8].Options.(*option.HTTPOutboundOptions)
	if httpOut.Username != "hu" || httpOut.Password != "hp" {
		t.Fatalf("unexpected http options: %+v", httpOut)
	}
}
