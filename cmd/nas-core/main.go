// Command nas-core is the single network-facing service of the NAS stack.
package main

import (
	"context"
	"flag"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/budstudio/nas-ecosystem/internal/authhelper"
	"github.com/budstudio/nas-ecosystem/internal/core"
)

func main() {
	if err := run(); err != nil {
		slog.Error("nas-core failed", "err", err)
		os.Exit(1)
	}
}

func run() error {
	listen := flag.String("listen", env("NAS_LISTEN", "127.0.0.1:9100"), "TCP listen address")
	webDir := flag.String("web-dir", env("NAS_WEB_DIR", "/usr/lib/nas/web"), "built SPA directory")
	dev := flag.Bool("dev", env("NAS_AUTH_MODE", "helper") == "dev", "development authenticator")
	flag.Parse()

	level := slog.LevelInfo
	switch strings.ToLower(env("NAS_LOG_LEVEL", "info")) {
	case "debug":
		level = slog.LevelDebug
	case "warn":
		level = slog.LevelWarn
	case "error":
		level = slog.LevelError
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}))
	slog.SetDefault(log)

	ttl := 24 * time.Hour
	if raw := env("NAS_SESSION_TTL", ""); raw != "" {
		parsed, err := time.ParseDuration(raw)
		if err != nil || parsed <= 0 {
			log.Error("invalid NAS_SESSION_TTL, using 24h", "value", raw)
		} else {
			ttl = parsed
		}
	}

	cfg := core.Config{
		Listen:       *listen,
		WebDir:       *webDir,
		EtcDir:       env("NAS_ETC_DIR", "/etc/nas"),
		StateDir:     env("NAS_STATE_DIR", "/var/lib/nas-core"),
		RunDir:       env("NAS_RUN_DIR", "/run/nas-core"),
		HelperSocket: env("NAS_AUTH_SOCKET", "/run/nas-auth/auth.sock"),
		SecureCookie: env("NAS_SECURE_COOKIE", "auto"),
		SessionTTL:   ttl,
		TrustedProxy: envBool("NAS_TRUSTED_PROXY", false),
		DevMode:      *dev,
	}
	if raw := env("NAS_LOGIN_ATTEMPTS", ""); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			cfg.LoginAttempts = n
		}
	}

	if *dev {
		devAuth := authhelper.NewDev(env("NAS_DEV_USERS", ""))
		if len(devAuth.Users) == 0 {
			log.Warn("dev auth enabled without NAS_DEV_USERS: all logins will fail")
		}
		log.Warn("DEVELOPMENT AUTHENTICATION ENABLED - never use in production")
		cfg.Auth = devAuth
		cfg.DevGroups = devAuth.Groups
	} else {
		cfg.Auth = authhelper.NewHelper(cfg.HelperSocket)
	}

	srv, err := core.New(cfg, log)
	if err != nil {
		return err
	}
	defer func() { _ = srv.Close() }()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	return srv.Run(ctx)
}

func env(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return def
}

func envBool(key string, def bool) bool {
	v, ok := os.LookupEnv(key)
	if !ok || v == "" {
		return def
	}
	return v == "1" || strings.EqualFold(v, "true") || strings.EqualFold(v, "yes")
}
