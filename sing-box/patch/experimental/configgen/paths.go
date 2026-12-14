package configgen

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

func isRootedPath(name string) bool {
	return filepath.IsAbs(name) || (len(name) > 0 && os.IsPathSeparator(name[0]))
}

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

func outputPath(name string) (string, error) {
	if isRootedPath(name) {
		return name, nil
	}
	wd, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("resolve working directory: %w", err)
	}
	return filepath.Join(wd, name), nil
}
