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

func TestParseClash_HostsReplacementAndPreservation(t *testing.T) {
	yamlContent := `
hosts:
  jn6259wd14.feishupkg.net: rm1864yp35.larkenterprise.net
  ip-alias.example.com: 183.134.24.6
  Trojan.Example.COM.: trojan-target.example.com
  " vmess.example.com ":
    - ""
    - 123
    - " vmess-target.example.com "
    - ignored-second.example.com
  empty-str.example.com: "   "
  empty-list.example.com: []
  null-val.example.com: null
  num-val.example.com: 42
  bool-val.example.com: true
  map-val.example.com:
    nested: value
  " ": ignored.example.com
  ".": ignored-dot.example.com
  dot-target.example.com: "."
proxies:
  - name: ss-obfs
    type: ss
    server: jn6259wd14.feishupkg.net
    port: 8388
    cipher: aes-128-gcm
    password: pw
    plugin: obfs
    plugin-opts:
      mode: http
      host: 193629f5712c.microsoft.com
  - name: ss-ip
    type: ss
    server: ip-alias.example.com
    port: 8388
    cipher: aes-128-gcm
    password: pw
  - name: trojan-ws
    type: trojan
    server: trojan.example.com
    port: 443
    password: pw
    sni: tsni.example.com
    network: ws
    ws-opts:
      path: /ws
      headers:
        Host: ws-host.example.com
  - name: vmess-h2
    type: vmess
    server: " VMESS.EXAMPLE.COM. "
    port: 443
    uuid: 11111111-1111-1111-1111-111111111111
    tls: true
    servername: vsni.example.com
    network: h2
    h2-opts:
      path: /h2
      host: [h2-host.example.com]
  - name: unmatched
    type: ss
    server: unmatched.example.com
    port: 8388
    cipher: aes-128-gcm
    password: pw
  - name: ignored-empty
    type: ss
    server: empty-str.example.com
    port: 8388
    cipher: aes-128-gcm
    password: pw
  - name: ignored-list
    type: ss
    server: empty-list.example.com
    port: 8388
    cipher: aes-128-gcm
    password: pw
  - name: ignored-null
    type: ss
    server: null-val.example.com
    port: 8388
    cipher: aes-128-gcm
    password: pw
  - name: ignored-num
    type: ss
    server: num-val.example.com
    port: 8388
    cipher: aes-128-gcm
    password: pw
  - name: ignored-bool
    type: ss
    server: bool-val.example.com
    port: 8388
    cipher: aes-128-gcm
    password: pw
  - name: ignored-map
    type: ss
    server: map-val.example.com
    port: 8388
    cipher: aes-128-gcm
    password: pw
  - name: ignored-dot-target
    type: ss
    server: dot-target.example.com
    port: 8388
    cipher: aes-128-gcm
    password: pw
`

	outbounds, err := parseClash(context.Background(), []byte(yamlContent))
	if err != nil {
		t.Fatalf("parseClash failed: %v", err)
	}
	if len(outbounds) != 12 {
		t.Fatalf("got %d outbounds, want 12", len(outbounds))
	}

	ssObfs := outbounds[0].Options.(*option.ShadowsocksOutboundOptions)
	if ssObfs.Server != "rm1864yp35.larkenterprise.net" {
		t.Errorf("ss-obfs server = %q, want %q", ssObfs.Server, "rm1864yp35.larkenterprise.net")
	}
	if ssObfs.PluginOptions != "obfs=http;obfs-host=193629f5712c.microsoft.com" {
		t.Errorf("ss-obfs plugin_opts = %q, want %q", ssObfs.PluginOptions, "obfs=http;obfs-host=193629f5712c.microsoft.com")
	}

	ssIP := outbounds[1].Options.(*option.ShadowsocksOutboundOptions)
	if ssIP.Server != "183.134.24.6" {
		t.Errorf("ss-ip server = %q, want %q", ssIP.Server, "183.134.24.6")
	}

	trojan := outbounds[2].Options.(*option.TrojanOutboundOptions)
	if trojan.Server != "trojan-target.example.com" {
		t.Errorf("trojan server = %q, want %q", trojan.Server, "trojan-target.example.com")
	}
	if trojan.TLS.ServerName != "tsni.example.com" {
		t.Errorf("trojan sni = %q, want %q", trojan.TLS.ServerName, "tsni.example.com")
	}
	if got := trojan.Transport.WebsocketOptions.Headers["Host"]; len(got) != 1 || got[0] != "ws-host.example.com" {
		t.Errorf("trojan ws Host header = %v, want [ws-host.example.com]", got)
	}

	vmess := outbounds[3].Options.(*option.VMessOutboundOptions)
	if vmess.Server != "vmess-target.example.com" {
		t.Errorf("vmess server = %q, want %q", vmess.Server, "vmess-target.example.com")
	}
	if vmess.TLS.ServerName != "vsni.example.com" {
		t.Errorf("vmess server_name = %q, want %q", vmess.TLS.ServerName, "vsni.example.com")
	}
	if len(vmess.Transport.HTTPOptions.Host) != 1 || vmess.Transport.HTTPOptions.Host[0] != "h2-host.example.com" {
		t.Errorf("vmess h2 host = %v, want [h2-host.example.com]", vmess.Transport.HTTPOptions.Host)
	}

	wantUnchanged := map[int]string{
		4:  "unmatched.example.com",
		5:  "empty-str.example.com",
		6:  "empty-list.example.com",
		7:  "null-val.example.com",
		8:  "num-val.example.com",
		9:  "bool-val.example.com",
		10: "map-val.example.com",
		11: "dot-target.example.com",
	}
	for idx, want := range wantUnchanged {
		ss := outbounds[idx].Options.(*option.ShadowsocksOutboundOptions)
		if ss.Server != want {
			t.Errorf("%s server = %q, want unchanged %q", outbounds[idx].Tag, ss.Server, want)
		}
	}
}

func TestParseClash_NoHostsSectionNoOp(t *testing.T) {
	yamlContent := `
proxies:
  - name: ss-plain
    type: ss
    server: jn6259wd14.feishupkg.net
    port: 8388
    cipher: aes-128-gcm
    password: pw
    plugin: obfs
    plugin-opts:
      mode: http
      host: 193629f5712c.microsoft.com
`
	outbounds, err := parseClash(context.Background(), []byte(yamlContent))
	if err != nil {
		t.Fatalf("parseClash failed: %v", err)
	}
	if len(outbounds) != 1 {
		t.Fatalf("got %d outbounds, want 1", len(outbounds))
	}
	ss := outbounds[0].Options.(*option.ShadowsocksOutboundOptions)
	if ss.Server != "jn6259wd14.feishupkg.net" {
		t.Errorf("server = %q, want unchanged %q", ss.Server, "jn6259wd14.feishupkg.net")
	}
	if ss.PluginOptions != "obfs=http;obfs-host=193629f5712c.microsoft.com" {
		t.Errorf("plugin_opts = %q, want %q", ss.PluginOptions, "obfs=http;obfs-host=193629f5712c.microsoft.com")
	}
}

func TestParseClash_HostsChainedAndCyclic(t *testing.T) {
	yamlContent := `
hosts:
  chain-a.example.com: chain-b.example.com
  CHAIN-B.EXAMPLE.COM.: chain-c.example.com
  self.example.com: self.example.com
  loop-a.example.com: loop-b.example.com
  loop-b.example.com: loop-a.example.com
  lolli-a.example.com: lolli-b.example.com
  lolli-b.example.com: lolli-c.example.com
  lolli-c.example.com: lolli-b.example.com
proxies:
  - name: chain
    type: ss
    server: chain-a.example.com
    port: 8388
    cipher: aes-128-gcm
    password: pw
  - name: self
    type: ss
    server: self.example.com
    port: 8388
    cipher: aes-128-gcm
    password: pw
  - name: loop2
    type: ss
    server: loop-a.example.com
    port: 8388
    cipher: aes-128-gcm
    password: pw
  - name: lollipop
    type: ss
    server: lolli-a.example.com
    port: 8388
    cipher: aes-128-gcm
    password: pw
`
	outbounds, err := parseClash(context.Background(), []byte(yamlContent))
	if err != nil {
		t.Fatalf("parseClash failed: %v", err)
	}
	if len(outbounds) != 4 {
		t.Fatalf("got %d outbounds, want 4", len(outbounds))
	}

	wants := []struct {
		tag    string
		server string
	}{
		{tag: "chain", server: "chain-c.example.com"},
		{tag: "self", server: "self.example.com"},
		{tag: "loop2", server: "loop-a.example.com"},
		{tag: "lollipop", server: "lolli-a.example.com"},
	}
	for i, want := range wants {
		ss := outbounds[i].Options.(*option.ShadowsocksOutboundOptions)
		if ss.Server != want.server {
			t.Errorf("%s server = %q, want %q", want.tag, ss.Server, want.server)
		}
	}
}

func TestParseClash_HostsHopLimit(t *testing.T) {
	makeChain := func(hops int) clashHosts {
		h := make(clashHosts, hops)
		for i := range hops {
			h[hopName(i)] = hopName(i + 1)
		}
		return h
	}

	exact := makeChain(maxClashHostHops)
	if got, want := exact.resolve(hopName(0)), hopName(maxClashHostHops); got != want {
		t.Errorf("chain of %d hops resolved to %q, want %q", maxClashHostHops, got, want)
	}

	over := makeChain(maxClashHostHops + 1)
	if got, want := over.resolve(hopName(0)), hopName(0); got != want {
		t.Errorf("chain of %d hops resolved to %q, want original %q", maxClashHostHops+1, got, want)
	}
}

func hopName(i int) string {
	return "h" + string(rune('a'+i)) + ".example.com"
}
