package configgen

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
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

func TestGenerateFile_OutputRelativeToWorkingDir(t *testing.T) {
	workDir := t.TempDir()
	cfgDir := filepath.Join(workDir, "sfx")

	writeTestFile(t, filepath.Join(cfgDir, "config.template"), `{"outbounds":[{{range $i, $n := .Nodes}}{{if $i}},{{end}}{{json $n}}{{end}}]}`)
	writeTestFile(t, filepath.Join(cfgDir, "config.toml"), `template = "config.template"
output = "generated.json"

[[subscriptions]]
name = "sub1"
content = '{"outbounds":[{"type":"shadowsocks","tag":"n1","server":"s.example.com","server_port":8388,"method":"aes-128-gcm","password":"p"}]}'
`)

	t.Chdir(workDir)
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}

	outPath, err := GenerateFile(context.Background(), filepath.Join("sfx", "config.toml"))
	if err != nil {
		t.Fatalf("GenerateFile failed: %v", err)
	}

	wantPath := filepath.Join(wd, "generated.json")
	if outPath != wantPath {
		t.Fatalf("outPath = %q, want %q", outPath, wantPath)
	}

	gotBytes, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read generated output: %v", err)
	}
	if !json.Valid(gotBytes) {
		t.Fatalf("generated output is not valid JSON:\n%s", string(gotBytes))
	}

	if _, err := os.Stat(filepath.Join(cfgDir, "generated.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unexpected file in config directory: err=%v", err)
	}
}
