//go:build windows

package core

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

func platformExeExt() string { return ".exe" }

func platformBuildArgs() []string { return []string{"-ldflags", "-H=windowsgui"} }

func extraToolDirs() []string {
	var candidates []string
	if localAppData := os.Getenv("LOCALAPPDATA"); localAppData != "" {
		candidates = append(candidates, filepath.Join(localAppData, "pnpm"))
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		candidates = append(candidates, filepath.Join(home, "go", "bin"))
	}
	candidates = append(candidates,
		`C:\Program Files\Go\bin`,
		`C:\Program Files\nodejs`,
		`C:\Program Files\Git\cmd`,
	)
	var out []string
	for _, dir := range candidates {
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			out = append(out, dir)
		}
	}
	return out
}

func replaceBinary(tmpPath, targetPath string) error {
	oldPath := targetPath + ".old"
	_ = os.Remove(oldPath)

	hadOld := false
	if _, err := os.Stat(targetPath); err == nil {
		if err := os.Rename(targetPath, oldPath); err != nil {
			return err
		}
		hadOld = true
	}
	if err := os.Rename(tmpPath, targetPath); err != nil {
		if hadOld {
			_ = os.Rename(oldPath, targetPath)
		}
		return err
	}
	return nil
}

func RestartAfterUpdate(exePath string, args []string) error {
	var childArgs []string
	if len(args) > 1 {
		childArgs = args[1:]
	}
	cmd := exec.Command(exePath, childArgs...)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: 0x00000200 | 0x00000008, // CREATE_NEW_PROCESS_GROUP | DETACHED_PROCESS
	}
	return cmd.Start()
}
