//go:build windows

package clash

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"

	"github.com/Microsoft/go-winio"
)

func dialIPC(ctx context.Context, target string) (net.Conn, error) {
	return winio.DialPipeContext(ctx, target)
}

func ipcSocketIdentity(kind, target string) string {
	return kind + ":" + strings.ToLower(strings.TrimSpace(target))
}

func vergeConfigDir() string {
	if appData := os.Getenv("APPDATA"); appData != "" {
		return filepath.Join(appData, "io.github.clash-verge-rev.clash-verge-rev")
	}
	if cfgDir, err := os.UserConfigDir(); err == nil && cfgDir != "" {
		return filepath.Join(cfgDir, "io.github.clash-verge-rev.clash-verge-rev")
	}
	return ""
}

func platformDefaultEndpoints(secret string) []Endpoint {
	return []Endpoint{
		{Kind: "pipe", Target: `\\.\pipe\verge-mihomo`, Secret: secret},
		{Kind: "http", Target: "http://127.0.0.1:9097", Secret: secret},
		{Kind: "http", Target: "http://127.0.0.1:9090", Secret: secret},
	}
}
