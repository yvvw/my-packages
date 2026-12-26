package subscription

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing/common/json/badoption"
	N "github.com/sagernet/sing/common/network"
	"gopkg.in/yaml.v3"
)

type clashConfig struct {
	Hosts   map[string]any `yaml:"hosts"`
	Proxies []clashProxy   `yaml:"proxies"`
}

const maxClashHostHops = 16

type clashHosts map[string]string

type clashConverter func(p clashProxy) (outboundType string, options any, keep bool)

var clashConverters = map[string]clashConverter{
	"anytls":       convertClashAnyTLS,
	"ss":           convertClashShadowsocks,
	"shadowsocks":  convertClashShadowsocks,
	"ssr":          convertClashShadowsocksR,
	"shadowsocksr": convertClashShadowsocksR,
	"trojan":       convertClashTrojan,
	"vmess":        convertClashVMess,
	"socks5":       convertClashSOCKS,
	"http":         convertClashHTTP,
}

func parseClash(_ context.Context, content []byte) ([]option.Outbound, error) {
	var cfg clashConfig
	if err := yaml.Unmarshal(content, &cfg); err != nil {
		return nil, fmt.Errorf("parse clash config: %w", err)
	}

	hosts := parseClashHosts(cfg.Hosts)

	var outbounds []option.Outbound
	for _, proxy := range cfg.Proxies {
		convert, ok := clashConverters[proxy.stringValue("type")]
		if !ok {
			continue
		}
		outboundType, opts, keep := convert(proxy)
		if !keep {
			continue
		}
		if len(hosts) > 0 {
			applyClashHosts(opts, hosts)
		}
		outbounds = append(outbounds, option.Outbound{
			Type:    outboundType,
			Tag:     proxy.stringValue("name"),
			Options: opts,
		})
	}
	if len(outbounds) == 0 {
		return nil, errors.New("no servers found")
	}
	return outbounds, nil
}

func parseClashHosts(raw map[string]any) clashHosts {
	if len(raw) == 0 {
		return nil
	}
	hosts := make(clashHosts, len(raw))
	for rawKey, rawVal := range raw {
		key := normalizeClashHostKey(rawKey)
		if key == "" {
			continue
		}
		target := firstHostTarget(rawVal)
		if target == "" || normalizeClashHostKey(target) == "" {
			continue
		}
		hosts[key] = target
	}
	if len(hosts) == 0 {
		return nil
	}
	return hosts
}

func normalizeClashHostKey(s string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(s)), ".")
}

func firstHostTarget(value any) string {
	switch v := value.(type) {
	case string:
		return strings.TrimSpace(v)
	case []string:
		for _, item := range v {
			if s := strings.TrimSpace(item); s != "" {
				return s
			}
		}
	case []any:
		for _, item := range v {
			if s, ok := item.(string); ok {
				if trimmed := strings.TrimSpace(s); trimmed != "" {
					return trimmed
				}
			}
		}
	}
	return ""
}

func (h clashHosts) resolve(server string) string {
	if len(h) == 0 {
		return server
	}
	key := normalizeClashHostKey(server)
	if key == "" {
		return server
	}
	next, ok := h[key]
	if !ok {
		return server
	}

	visited := map[string]struct{}{key: {}}
	current := server
	for range maxClashHostHops {
		nextKey := normalizeClashHostKey(next)
		if nextKey == "" {
			return current
		}
		if _, seen := visited[nextKey]; seen {
			return server
		}
		visited[nextKey] = struct{}{}
		current = next
		key = nextKey
		next, ok = h[key]
		if !ok {
			return current
		}
	}
	return server
}

func applyClashHosts(opts any, hosts clashHosts) {
	wrapper, ok := opts.(option.ServerOptionsWrapper)
	if !ok {
		return
	}
	serverOpts := wrapper.TakeServerOptions()
	if resolved := hosts.resolve(serverOpts.Server); resolved != serverOpts.Server {
		serverOpts.Server = resolved
		wrapper.ReplaceServerOptions(serverOpts)
	}
}

func clashServerOptions(p clashProxy) option.ServerOptions {
	return option.ServerOptions{
		Server:     p.stringValue("server"),
		ServerPort: uint16(p.intValue("port")),
	}
}

func clashNetworkList(p clashProxy) option.NetworkList {
	if !p.boolValue("udp") {
		return N.NetworkTCP
	}
	return ""
}

func convertClashAnyTLS(p clashProxy) (string, any, bool) {
	tlsOpts := &option.OutboundTLSOptions{
		Enabled:    true,
		ServerName: p.stringValue("sni"),
		Insecure:   true,
		ALPN:       p.stringList("alpn"),
	}
	if fingerprint := p.stringValue("client-fingerprint"); fingerprint != "" {
		tlsOpts.UTLS = &option.OutboundUTLSOptions{
			Enabled:     true,
			Fingerprint: fingerprint,
		}
	}
	if ech := p.mapValue("ech-opts"); ech.boolValue("enable") {
		tlsOpts.ECH = &option.OutboundECHOptions{
			Enabled:         true,
			QueryServerName: ech.stringValue("query-server-name"),
		}
		if cfg := ech.stringValue("config"); cfg != "" {
			tlsOpts.ECH.Config = badoption.Listable[string]{cfg}
		}
	}
	if cert, key := p.stringValue("certificate"), p.stringValue("private-key"); cert != "" && key != "" {
		tlsOpts.ClientCertificate = badoption.Listable[string]{cert}
		tlsOpts.ClientKey = badoption.Listable[string]{key}
	}

	return C.TypeAnyTLS, &option.AnyTLSOutboundOptions{
		ServerOptions: clashServerOptions(p),
		OutboundTLSOptionsContainer: option.OutboundTLSOptionsContainer{
			TLS: tlsOpts,
		},
		Password: p.stringValue("password"),
		IdleSessionCheckInterval: badoption.Duration(
			time.Duration(p.intValue("idle-session-check-interval")) * time.Second,
		),
		IdleSessionTimeout: badoption.Duration(
			time.Duration(p.intValue("idle-session-timeout")) * time.Second,
		),
		MinIdleSession: p.intValue("min-idle-session"),
	}, true
}

func convertClashShadowsocks(p clashProxy) (string, any, bool) {
	rawPlugin := p.stringValue("plugin")
	pluginName := normalizeShadowsocksPlugin(rawPlugin)
	if pluginName == "shadow-tls" {
		return "", nil, false
	}

	return C.TypeShadowsocks, &option.ShadowsocksOutboundOptions{
		ServerOptions: clashServerOptions(p),
		Password:      p.stringValue("password"),
		Method:        normalizeShadowsocksCipher(p.stringValue("cipher")),
		Plugin:        pluginName,
		PluginOptions: buildShadowsocksPluginOpts(rawPlugin, p.mapValue("plugin-opts")),
		Network:       clashNetworkList(p),
	}, true
}

func convertClashShadowsocksR(p clashProxy) (string, any, bool) {
	return C.TypeShadowsocksR, &option.ShadowsocksROutboundOptions{
		ServerOptions: clashServerOptions(p),
		Password:      p.stringValue("password"),
		Method:        normalizeShadowsocksCipher(p.stringValue("cipher")),
		Protocol:      p.stringValue("protocol"),
		ProtocolParam: p.stringValue("protocol-param"),
		Obfs:          p.stringValue("obfs"),
		ObfsParam:     p.stringValue("obfs-param"),
		Network:       clashNetworkList(p),
	}, true
}

func convertClashTrojan(p clashProxy) (string, any, bool) {
	return C.TypeTrojan, &option.TrojanOutboundOptions{
		ServerOptions: clashServerOptions(p),
		Password:      p.stringValue("password"),
		OutboundTLSOptionsContainer: option.OutboundTLSOptionsContainer{
			TLS: &option.OutboundTLSOptions{
				Enabled:    true,
				ALPN:       p.stringList("alpn"),
				ServerName: p.stringValue("sni"),
				Insecure:   p.boolValue("skip-cert-verify"),
			},
		},
		Transport: buildClashTransport(p, false),
		Network:   clashNetworkList(p),
	}, true
}

func convertClashVMess(p clashProxy) (string, any, bool) {
	return C.TypeVMess, &option.VMessOutboundOptions{
		ServerOptions: clashServerOptions(p),
		UUID:          p.stringValue("uuid"),
		Security:      p.stringValue("cipher"),
		AlterId:       p.intValue("alterId", "alter-id"),
		OutboundTLSOptionsContainer: option.OutboundTLSOptionsContainer{
			TLS: &option.OutboundTLSOptions{
				Enabled:    p.boolValue("tls"),
				ServerName: p.stringValue("servername", "server-name", "sni"),
				Insecure:   p.boolValue("skip-cert-verify"),
			},
		},
		Transport: buildClashTransport(p, true),
		Network:   clashNetworkList(p),
	}, true
}

func convertClashSOCKS(p clashProxy) (string, any, bool) {
	if p.boolValue("tls") {
		return "", nil, false
	}
	return C.TypeSOCKS, &option.SOCKSOutboundOptions{
		ServerOptions: clashServerOptions(p),
		Username:      p.stringValue("username", "user"),
		Password:      p.stringValue("password"),
		Network:       clashNetworkList(p),
	}, true
}

func convertClashHTTP(p clashProxy) (string, any, bool) {
	if p.boolValue("tls") {
		return "", nil, false
	}
	return C.TypeHTTP, &option.HTTPOutboundOptions{
		ServerOptions: clashServerOptions(p),
		Username:      p.stringValue("username", "user"),
		Password:      p.stringValue("password"),
	}, true
}

func normalizeShadowsocksCipher(cipher string) string {
	if cipher == "dummy" {
		return "none"
	}
	return cipher
}

func normalizeShadowsocksPlugin(plugin string) string {
	if plugin == "obfs" {
		return "obfs-local"
	}
	return plugin
}

type pluginOptMapping struct {
	clashKey string
	singKey  string
}

var shadowsocksPluginMappings = map[string][]pluginOptMapping{
	"obfs": {
		{clashKey: "mode", singKey: "obfs"},
		{clashKey: "host", singKey: "obfs-host"},
	},
	"v2ray-plugin": {
		{clashKey: "mode", singKey: "mode"},
		{clashKey: "tls", singKey: "tls"},
		{clashKey: "host", singKey: "host"},
		{clashKey: "path", singKey: "path"},
	},
}

func buildShadowsocksPluginOpts(plugin string, opts clashProxy) string {
	mappings, ok := shadowsocksPluginMappings[plugin]
	if !ok || len(opts) == 0 {
		return ""
	}
	parts := make([]string, 0, len(mappings))
	for _, m := range mappings {
		val, exists := opts[m.clashKey]
		if !exists || val == nil {
			continue
		}
		parts = append(parts, fmt.Sprintf("%s=%v", m.singKey, val))
	}
	return strings.Join(parts, ";")
}

func buildClashTransport(p clashProxy, allowHTTP bool) *option.V2RayTransportOptions {
	switch p.stringValue("network") {
	case "http":
		if !allowHTTP {
			return nil
		}
		httpOpts := p.mapValue("http-opts")
		return &option.V2RayTransportOptions{
			Type: C.V2RayTransportTypeHTTP,
			HTTPOptions: option.V2RayHTTPOptions{
				Method:  httpOpts.stringValue("method"),
				Path:    httpOpts.firstString("path"),
				Headers: httpOpts.headers("headers"),
			},
		}
	case "h2":
		if !allowHTTP {
			return nil
		}
		h2Opts := p.mapValue("h2-opts")
		return &option.V2RayTransportOptions{
			Type: C.V2RayTransportTypeHTTP,
			HTTPOptions: option.V2RayHTTPOptions{
				Path: h2Opts.stringValue("path"),
				Host: h2Opts.stringList("host"),
			},
		}
	case "grpc":
		grpcOpts := p.mapValue("grpc-opts")
		return &option.V2RayTransportOptions{
			Type: C.V2RayTransportTypeGRPC,
			GRPCOptions: option.V2RayGRPCOptions{
				ServiceName: grpcOpts.stringValue("grpc-service-name", "service-name"),
			},
		}
	case "ws":
		wsOpts := p.mapValue("ws-opts")
		return &option.V2RayTransportOptions{
			Type: C.V2RayTransportTypeWebsocket,
			WebsocketOptions: option.V2RayWebsocketOptions{
				Path:                wsOpts.stringValue("path"),
				Headers:             wsOpts.headers("headers"),
				MaxEarlyData:        uint32(wsOpts.intValue("max-early-data")),
				EarlyDataHeaderName: wsOpts.stringValue("early-data-header-name"),
			},
		}
	default:
		return nil
	}
}
