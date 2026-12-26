//go:build linux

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
			return fmt.Sprintf("%s:%d:%d:%d", kind, st.Dev, st.Ino, st.Ctim.Nano())
		}
	}
	return kind + ":" + target
}

func vergeConfigDir() string {
	if cfgDir, err := os.UserConfigDir(); err == nil && cfgDir != "" {
		return filepath.Join(cfgDir, "io.github.clash-verge-rev.clash-verge-rev")
	}
	return ""
}

func platformDefaultEndpoints(secret string) []Endpoint {
	uid := os.Getuid()
	return []Endpoint{
		{Kind: "unix", Target: fmt.Sprintf("/var/run/clash-verge-service/users/%d/verge-mihomo.sock", uid), Secret: secret},
		{Kind: "unix", Target: "/tmp/verge/verge-mihomo.sock", Secret: secret},
	}
}
