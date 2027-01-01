// Package plan implements garage-bootstrap plan.
package plan

import (
	"context"
	"log/slog"

	"github.com/containeroo/tinyflags"

	"github.com/gi8lino/garage-bootstrap/internal/app"
	"github.com/gi8lino/garage-bootstrap/internal/command/appflags"
	"github.com/gi8lino/garage-bootstrap/internal/reconcile"
)

// Register adds the plan command to the CLI.
func Register(root *tinyflags.Command, path *string, logger *slog.Logger) {
	cmd := root.Command("plan", "Preview changes without writing to Garage.")
	cmd.NoPositional()

	admin := appflags.RegisterAdmin(cmd)

	cmd.RunFunc(func(ctx context.Context) error {
		return app.Reconcile(ctx, *path, admin, logger.With("command", cmd.Name()), reconcile.Plan)
	})
}
