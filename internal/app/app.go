// Package app runs the reconciliation shared by serve, apply, and plan.
package app

import (
	"context"
	"log/slog"
	"net/url"
	"time"

	"github.com/containeroo/tinyflags"

	"github.com/gi8lino/garage-bootstrap/internal/backoff"
	"github.com/gi8lino/garage-bootstrap/internal/config"
	"github.com/gi8lino/garage-bootstrap/internal/garage"
	"github.com/gi8lino/garage-bootstrap/internal/reconcile"
)

// Admin holds the connection settings for the Garage Admin API.
type Admin struct {
	// AdminURL points to the Admin API.
	AdminURL *url.URL
	// AdminToken authenticates requests.
	AdminToken tinyflags.Secret
	// RequestTimeout bounds each HTTP request.
	RequestTimeout time.Duration
	// Retry limits transient failures for each API operation.
	Retry backoff.Policy
}

// Reconcile loads the configuration and applies or previews the requested changes.
func Reconcile(ctx context.Context, path string, flags *Admin, logger *slog.Logger, mode reconcile.Mode) error {
	setupLogger := logger.With("component", "setup")
	setupLogger.Info("starting garage bootstrap", "config", path)

	cfg, err := config.Load(path)
	if err != nil {
		return err
	}
	setupLogger.Info(
		"configuration loaded",
		"users", len(cfg.Users),
		"policies", len(cfg.Policies),
		"buckets", len(cfg.Buckets()),
	)

	client := garage.NewClient(flags.AdminURL, flags.AdminToken, flags.RequestTimeout)

	setupLogger.Info("starting reconciliation",
		"admin_scheme", flags.AdminURL.Scheme,
		"admin_host", flags.AdminURL.Host,
	)

	reconciler := reconcile.Reconciler{
		API:    client,
		Config: cfg,
		Logger: logger,
		Mode:   mode,
		Retry:  flags.Retry,
	}

	if err := reconciler.Run(ctx); err != nil {
		return err
	}

	logger.Info("reconciliation complete")

	return nil
}
