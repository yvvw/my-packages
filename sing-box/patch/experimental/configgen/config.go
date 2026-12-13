package configgen

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
)

// Config describes a sing-box configuration generation file.
type Config struct {
	Template      string         `toml:"template"`
	Output        string         `toml:"output"`
	Gateway       string         `toml:"gateway"`
	ClashAPIPort  int            `toml:"clash_api_port"`
	Outbounds     OutboundConfig `toml:"outbounds"`
	Subscriptions []Subscription `toml:"subscriptions"`
	Direct        DirectRules    `toml:"direct"`
	Proxy         AddressRules   `toml:"proxy"`
	Block         DomainRules    `toml:"block"`
	DNSRules      []DNSRule      `toml:"dns_rules"`
	RouteRules    []RouteRule    `toml:"route_rules"`
	RuleSets      []RuleSet      `toml:"rule_sets"`

	baseDir string
}

// OutboundConfig configures top-level outbound groups.
type OutboundConfig struct {
	Default string   `toml:"default"`
	URLTest []string `toml:"urltest"`
}

// Subscription defines a single subscription source and its per-group overrides.
type Subscription struct {
	Name           string   `toml:"name"`
	URL            string   `toml:"url"`
	Content        string   `toml:"content"`
	File           string   `toml:"file"`
	Default        string   `toml:"default"`
	Keywords       []string `toml:"keywords"`
	DomainResolver string   `toml:"domain_resolver"`
}

// DomainRules holds domain and rule-set matching criteria.
type DomainRules struct {
	Domain       []string `toml:"domain"`
	DomainSuffix []string `toml:"domain_suffix"`
	RuleSet      []string `toml:"rule_set"`
}

// AddressRules extends DomainRules with IP CIDR matching.
type AddressRules struct {
	DomainRules
	IPCIDR []string `toml:"ip_cidr"`
}

// DirectRules extends AddressRules with server-address inclusion.
type DirectRules struct {
	AddressRules
	IncludeServers bool `toml:"include_servers"`
}

// DNSRule represents a custom sing-box DNS rule rendered into the template.
type DNSRule struct {
	Server       string   `toml:"server" json:"server"`
	Domain       []string `toml:"domain" json:"domain,omitempty"`
	DomainSuffix []string `toml:"domain_suffix" json:"domain_suffix,omitempty"`
	RuleSet      []string `toml:"rule_set" json:"rule_set,omitempty"`
}

// RouteRule represents a custom sing-box route rule rendered into the template.
type RouteRule struct {
	Domain       []string `toml:"domain" json:"domain,omitempty"`
	DomainSuffix []string `toml:"domain_suffix" json:"domain_suffix,omitempty"`
	RuleSet      []string `toml:"rule_set" json:"rule_set,omitempty"`
	IPCIDR       []string `toml:"ip_cidr" json:"ip_cidr,omitempty"`
	Action       string   `toml:"action" json:"action"`
	Outbound     string   `toml:"outbound" json:"outbound"`
}

// RuleSet represents a remote binary rule-set entry rendered into the template.
type RuleSet struct {
	Tag            string `toml:"tag" json:"tag"`
	URL            string `toml:"url" json:"url"`
	Type           string `toml:"-" json:"type"`
	Format         string `toml:"-" json:"format"`
	HTTPClient     string `toml:"http_client" json:"http_client,omitempty"`
	DownloadDetour string `toml:"download_detour" json:"download_detour,omitempty"`
}

// Load reads, parses, applies defaults to, and validates the TOML config at path.
func Load(path string) (*Config, error) {
	absPath, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve config path: %w", err)
	}
	data, err := os.ReadFile(absPath)
	if err != nil {
		return nil, err
	}
	return Parse(data, filepath.Dir(absPath))
}

// Parse decodes TOML config bytes, using baseDir for relative path resolution.
func Parse(data []byte, baseDir string) (*Config, error) {
	var cfg Config
	md, err := toml.Decode(string(data), &cfg)
	if err != nil {
		return nil, err
	}
	if undecoded := md.Undecoded(); len(undecoded) > 0 {
		keys := make([]string, len(undecoded))
		for i, key := range undecoded {
			keys[i] = key.String()
		}
		return nil, fmt.Errorf("unknown config keys: %s", strings.Join(keys, ", "))
	}

	if baseDir == "" {
		baseDir, err = os.Getwd()
		if err != nil {
			return nil, fmt.Errorf("resolve working directory: %w", err)
		}
	} else {
		baseDir, err = filepath.Abs(baseDir)
		if err != nil {
			return nil, fmt.Errorf("resolve base directory: %w", err)
		}
	}
	cfg.baseDir = baseDir

	cfg.applyDefaults()
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	return &cfg, nil
}

func (c *Config) applyDefaults() {
	for i := range c.RuleSets {
		if c.RuleSets[i].Type == "" {
			c.RuleSets[i].Type = "remote"
		}
		if c.RuleSets[i].Format == "" {
			c.RuleSets[i].Format = "binary"
		}
	}
	for i := range c.RouteRules {
		if c.RouteRules[i].Action == "" {
			c.RouteRules[i].Action = "route"
		}
	}
}

func (c *Config) validate() error {
	if strings.TrimSpace(c.Template) == "" {
		return errors.New("template is required")
	}
	if strings.TrimSpace(c.Output) == "" {
		return errors.New("output is required")
	}
	if len(c.Subscriptions) == 0 {
		return errors.New("at least one subscription is required")
	}

	seenNames := make(map[string]struct{}, len(c.Subscriptions))
	for i, sub := range c.Subscriptions {
		if strings.TrimSpace(sub.Name) == "" {
			return fmt.Errorf("subscriptions[%d]: name is required", i)
		}
		if _, dup := seenNames[sub.Name]; dup {
			return fmt.Errorf("subscriptions[%d]: duplicate name %q", i, sub.Name)
		}
		seenNames[sub.Name] = struct{}{}

		sources := 0
		if sub.URL != "" {
			sources++
		}
		if sub.Content != "" {
			sources++
		}
		if sub.File != "" {
			sources++
		}
		if sources != 1 {
			return fmt.Errorf("subscription %q: exactly one of url, content, or file must be set", sub.Name)
		}

		if sub.URL != "" {
			u, err := url.Parse(sub.URL)
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
				return fmt.Errorf("subscription %q: invalid url %q (must be http or https)", sub.Name, sub.URL)
			}
		}
	}
	return nil
}
