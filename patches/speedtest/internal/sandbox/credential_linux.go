//go:build linux

package sandbox

import (
	"os"
	"os/exec"
	"syscall"
)

// configureSandboxProcess 在 Linux/XOS 路由上以 nobody:nogroup (UID=65534, GID=65534) 启动沙箱进程，
// 精准命中 fw4 中 OpenClash 放行规则 (meta skgid 65534 return) 彻底防套娃，并绑定 Pdeathsig 防止孤儿进程。
func configureSandboxProcess(cmd *exec.Cmd) {
	attr := &syscall.SysProcAttr{
		Pdeathsig: syscall.SIGKILL,
	}
	if os.Geteuid() == 0 {
		attr.Credential = &syscall.Credential{
			Uid: 65534,
			Gid: 65534,
		}
	}
	cmd.SysProcAttr = attr
}
