// Package cli registers and dispatches garage-bootstrap commands.
package cli

import (
	"context"
	"fmt"
	"io"

	appkitlogging "github.com/containeroo/appkit/logging"
	"github.com/containeroo/httpkit/grace"
	"github.com/containeroo/tinyflags"

	"github.com/gi8lino/garage-bootstrap/internal/command/apply"
	"github.com/gi8lino/garage-bootstrap/internal/command/plan"
	"github.com/gi8lino/garage-bootstrap/internal/command/serve"
	"github.com/gi8lino/garage-bootstrap/internal/command/validate"
)

// Run parses the command line and runs the selected command.
func Run(ctx context.Context, version string, args []string, stdout, stderr io.Writer) error {
	root := tinyflags.NewCommand("garage-bootstrap", tinyflags.ContinueOnError).RequireCommand()
	root.EnvPrefix("GARAGE_BOOTSTRAP_")
	root.Description("Configure Garage access keys, buckets, and permissions from YAML.")
	root.Version(version)

	path := root.Globals().String("config", "", "path to YAML bootstrap configuration").
		Required().
		Value()

	logger := appkitlogging.Setup(appkitlogging.LogFormatJSON, false, stderr).
		With("version", version)

	serve.Register(root, path, logger)
	apply.Register(root, path, logger)
	plan.Register(root, path, logger)
	validate.Register(root, path, stdout)

	runner, err := root.ParseRunner(args)
	if err != nil {
		switch {
		case tinyflags.IsHelpRequested(err), tinyflags.IsVersionRequested(err):
			_, writeErr := fmt.Fprint(stdout, err)
			return writeErr
		case tinyflags.IsCommandRequired(err):
			_, _ = fmt.Fprint(stderr, root.HelpText())
		default:
			_, _ = fmt.Fprintln(stderr, err)
		}
		return err
	}

	ctx, stop := grace.SignalContext(ctx)
	defer stop()

	if err := runner.Run(ctx); err != nil {
		logger.Error("command failed", "command", root.SelectedCommand().Name(), "error", err)
		return err
	}

	return nil
}
