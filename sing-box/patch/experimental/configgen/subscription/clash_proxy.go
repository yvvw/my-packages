package subscription

import (
	"fmt"
	"strconv"

	"github.com/sagernet/sing/common/json/badoption"
)

type clashProxy map[string]any

func (p clashProxy) stringValue(keys ...string) string {
	for _, key := range keys {
		if s, ok := anyToString(p[key]); ok {
			return s
		}
	}
	return ""
}

func (p clashProxy) intValue(keys ...string) int {
	for _, key := range keys {
		switch v := p[key].(type) {
		case int:
			return v
		case int64:
			return int(v)
		case uint64:
			return int(v)
		case float64:
			return int(v)
		case string:
			if n, err := strconv.Atoi(v); err == nil {
				return n
			}
			return 0
		}
	}
	return 0
}

func (p clashProxy) boolValue(keys ...string) bool {
	for _, key := range keys {
		switch v := p[key].(type) {
		case bool:
			return v
		case string:
			b, _ := strconv.ParseBool(v)
			return b
		case int:
			return v != 0
		case int64:
			return v != 0
		case uint64:
			return v != 0
		case float64:
			return v != 0
		}
	}
	return false
}

func (p clashProxy) mapValue(key string) clashProxy {
	return asClashProxy(p[key])
}

func (p clashProxy) stringList(key string) badoption.Listable[string] {
	return toStringList(p[key])
}

func (p clashProxy) firstString(key string) string {
	if list := toStringList(p[key]); len(list) > 0 {
		return list[0]
	}
	s, _ := anyToString(p[key])
	return s
}

func (p clashProxy) headers(key string) badoption.HTTPHeader {
	headerMap := p.mapValue(key)
	if len(headerMap) == 0 {
		return nil
	}
	headers := make(badoption.HTTPHeader, len(headerMap))
	for k, v := range headerMap {
		headers[k] = toStringList(v)
	}
	return headers
}

func asClashProxy(value any) clashProxy {
	switch m := value.(type) {
	case clashProxy:
		return m
	case map[string]any:
		return clashProxy(m)
	case map[any]any:
		result := make(clashProxy, len(m))
		for k, v := range m {
			result[fmt.Sprint(k)] = v
		}
		return result
	default:
		return nil
	}
}

func toStringList(value any) badoption.Listable[string] {
	switch v := value.(type) {
	case []string:
		return v
	case []any:
		result := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := anyToString(item); ok && s != "" {
				result = append(result, s)
			}
		}
		return result
	case string:
		if v != "" {
			return badoption.Listable[string]{v}
		}
	}
	return nil
}

func anyToString(value any) (string, bool) {
	switch v := value.(type) {
	case string:
		return v, true
	case int:
		return strconv.Itoa(v), true
	case int64:
		return strconv.FormatInt(v, 10), true
	case uint64:
		return strconv.FormatUint(v, 10), true
	case float64:
		return strconv.FormatInt(int64(v), 10), true
	case bool:
		return strconv.FormatBool(v), true
	default:
		return "", false
	}
}
