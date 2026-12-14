//go:build !windows

package selfupgrade

import (
	"fmt"
	"io"
	"os"
	"os/exec"
)

func defaultBinaryPath() (string, error) {
	return "/usr/bin/sing-box", nil
}

func printRestartHint(out io.Writer) {
	if _, err := os.Stat("/etc/init.d/sing-box"); err == nil {
		fmt.Fprintln(out, "Note: If sing-box is running as a daemon, run '/etc/init.d/sing-box restart' to apply changes.")
	} else if _, err := exec.LookPath("systemctl"); err == nil {
		fmt.Fprintln(out, "Note: If sing-box is running as a daemon, run 'systemctl restart sing-box' to apply changes.")
	}
}

func replaceBinary(tmpPath, targetPath string) error {
	// Atomic rename avoids ETXTBSY on a running binary; if it fails (e.g. cross-fs
	// or overlayfs), unlink first so the fallback writes to a new inode.
	if err := os.Rename(tmpPath, targetPath); err == nil {
		return nil
	}

	_ = os.Remove(targetPath)

	if err := os.Rename(tmpPath, targetPath); err == nil {
		return nil
	}

	return copyFile(tmpPath, targetPath, 0o755)
}

func copyFile(src, dst string, perm os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	defer out.Close()

	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return out.Sync()
}
