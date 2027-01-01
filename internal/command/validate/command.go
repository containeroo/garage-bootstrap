// Package validate checks bootstrap configuration offline.
package validate

import (
	"context"
	"fmt"
	"io"

	"github.com/containeroo/tinyflags"

	"github.com/gi8lino/garage-bootstrap/internal/config"
)

// Register adds the offline validation command to the CLI.
func Register(root *tinyflags.Command, path *string, stdout io.Writer) {
	cmd := root.Command("validate", "Check the configuration without connecting to Garage.")
	cmd.NoPositional()

	cmd.RunFunc(func(context.Context) error {
		if _, err := config.Load(*path); err != nil {
			return err
		}
		_, err := fmt.Fprintln(stdout, "Configuration is valid.")
		return err
	})
}
