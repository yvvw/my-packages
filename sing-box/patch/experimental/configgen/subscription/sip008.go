package subscription

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/option"
)

type sip008Document struct {
	Version int            `json:"version"`
	Servers []sip008Server `json:"servers"`
}

type sip008Server struct {
	ID         string `json:"id"`
	Remarks    string `json:"remarks"`
	Server     string `json:"server"`
	ServerPort int    `json:"server_port"`
	Password   string `json:"password"`
	Method     string `json:"method"`
	Plugin     string `json:"plugin"`
	PluginOpts string `json:"plugin_opts"`
}

func parseSIP008(_ context.Context, content []byte) ([]option.Outbound, error) {
	var doc sip008Document
	if err := json.Unmarshal(content, &doc); err != nil {
		return nil, fmt.Errorf("parse SIP008 document: %w", err)
	}
	if len(doc.Servers) == 0 {
		return nil, errors.New("no servers found")
	}

	outbounds := make([]option.Outbound, 0, len(doc.Servers))
	for _, s := range doc.Servers {
		outbounds = append(outbounds, option.Outbound{
			Type: C.TypeShadowsocks,
			Tag:  s.Remarks,
			Options: &option.ShadowsocksOutboundOptions{
				ServerOptions: option.ServerOptions{
					Server:     s.Server,
					ServerPort: uint16(s.ServerPort),
				},
				Password:      s.Password,
				Method:        s.Method,
				Plugin:        s.Plugin,
				PluginOptions: s.PluginOpts,
			},
		})
	}
	return outbounds, nil
}
