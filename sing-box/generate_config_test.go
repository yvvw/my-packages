package generate_config

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"

	"github.com/sagernet/sing-box/experimental/configgen"
)

func TestGenerateConfig(t *testing.T) {
	const configPath = "config.toml"
	if _, err := os.Stat(configPath); errors.Is(err, os.ErrNotExist) {
		t.Skip("config.toml not present")
	}

	outPath, err := configgen.GenerateFile(context.Background(), configPath)
	if err != nil {
		t.Fatalf("generate config: %v", err)
	}

	outBytes, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read generated output: %v", err)
	}
	if !json.Valid(outBytes) {
		t.Fatalf("generated output %s is not valid JSON", outPath)
	}
}
