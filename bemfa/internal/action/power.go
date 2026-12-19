package action

import (
	"errors"
	"os/exec"
	"runtime"
)

type windowsPowerController struct{}

// NewWindowsPowerController returns a PowerController backed by Windows shutdown commands.
func NewWindowsPowerController() PowerController {
	return &windowsPowerController{}
}

func (w *windowsPowerController) Reboot() error {
	if runtime.GOOS != "windows" {
		return errors.New("WIN_REBOOT only supports windows platform")
	}
	return exec.Command("cmd", "/C", "shutdown", "/r", "/t", "0").Run()
}

func (w *windowsPowerController) Shutdown() error {
	if runtime.GOOS != "windows" {
		return errors.New("WIN_SHUTDOWN only supports windows platform")
	}
	return exec.Command("cmd", "/C", "shutdown", "/s", "/t", "0").Run()
}
