package configgen

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"testing"
)

var updateGolden = flag.Bool("update", false, "update golden files")

func TestGenerate_Golden(t *testing.T) {
	cfgPath := filepath.Join("testdata", "golden", "config.toml")
	goldenPath := filepath.Join("testdata", "golden", "expected.json")

	cfg, err := Load(cfgPath)
	if err != nil {
		t.Fatalf("Load golden config: %v", err)
	}

	got, err := Generate(context.Background(), cfg)
	if err != nil {
		t.Fatalf("Generate failed: %v", err)
	}
	if !json.Valid(got) {
		t.Fatalf("generated output is not valid JSON:\n%s", string(got))
	}

	normalizedGot := normalizeNewlines(got)
	if *updateGolden {
		if err := os.WriteFile(goldenPath, normalizedGot, 0o644); err != nil {
			t.Fatalf("update golden file: %v", err)
		}
		return
	}

	want, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatalf("read golden file: %v", err)
	}
	if !bytes.Equal(normalizedGot, normalizeNewlines(want)) {
		t.Fatalf("output mismatch against %s.\nRun `go test -update` to refresh if intentional.\ngot:\n%s\nwant:\n%s", goldenPath, normalizedGot, want)
	}
}

func normalizeNewlines(b []byte) []byte {
	return bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n"))
}
