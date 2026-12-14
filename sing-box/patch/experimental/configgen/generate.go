package configgen

import (
	"context"
	"net/http"
	"os"
)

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

func GenerateFile(ctx context.Context, configPath string) (string, error) {
	cfg, err := Load(configPath)
	if err != nil {
		return "", err
	}

	rendered, err := Generate(ctx, cfg)
	if err != nil {
		return "", err
	}

	outPath, err := outputPath(cfg.Output)
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(outPath, rendered, 0o644); err != nil {
		return "", err
	}
	return outPath, nil
}
