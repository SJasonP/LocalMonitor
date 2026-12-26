//go:build darwin

package clash

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"syscall"
)

func dialIPC(ctx context.Context, target string) (net.Conn, error) {
	if _, err := os.Stat(target); err != nil {
		return nil, fmt.Errorf("Unix socket 不存在: %s", target)
	}
	var d net.Dialer
	return d.DialContext(ctx, "unix", target)
}

func ipcSocketIdentity(kind, target string) string {
	info, err := os.Stat(target)
	if err == nil {
		if st, ok := info.Sys().(*syscall.Stat_t); ok {
			return fmt.Sprintf("%s:%d:%d:%d", kind, st.Dev, st.Ino, st.Ctimespec.Nano())
		}
	}
	return kind + ":" + target
}

func vergeConfigDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, "Library", "Application Support", "io.github.clash-verge-rev.clash-verge-rev")
}

func platformDefaultEndpoints(secret string) []Endpoint {
	uid := os.Getuid()
	return []Endpoint{
		{Kind: "unix", Target: fmt.Sprintf("/var/run/clash-verge-service/users/%d/verge-mihomo.sock", uid), Secret: secret},
		{Kind: "unix", Target: "/tmp/verge/verge-mihomo.sock", Secret: secret},
	}
}
