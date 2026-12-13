package subscription

import (
	"context"
	"errors"
	"slices"

	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/include"
	"github.com/sagernet/sing-box/option"
	singjson "github.com/sagernet/sing/common/json"
	"github.com/sagernet/sing/service"
)

func parseSingBox(ctx context.Context, content []byte) ([]option.Outbound, error) {
	pctx := service.ContextWithDefaultRegistry(include.Context(ctx))
	options, err := singjson.UnmarshalExtendedContext[option.Options](pctx, content)
	if err != nil {
		return nil, err
	}

	outbounds := slices.DeleteFunc(options.Outbounds, isBuiltInOutbound)
	if len(outbounds) == 0 {
		return nil, errors.New("no servers found")
	}
	return outbounds, nil
}

func isBuiltInOutbound(outbound option.Outbound) bool {
	switch outbound.Type {
	case C.TypeDirect, C.TypeBlock, C.TypeDNS, C.TypeSelector, C.TypeURLTest:
		return true
	default:
		return false
	}
}
