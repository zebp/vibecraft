package main

import (
	"flag"
	"log/slog"
	"os"
	"strings"

	"zebp.dev/vibecraft/pkg/server"
)

func parseLevel(s string) slog.Level {
	switch strings.ToLower(s) {
	case "debug":
		return slog.LevelDebug
	case "info":
		return slog.LevelInfo
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

func main() {
	var cfg server.Config

	flag.StringVar(&cfg.ListenAddr, "listen-addr", ":25565", "TCP listen address")
	flag.StringVar(&cfg.WorldDir, "world-dir", "./world", "World storage root")
	flag.StringVar(&cfg.LogLevel, "log-level", "info", "Logging verbosity")
	flag.DurationVar(&cfg.FlushInterval, "flush-interval", 60000000000, "Dirty chunk flush interval")
	flag.Parse()

	level := parseLevel(cfg.LogLevel)
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{
		Level: level,
	})))

	slog.Info("starting server", "log_level", cfg.LogLevel, "parsed_level", level)

	srv, err := server.New(cfg)
	if err != nil {
		slog.Error("failed to create server", "error", err)
		os.Exit(1)
	}
	if err := srv.Start(); err != nil {
		slog.Error("server failed", "error", err)
		os.Exit(1)
	}
}
