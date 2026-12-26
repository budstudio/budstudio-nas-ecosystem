// Command nas-module serves one data module over a Unix socket.
//
// Usage: nas-module serve <network|storage|activity|files|transfers|integrations>
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/budstudio/nas-ecosystem/internal/events"
	"github.com/budstudio/nas-ecosystem/internal/modulekit"
	"github.com/budstudio/nas-ecosystem/internal/nasmods"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		slog.Error("nas-module failed", "err", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) < 2 || args[0] != "serve" {
		return fmt.Errorf("usage: nas-module serve <module-id>")
	}
	id := args[1]
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	etcDir := fs.String("etc-dir", env("NAS_ETC_DIR", "/etc/nas"), "config directory")
	stateDir := fs.String("state-dir", "", "state directory")
	runDir := fs.String("run-dir", env("NAS_RUN_DIR", "/run"), "runtime directory")
	socket := fs.String("socket", "", "Unix socket path")
	eventsSocket := fs.String("events-socket", env("NAS_EVENTS_SOCKET", "/run/nas-core/events.sock"), "core event socket")
	debug := fs.Bool("debug", false, "debug logging")
	if err := fs.Parse(args[2:]); err != nil {
		return err
	}

	level := slog.LevelInfo
	if *debug || env("NAS_LOG_LEVEL", "") == "debug" {
		level = slog.LevelDebug
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}))
	slog.SetDefault(log)

	if *stateDir == "" {
		*stateDir = filepath.Join("/var/lib", "nas-"+id)
	}
	if *socket == "" {
		*socket = filepath.Join(*runDir, "nas-"+id, "api.sock")
	}
	if err := os.MkdirAll(*stateDir, 0o750); err != nil {
		return err
	}

	mod, err := nasmods.New(id, nasmods.Options{
		ID:       id,
		EtcDir:   *etcDir,
		StateDir: *stateDir,
		RunDir:   *runDir,
		Logger:   log,
		Bus:      &events.Client{Socket: *eventsSocket, Module: id},
	})
	if err != nil {
		return err
	}
	defer func() { _ = mod.Close() }()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	mod.Start(ctx)

	log.Info("starting module", "id", id, "state", *stateDir)
	return modulekit.Serve(ctx, *socket, mod.Handler(), log)
}

func env(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return def
}
