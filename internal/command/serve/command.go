// Package serve implements garage-bootstrap serve.
package serve

import (
	"context"
	"log/slog"
	"net"

	"github.com/containeroo/httpkit/grace"
	"github.com/containeroo/tinyflags"

	"github.com/gi8lino/garage-bootstrap/internal/app"
	"github.com/gi8lino/garage-bootstrap/internal/command/appflags"
	"github.com/gi8lino/garage-bootstrap/internal/reconcile"
	"github.com/gi8lino/garage-bootstrap/internal/server"
)

// Register adds the serve command to the CLI.
func Register(root *tinyflags.Command, path *string, logger *slog.Logger) {
	cmd := root.Command("serve", "Apply the configuration and serve health checks.")
	cmd.NoPositional()

	admin := appflags.RegisterAdmin(cmd)
	address := registerListenAddress(cmd)

	cmd.RunFunc(func(ctx context.Context) error {
		if err := app.Reconcile(ctx, *path, admin, logger.With("command", cmd.Name()), reconcile.Apply); err != nil {
			return err
		}

		return grace.Run(ctx, (*address).String(), server.ManagementHandler(), logger)
	})
}

// registerListenAddress binds the health server address for use after parsing.
func registerListenAddress(cmd *tinyflags.Command) **net.TCPAddr {
	localhost := net.IPv4(127, 0, 0, 1)
	return cmd.TCPAddr("listen-address", &net.TCPAddr{IP: localhost, Port: 8080}, "health server address").Value()
}
