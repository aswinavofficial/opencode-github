package main

import (
	"fmt"
	"log/slog"
	"net/http"
	"os"

	"github.com/aswinavofficial/opencode-github/internal/config"
	githubapp "github.com/aswinavofficial/opencode-github/internal/github"
	"github.com/aswinavofficial/opencode-github/internal/opencode"
)

func main() {
	// Structured logging (JSON in production, text locally).
	logLevel := slog.LevelInfo
	if os.Getenv("DEBUG") == "true" {
		logLevel = slog.LevelDebug
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: logLevel})))

	cfg, err := config.Load()
	if err != nil {
		slog.Error("loading configuration", "error", err)
		os.Exit(1)
	}

	appTransport, err := githubapp.NewAppTransport(cfg.AppID, cfg.PrivateKey)
	if err != nil {
		slog.Error("creating GitHub App transport", "error", err)
		os.Exit(1)
	}

	runner := opencode.NewRunner(opencode.Config{
		Provider:    opencode.Provider(cfg.Provider),
		Model:       cfg.Model,
		APIKey:      cfg.APIKey,
		OpenCodeBin: cfg.OpenCodeBin,
	})

	webhookHandler := githubapp.NewHandler([]byte(cfg.WebhookSecret), appTransport, runner)

	mux := http.NewServeMux()
	mux.Handle("/webhook", webhookHandler)
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintln(w, `{"status":"ok"}`)
	})

	addr := ":" + cfg.Port
	slog.Info("starting opencode-github server", "addr", addr)
	if err := http.ListenAndServe(addr, mux); err != nil {
		slog.Error("server error", "error", err)
		os.Exit(1)
	}
}
