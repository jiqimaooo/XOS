//go:build !linux

package sandbox

import "os/exec"

func configureSandboxProcess(cmd *exec.Cmd) {}
