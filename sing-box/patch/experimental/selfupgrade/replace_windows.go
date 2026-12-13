//go:build windows

package selfupgrade

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

func defaultBinaryPath() (string, error) {
	return filepath.Abs("sing-box.exe")
}

func printRestartHint(io.Writer) {}

func replaceBinary(tmpPath, targetPath string) error {
	oldPath := targetPath + ".old"
	_ = os.Remove(oldPath)
	if err := os.Rename(targetPath, oldPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("rename existing binary failed: %w", err)
	}
	if err := os.Rename(tmpPath, targetPath); err != nil {
		_ = os.Rename(oldPath, targetPath)
		return fmt.Errorf("replace binary failed: %w", err)
	}
	_ = os.Remove(oldPath)
	return nil
}
