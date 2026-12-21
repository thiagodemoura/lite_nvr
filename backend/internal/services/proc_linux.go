//go:build linux

package services

import (
	"os/exec"
	"syscall"
)

// If LiteNVR dies suddenly, the kernel sends SIGINT to FFmpeg,
// which closes the MP4 and exits (no orphan processes recording on their own).
func setParentDeath(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGINT}
}
