package configgen

import (
	"errors"
	"os"
	"path/filepath"
)

func isRootedPath(name string) bool {
	return filepath.IsAbs(name) || (len(name) > 0 && os.IsPathSeparator(name[0]))
}

// readInput reads a template or subscription file.
// Rooted paths are read as-is without fallback. Relative paths are looked up
// in baseDir first, then in baseDir's immediate parent directory.
func readInput(baseDir, name string) ([]byte, error) {
	if isRootedPath(name) {
		return os.ReadFile(name)
	}

	absDir, err := filepath.Abs(baseDir)
	if err != nil {
		return nil, err
	}

	firstPath := filepath.Join(absDir, name)
	content, err := os.ReadFile(firstPath)
	if err == nil || !errors.Is(err, os.ErrNotExist) {
		return content, err
	}

	parentDir := filepath.Dir(absDir)
	if parentDir == absDir {
		return nil, err
	}

	parentPath := filepath.Join(parentDir, name)
	content, parentErr := os.ReadFile(parentPath)
	if parentErr != nil {
		if errors.Is(parentErr, os.ErrNotExist) {
			return nil, errors.Join(err, parentErr)
		}
		return nil, parentErr
	}
	return content, nil
}

// outputPath resolves name against baseDir unless name is rooted.
func outputPath(baseDir, name string) string {
	if isRootedPath(name) {
		return name
	}
	return filepath.Join(baseDir, name)
}
