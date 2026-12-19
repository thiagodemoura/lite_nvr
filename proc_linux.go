//go:build linux

package main

import (
	"os/exec"
	"syscall"
)

// Se o LiteNVR morrer de repente, o kernel manda SIGINT ao FFmpeg,
// que fecha o MP4 e sai (sem processos órfãos gravando sozinhos).
func setParentDeath(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGINT}
}
