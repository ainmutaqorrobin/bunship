//go:build !windows

package proc

import (
	"os/exec"
	"syscall"
)

func bunExe() string { return "bun" }

// configureTree puts the child in its own process group, so the group can be signalled
// as a whole: `bun x` runs the scaffolder under a node grandchild that a plain kill of
// the direct child would orphan.
func configureTree(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func killTree(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return nil
	}
	return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
}
