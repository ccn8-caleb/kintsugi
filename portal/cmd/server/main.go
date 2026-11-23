// Command server runs the Kintsugi portal: the embedded UI plus its JSON API.
package main

import (
	"context"
	"io/fs"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/ccn8-caleb/kintsugi/portal"
	"github.com/ccn8-caleb/kintsugi/portal/internal/config"
	"github.com/ccn8-caleb/kintsugi/portal/internal/db"
	"github.com/ccn8-caleb/kintsugi/portal/internal/server"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(logger); err != nil {
		logger.Error("server stopped", "error", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	// Cancelled on Ctrl-C / SIGTERM so the server can shut down gracefully.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg, err := config.Load(logger)
	if err != nil {
		return err
	}

	store, err := db.NewStore(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer store.Close()

	if err := store.EnsureBootstrapAdmin(ctx, cfg.AdminEmail, cfg.AdminPassword, cfg.AdminTOTPSecret); err != nil {
		return err
	}

	if err := server.SeedStarterBlocks(ctx, store, logger); err != nil {
		return err
	}

	ui, err := fs.Sub(portal.EmbeddedUI, "ui/dist")
	if err != nil {
		return err
	}

	srv, err := server.New(ctx, cfg, store, logger, ui)
	if err != nil {
		return err
	}
	return srv.ListenAndServe(ctx)
}
