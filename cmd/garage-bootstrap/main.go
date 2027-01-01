// garage-bootstrap reconciles Garage administrative resources declared in YAML.
package main

import (
	"context"
	"os"

	"github.com/gi8lino/garage-bootstrap/internal/cli"
)

var (
	// Version is the release tag supplied at build time.
	Version string = "dev"
	// Commit identifies the source revision used for the build.
	Commit string = "none"
)

// main exits with a nonzero status when bootstrap fails.
func main() {
	if err := cli.Run(
		context.Background(),
		Version,
		os.Args[1:],
		os.Stdout,
		os.Stderr,
	); err != nil {
		os.Exit(1)
	}
}
