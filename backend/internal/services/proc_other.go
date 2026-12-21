//go:build !linux

package services

import "os/exec"

func setParentDeath(cmd *exec.Cmd) {}
