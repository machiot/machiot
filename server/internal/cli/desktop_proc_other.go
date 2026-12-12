//go:build !windows

package cli

import (
	"os"
	"os/exec"
	"syscall"
)

func detach(c *exec.Cmd) { c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }

func killTree(p *os.Process) { _ = p.Kill() }
