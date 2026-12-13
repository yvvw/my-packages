package subscription

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/option"
)

func parseLinks(_ context.Context, content []byte) ([]option.Outbound, error) {
	raw := string(content)
	if decoded, err := decodeBase64URLSafe(raw); err == nil {
		if outbounds, err := parseLinkLines(decoded); err == nil && len(outbounds) > 0 {
			return outbounds, nil
		}
	}
	return parseLinkLines(raw)
}

func parseLinkLines(content string) ([]option.Outbound, error) {
	content = strings.ReplaceAll(content, "\r\n", "\n")
	var outbounds []option.Outbound
	for line := range strings.SplitSeq(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if outbound, err := parseLink(line); err == nil {
			outbounds = append(outbounds, outbound)
		}
	}
	if len(outbounds) == 0 {
		return nil, errors.New("no servers found")
	}
	return outbounds, nil
}

func parseLink(link string) (option.Outbound, error) {
	scheme, _, ok := strings.Cut(link, "://")
	if !ok {
		return option.Outbound{}, errors.New("not a link")
	}
	switch scheme {
	case "ss":
		return parseShadowsocksLink(link)
	default:
		return option.Outbound{}, fmt.Errorf("unsupported scheme: %s", scheme)
	}
}

func parseShadowsocksLink(link string) (option.Outbound, error) {
	u, err := url.Parse(link)
	if err != nil {
		return option.Outbound{}, err
	}
	if u.User == nil {
		return option.Outbound{}, errors.New("missing user info")
	}

	var opts option.ShadowsocksOutboundOptions
	opts.Server = u.Hostname()
	opts.ServerPort = parsePort(u.Port())

	if password, hasPassword := u.User.Password(); hasPassword && password != "" {
		opts.Method = u.User.Username()
		opts.Password = password
	} else {
		userInfo, err := decodeBase64URLSafe(u.User.Username())
		if err != nil {
			return option.Outbound{}, fmt.Errorf("bad user info: %w", err)
		}
		// SplitN preserves ':' characters inside the password.
		parts := strings.SplitN(userInfo, ":", 2)
		if len(parts) != 2 {
			return option.Outbound{}, errors.New("bad user info")
		}
		opts.Method = parts[0]
		opts.Password = parts[1]
	}

	pluginName, pluginOpts, _ := strings.Cut(u.Query().Get("plugin"), ";")
	if pluginName == "simple-obfs" {
		pluginName = "obfs-local"
	}
	opts.Plugin = pluginName
	opts.PluginOptions = pluginOpts

	return option.Outbound{
		Type:    C.TypeShadowsocks,
		Tag:     u.Fragment,
		Options: &opts,
	}, nil
}

func parsePort(portStr string) uint16 {
	port, _ := strconv.ParseUint(portStr, 10, 16)
	return uint16(port)
}

func decodeBase64URLSafe(s string) (string, error) {
	s = strings.Trim(s, "\r\n")
	s = strings.ReplaceAll(s, " ", "-")
	s = strings.ReplaceAll(s, "/", "_")
	s = strings.ReplaceAll(s, "+", "-")
	s = strings.ReplaceAll(s, "=", "")
	decoded, err := base64.RawURLEncoding.DecodeString(s)
	return string(decoded), err
}
