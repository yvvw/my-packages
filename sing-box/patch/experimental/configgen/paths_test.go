package configgen

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func TestReadInput_AbsoluteExists(t *testing.T) {
	root := t.TempDir()
	baseDir := filepath.Join(root, "sub")
	absFile := filepath.Join(root, "abs-sub.txt")
	writeTestFile(t, absFile, "abs-content")

	got, err := readInput(baseDir, absFile)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if string(got) != "abs-content" {
		t.Fatalf("got %q, want %q", string(got), "abs-content")
	}
}

func TestReadInput_AbsoluteMissingNoFallback(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "sub.txt"), "parent-content")
	missingAbs := filepath.Join(root, "child", "sub.txt")
	baseDir := filepath.Join(root, "child")

	_, err := readInput(baseDir, missingAbs)
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected os.ErrNotExist, got %v", err)
	}
}

func TestReadInput_RootPrefixedMissingNoFallback(t *testing.T) {
	root := t.TempDir()
	childDir := filepath.Join(root, "child")
	writeTestFile(t, filepath.Join(root, "definitely-not-existing-sub-file"), "parent-content")
	writeTestFile(t, filepath.Join(childDir, "definitely-not-existing-sub-file"), "child-content")

	rootPrefixed := string(os.PathSeparator) + "definitely-not-existing-sub-file"
	_, err := readInput(childDir, rootPrefixed)
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected os.ErrNotExist, got %v", err)
	}
}

func TestReadInput_RelativeInBaseDirPreferred(t *testing.T) {
	root := t.TempDir()
	childDir := filepath.Join(root, "child")
	writeTestFile(t, filepath.Join(root, "sub.txt"), "parent-content")
	writeTestFile(t, filepath.Join(childDir, "sub.txt"), "child-content")

	got, err := readInput(childDir, "sub.txt")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if string(got) != "child-content" {
		t.Fatalf("got %q, want %q", string(got), "child-content")
	}
}

func TestReadInput_RelativeFallsBackToParent(t *testing.T) {
	root := t.TempDir()
	childDir := filepath.Join(root, "child")
	if err := os.MkdirAll(childDir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", childDir, err)
	}
	writeTestFile(t, filepath.Join(root, "sub.txt"), "parent-content")

	got, err := readInput(childDir, "sub.txt")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if string(got) != "parent-content" {
		t.Fatalf("got %q, want %q", string(got), "parent-content")
	}
}

func TestReadInput_NestedRelativeFallsBackToParent(t *testing.T) {
	root := t.TempDir()
	childDir := filepath.Join(root, "child")
	if err := os.MkdirAll(childDir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", childDir, err)
	}
	writeTestFile(t, filepath.Join(root, "subs", "nodes.txt"), "nested-parent-content")

	got, err := readInput(childDir, filepath.Join("subs", "nodes.txt"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if string(got) != "nested-parent-content" {
		t.Fatalf("got %q, want %q", string(got), "nested-parent-content")
	}
}

func TestReadInput_RelativeGrandparentNotSearched(t *testing.T) {
	root := t.TempDir()
	grandchildDir := filepath.Join(root, "parent", "child")
	if err := os.MkdirAll(grandchildDir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", grandchildDir, err)
	}
	writeTestFile(t, filepath.Join(root, "sub.txt"), "grandparent-content")

	_, err := readInput(grandchildDir, "sub.txt")
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected os.ErrNotExist, got %v", err)
	}
}

func TestReadInput_RelativeBaseDirViaChdir(t *testing.T) {
	root := t.TempDir()
	childDir := filepath.Join(root, "child")
	if err := os.MkdirAll(childDir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", childDir, err)
	}
	writeTestFile(t, filepath.Join(root, "sub.txt"), "parent-via-cwd")

	t.Chdir(childDir)
	got, err := readInput(".", "sub.txt")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if string(got) != "parent-via-cwd" {
		t.Fatalf("got %q, want %q", string(got), "parent-via-cwd")
	}
}

func TestOutputPath(t *testing.T) {
	workDir := t.TempDir()
	t.Chdir(workDir)
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}

	got, err := outputPath("out.json")
	if err != nil {
		t.Fatalf("outputPath(out.json) error: %v", err)
	}
	if want := filepath.Join(wd, "out.json"); got != want {
		t.Fatalf("relative outputPath = %q, want %q", got, want)
	}

	nested := filepath.Join("dist", "out.json")
	got, err = outputPath(nested)
	if err != nil {
		t.Fatalf("outputPath(%q) error: %v", nested, err)
	}
	if want := filepath.Join(wd, nested); got != want {
		t.Fatalf("nested relative outputPath = %q, want %q", got, want)
	}

	abs := filepath.Join(t.TempDir(), "abs.json")
	got, err = outputPath(abs)
	if err != nil {
		t.Fatalf("outputPath(%q) error: %v", abs, err)
	}
	if got != abs {
		t.Fatalf("absolute outputPath = %q, want %q", got, abs)
	}

	rootPrefixed := string(os.PathSeparator) + "out.json"
	got, err = outputPath(rootPrefixed)
	if err != nil {
		t.Fatalf("outputPath(%q) error: %v", rootPrefixed, err)
	}
	if got != rootPrefixed {
		t.Fatalf("root-prefixed outputPath = %q, want %q", got, rootPrefixed)
	}
}
