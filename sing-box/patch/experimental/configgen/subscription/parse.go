package subscription

import (
	"context"
	"errors"
	"fmt"

	"github.com/sagernet/sing-box/option"
)

type parser struct {
	name  string
	parse func(ctx context.Context, content []byte) ([]option.Outbound, error)
}

// Order matters: YAML is a superset of JSON, so sing-box JSON must be tried before Clash.
var parsers = []parser{
	{name: "sing-box", parse: parseSingBox},
	{name: "clash", parse: parseClash},
	{name: "sip008", parse: parseSIP008},
	{name: "links", parse: parseLinks},
}

// Parse detects the subscription format of content and converts it to sing-box outbounds.
func Parse(ctx context.Context, content []byte) ([]option.Outbound, error) {
	var errs []error
	for _, p := range parsers {
		outbounds, err := p.parse(ctx, content)
		if len(outbounds) > 0 {
			return outbounds, nil
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", p.name, err))
		}
	}
	return nil, fmt.Errorf("no outbounds found: %w", errors.Join(errs...))
}
