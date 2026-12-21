//go:build windows

package tools

import (
	"os/exec"
	"syscall"
)

const createNoWindow = 0x08000000

// HideWindow prevents Windows from flashing a console window when a GUI app
// spawns CLI child processes such as ffmpeg.exe or ffprobe.exe.
func HideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNoWindow,
	}
}

// HideConsole sets CREATE_NO_WINDOW without forcing SW_HIDE so GUI-hosted
// processes like mpv.exe --wid=<hwnd> can initialize their render window.
func HideConsole(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: createNoWindow,
	}
}
