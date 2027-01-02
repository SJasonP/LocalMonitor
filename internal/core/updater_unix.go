//go:build !windows

package core

import (
	"log"
	"os"
	"path/filepath"
	"syscall"
)

func platformExeExt() string { return "" }

func platformBuildArgs() []string { return nil }

func extraToolDirs() []string {
	candidates := []string{
		"/opt/homebrew/bin",
		"/usr/local/bin",
		"/usr/local/go/bin",
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		candidates = append(candidates,
			filepath.Join(home, "go", "bin"),
			filepath.Join(home, ".local", "share", "pnpm"),
			filepath.Join(home, "Library", "pnpm"),
			filepath.Join(home, ".volta", "bin"),
		)
	}
	var out []string
	for _, dir := range candidates {
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			out = append(out, dir)
		}
	}
	return out
}

func replaceBinary(tmpPath, targetPath string) error {
	if err := os.Chmod(tmpPath, 0o755); err != nil {
		return err
	}
	return os.Rename(tmpPath, targetPath)
}

func RestartAfterUpdate(exePath string, args []string) error {
	if os.Getenv("LOCALMONITOR_MANAGED_SERVICE") == "launchd" || os.Getppid() == 1 {
		log.Println("updater: exiting cleanly for service manager respawn")
		return nil
	}
	return syscall.Exec(exePath, args, os.Environ())
}
