package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/SJasonP/LocalMonitor/internal/core"
	"github.com/SJasonP/LocalMonitor/internal/modules/aiusage"
	"github.com/SJasonP/LocalMonitor/internal/modules/clash"
	"github.com/SJasonP/LocalMonitor/internal/modules/codex"
	"github.com/SJasonP/LocalMonitor/web"
)

func resolveProjectDir(flagDir string) string {
	if flagDir != "" {
		if abs, err := filepath.Abs(flagDir); err == nil {
			return abs
		}
		return flagDir
	}
	if wd, err := os.Getwd(); err == nil {
		if _, err := os.Stat(filepath.Join(wd, "config.default.json")); err == nil {
			return wd
		}
	}
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		parent := filepath.Dir(dir)
		if _, err := os.Stat(filepath.Join(parent, "config.default.json")); err == nil {
			return parent
		}
		return dir
	}
	return "."
}

func envTruthy(v string) bool {
	s := strings.ToLower(strings.TrimSpace(v))
	return s == "1" || s == "true" || s == "yes"
}

func main() {
	dirFlag := flag.String("dir", "", "project root directory (defaults to CWD or binary parent)")
	noUpdateFlag := flag.Bool("no-update", false, "disable automatic git source updates")
	flag.Parse()

	projectDir := resolveProjectDir(*dirFlag)
	cfgStore := core.NewConfigStore(projectDir)
	cfg := cfgStore.Load()

	dbPath := filepath.Join(projectDir, "data", "localmonitor.db")
	legacyDBPath := filepath.Join(projectDir, "data", "traffic.db")
	if migrated, err := core.MigrateLegacyDB(legacyDBPath, dbPath); err != nil {
		log.Fatalf("failed to migrate legacy sqlite db %s -> %s: %v", legacyDBPath, dbPath, err)
	} else if migrated {
		log.Printf("migrated legacy sqlite db %s -> %s", legacyDBPath, dbPath)
	}
	db, err := core.OpenDB(dbPath)
	if err != nil {
		log.Fatalf("failed to open sqlite db %s: %v", dbPath, err)
	}

	registry := core.NewRegistry()
	clashMod, err := clash.NewModule(db, cfgStore)
	if err != nil {
		log.Fatalf("failed to init clash module: %v", err)
	}
	registry.Register(clashMod)

	codexMod, err := codex.NewModule(db)
	if err != nil {
		log.Fatalf("failed to init codex module: %v", err)
	}
	registry.Register(codexMod)

	aiMod, err := aiusage.NewModule(db)
	if err != nil {
		log.Fatalf("failed to init aiusage module: %v", err)
	}
	registry.Register(aiMod)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if err := registry.StartAll(ctx); err != nil {
		_ = db.Close()
		log.Fatalf("failed to start modules: %v", err)
	}

	disabledByFlag := *noUpdateFlag || envTruthy(os.Getenv("LOCALMONITOR_NO_AUTO_UPDATE"))
	restartCh := make(chan string, 1)
	updater := core.NewUpdater(projectDir, cfgStore, disabledByFlag, func(exe string) {
		select {
		case restartCh <- exe:
		default:
		}
	})
	updater.Start(ctx)

	webFS, err := web.DistFS()
	if err != nil {
		log.Printf("warning: embedded web dist unavailable: %v", err)
	}

	addr := fmt.Sprintf("%s:%d", cfg.Host, cfg.Port)
	srv := core.NewHTTPServer(addr, registry, webFS, updater)

	errCh := make(chan error, 1)
	go func() {
		log.Printf("LocalMonitor listening on http://%s (dir=%s)", addr, projectDir)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	var restartExe string
	select {
	case <-ctx.Done():
		log.Println("Shutting down LocalMonitor...")
	case restartExe = <-restartCh:
		log.Printf("Applying update restart via %s...", restartExe)
	case err := <-errCh:
		log.Printf("HTTP server error: %v", err)
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
	registry.StopAll(shutdownCtx)
	_ = db.Close()

	if restartExe != "" {
		if err := core.RestartAfterUpdate(restartExe, os.Args); err != nil {
			log.Printf("updater: restart failed: %v", err)
		}
	}
	log.Println("LocalMonitor exited cleanly")
}
