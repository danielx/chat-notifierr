// Command chat-notifierr sends Google Chat notifications for incoming
// Sonarr and Radarr webhooks.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/danielx/chat-notifierr/internal/gchat"
	"github.com/danielx/chat-notifierr/internal/server"
)

const version = "0.3.0"

type config struct {
	port               string
	chatWebhookURL     string
	basicAuthUsername  string
	basicAuthPassword  string
	googleCloudProject string
}

func loadConfig() (config, error) {
	cfg := config{
		port:               os.Getenv("PORT"),
		chatWebhookURL:     os.Getenv("CHAT_WEBHOOK_URL"),
		basicAuthUsername:  os.Getenv("BASIC_AUTH_USERNAME"),
		basicAuthPassword:  os.Getenv("BASIC_AUTH_PASSWORD"),
		googleCloudProject: os.Getenv("GOOGLE_CLOUD_PROJECT"),
	}
	if cfg.port == "" {
		cfg.port = "8080"
	}

	var missing []string
	for _, v := range []struct{ name, value string }{
		{"CHAT_WEBHOOK_URL", cfg.chatWebhookURL},
		{"BASIC_AUTH_USERNAME", cfg.basicAuthUsername},
		{"BASIC_AUTH_PASSWORD", cfg.basicAuthPassword},
	} {
		if v.value == "" {
			missing = append(missing, v.name)
		}
	}
	if len(missing) > 0 {
		return cfg, fmt.Errorf("missing required environment variables: %v", missing)
	}
	return cfg, nil
}

func main() {
	if err := run(); err != nil {
		slog.Error(err.Error())
		os.Exit(1)
	}
}

func run() error {
	cfg, err := loadConfig()
	if err != nil {
		return err
	}

	logger := server.NewLogger(os.Stdout, cfg.googleCloudProject)
	slog.SetDefault(logger)

	handler := server.New(server.Options{
		Username:           cfg.basicAuthUsername,
		Password:           cfg.basicAuthPassword,
		Notifier:           gchat.New(cfg.chatWebhookURL, &http.Client{Timeout: 15 * time.Second}),
		GoogleCloudProject: cfg.googleCloudProject,
	})

	srv := &http.Server{
		Addr:              net.JoinHostPort("", cfg.port),
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 1)
	go func() {
		slog.Info("starting chat-notifierr", "version", version, "addr", srv.Addr)
		errCh <- srv.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	case <-ctx.Done():
	}

	slog.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}
