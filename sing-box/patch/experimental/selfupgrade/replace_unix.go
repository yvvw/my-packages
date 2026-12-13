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
	// Linux / Unix daemon replacement handling:
	// A running process/daemon holds an active reference to the executable's inode.
	// 1. Direct write/truncate to targetPath fails with ETXTBSY ("text file busy").
	// 2. os.Rename(tmpPath, targetPath) does NOT open targetPath for writing;
	//    it atomically replaces the directory entry (dentry) directly in the VFS.
	//    The running daemon continues execution from its unlinked inode until restarted.
	if err := os.Rename(tmpPath, targetPath); err == nil {
		return nil
	}

	// If atomic rename fails (e.g. cross-filesystem boundary or specific overlayfs limitations):
	// Explicitly unlink targetPath first. On Linux, unlinking a running binary always succeeds.
	_ = os.Remove(targetPath)

	if err := os.Rename(tmpPath, targetPath); err == nil {
		return nil
	}

	// Fallback to copy into newly created inode (since old was unlinked, no ETXTBSY).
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
