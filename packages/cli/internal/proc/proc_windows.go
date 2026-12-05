//go:build windows

package proc

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
)

var (
	bunOnce sync.Once
	bunPath string
)

// bunExe locates a real bun.exe. Spawning without a shell cannot run .cmd shims, and
// npm-global installs (e.g. under nvm4w) put only bun.cmd on PATH — the actual exe lives
// in the global node_modules next to the shim.
func bunExe() string {
	bunOnce.Do(func() {
		var candidates []string
		if v := os.Getenv("BUN_INSTALL"); v != "" {
			candidates = append(candidates, filepath.Join(v, "bin", "bun.exe"))
		}
		if v := os.Getenv("USERPROFILE"); v != "" {
			candidates = append(candidates, filepath.Join(v, ".bun", "bin", "bun.exe"))
		}
		for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
			if dir == "" {
				continue
			}
			candidates = append(candidates,
				filepath.Join(dir, "bun.exe"),
				filepath.Join(dir, "node_modules", "bun", "bin", "bun.exe"))
		}
		bunPath = "bun"
		for _, c := range candidates {
			if _, err := os.Stat(c); err == nil {
				bunPath = c
				return
			}
		}
	})
	return bunPath
}

func configureTree(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
}

// killTree uses taskkill /T: scaffolders spawn their own children, and Windows has no
// process groups to signal.
func killTree(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return nil
	}
	kill := exec.Command("taskkill", "/PID", strconv.Itoa(cmd.Process.Pid), "/T", "/F")
	kill.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return kill.Run()
}
