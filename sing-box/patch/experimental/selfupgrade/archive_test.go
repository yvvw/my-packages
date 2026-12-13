package selfupgrade

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func buildTestTarGz(t *testing.T, entries map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gzw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gzw)
	for name, content := range entries {
		hdr := &tar.Header{
			Name:     name,
			Mode:     0o755,
			Size:     int64(len(content)),
			Typeflag: tar.TypeReg,
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gzw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func buildTestZip(t *testing.T, entries map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range entries {
		fw, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fw.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestExtractBinary(t *testing.T) {
	dir := t.TempDir()

	tgzPath := filepath.Join(dir, "box.tar.gz")
	if err := os.WriteFile(tgzPath, buildTestTarGz(t, map[string]string{
		"sing-box-1.14.1-linux-amd64/README.md": "readme",
		"sing-box-1.14.1-linux-amd64/sing-box":  "linux-bin",
	}), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := extractBinary(tgzPath, "sing-box-1.14.1-linux-amd64.tar.gz", &out); err != nil {
		t.Fatalf("extract tar.gz failed: %v", err)
	}
	if out.String() != "linux-bin" {
		t.Fatalf("got %q, want linux-bin", out.String())
	}

	zipPath := filepath.Join(dir, "box.zip")
	if err := os.WriteFile(zipPath, buildTestZip(t, map[string]string{
		"sing-box-1.14.1-windows-amd64/sing-box.exe": "win-bin",
	}), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := extractBinary(zipPath, "sing-box-1.14.1-windows-amd64.zip", &out); err != nil {
		t.Fatalf("extract zip failed: %v", err)
	}
	if out.String() != "win-bin" {
		t.Fatalf("got %q, want win-bin", out.String())
	}

	emptyTgz := filepath.Join(dir, "empty.tar.gz")
	if err := os.WriteFile(emptyTgz, buildTestTarGz(t, map[string]string{"other": "x"}), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := extractBinary(emptyTgz, "empty.tar.gz", &out); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("expected missing binary error, got %v", err)
	}

	if err := extractBinary(tgzPath, "box.rar", &out); err == nil || !strings.Contains(err.Error(), "unsupported") {
		t.Fatalf("expected unsupported archive error, got %v", err)
	}
}
