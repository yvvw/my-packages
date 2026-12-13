package configgen

import (
	"context"
	"net/http"
	"os"
)

// Generate renders the sing-box configuration described by cfg.
func Generate(ctx context.Context, cfg *Config) ([]byte, error) {
	return generate(ctx, cfg, nil)
}

func generate(ctx context.Context, cfg *Config, client *http.Client) ([]byte, error) {
	tmpl, err := loadTemplate(cfg.baseDir, cfg.Template)
	if err != nil {
		return nil, err
	}

	subNodes, err := fetchSubscriptions(ctx, cfg, client)
	if err != nil {
		return nil, err
	}

	outbounds, err := buildOutbounds(ctx, cfg, subNodes)
	if err != nil {
		return nil, err
	}

	return renderTemplate(tmpl, newTemplateData(cfg, outbounds))
}

// GenerateFile loads the TOML config at configPath, generates the sing-box
// configuration, writes it to the configured output path, and returns that path.
func GenerateFile(ctx context.Context, configPath string) (string, error) {
	cfg, err := Load(configPath)
	if err != nil {
		return "", err
	}

	rendered, err := Generate(ctx, cfg)
	if err != nil {
		return "", err
	}

	outPath := outputPath(cfg.baseDir, cfg.Output)
	if err := os.WriteFile(outPath, rendered, 0o644); err != nil {
		return "", err
	}
	return outPath, nil
}
