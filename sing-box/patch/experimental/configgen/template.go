package configgen

import (
	"bytes"
	"encoding/json"
	"strings"
	"text/template"
)

type ruleGroup struct {
	Domains        []string
	DomainSuffixes []string
	IPCIDRs        []string
	RuleSets       []string
}

type templateData struct {
	Gateway      string
	ClashAPIPort int

	Selector selectorGroup
	URLTest  *selectorGroup
	Groups   []selectorGroup
	Nodes    []json.RawMessage

	Direct ruleGroup
	Proxy  ruleGroup
	Block  ruleGroup

	DNSRules   []DNSRule
	RouteRules []RouteRule
	RuleSets   []RuleSet
}

func newTemplateData(cfg *Config, outbounds *outboundSet) templateData {
	return templateData{
		Gateway:      cfg.Gateway,
		ClashAPIPort: cfg.ClashAPIPort,
		Selector:     outbounds.Selector,
		URLTest:      outbounds.URLTest,
		Groups:       outbounds.Groups,
		Nodes:        outbounds.Nodes,
		Direct: ruleGroup{
			Domains:        directDomains(cfg, outbounds.Servers),
			DomainSuffixes: cfg.Direct.DomainSuffix,
			IPCIDRs:        cfg.Direct.IPCIDR,
			RuleSets:       cfg.Direct.RuleSet,
		},
		Proxy: ruleGroup{
			Domains:        cfg.Proxy.Domain,
			DomainSuffixes: cfg.Proxy.DomainSuffix,
			IPCIDRs:        cfg.Proxy.IPCIDR,
			RuleSets:       cfg.Proxy.RuleSet,
		},
		Block: ruleGroup{
			Domains:        cfg.Block.Domain,
			DomainSuffixes: cfg.Block.DomainSuffix,
			RuleSets:       cfg.Block.RuleSet,
		},
		DNSRules:   cfg.DNSRules,
		RouteRules: cfg.RouteRules,
		RuleSets:   cfg.RuleSets,
	}
}

func loadTemplate(baseDir, name string) (*template.Template, error) {
	tmplBytes, err := readInput(baseDir, name)
	if err != nil {
		return nil, err
	}
	return template.New("sing-box").
		Option("missingkey=error").
		Funcs(template.FuncMap{
			"json": marshalJSON,
		}).
		Parse(string(tmplBytes))
}

func renderTemplate(tmpl *template.Template, data templateData) ([]byte, error) {
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func marshalJSON(v any) (string, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return "", err
	}
	return strings.TrimSuffix(buf.String(), "\n"), nil
}
