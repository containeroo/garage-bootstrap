// Package appflags binds flags shared by commands that contact Garage.
package appflags

import (
	"fmt"
	"net/url"
	"time"

	"github.com/containeroo/tinyflags"

	"github.com/gi8lino/garage-bootstrap/internal/app"
	"github.com/gi8lino/garage-bootstrap/internal/backoff"
)

// RegisterAdmin binds the connection settings to a single command.
func RegisterAdmin(cmd *tinyflags.Command) *app.Admin {
	flags := &app.Admin{}
	cmd.URLVar(&flags.AdminURL, "admin-url", &url.URL{}, "Garage Admin API base URL").
		Required().
		Validate(validAdminURL)
	cmd.SecretVar(&flags.AdminToken, "admin-token", tinyflags.Secret{}, "Garage Admin API bearer token")
	cmd.DurationVar(&flags.RequestTimeout, "request-timeout", 10*time.Second, "timeout for one Admin API request").
		Validate(tinyflags.Positive[time.Duration]())

	registerRetryFlags(cmd, &flags.Retry)
	return flags
}

// validAdminURL validates an Admin API endpoint.
func validAdminURL(value *url.URL) error {
	isHTTP := value.Scheme == "http" || value.Scheme == "https"
	if !isHTTP || value.Host == "" {
		return fmt.Errorf("must be an absolute HTTP(S) URL")
	}
	return nil
}

// registerRetryFlags binds the retry policy for commands that contact Garage.
func registerRetryFlags(cmd *tinyflags.Command, policy *backoff.Policy) {
	defaults := backoff.Default()
	tinyflags.EnumVar(
		cmd.FlagSet, &policy.Strategy, "retry-strategy", defaults.Strategy,
		"retry delay strategy", backoff.Exponential, backoff.Linear,
	)
	cmd.DurationVar(&policy.Interval, "retry-interval", defaults.Interval, "initial delay between attempts").
		Validate(tinyflags.Positive[time.Duration]())
	cmd.DurationVar(&policy.MaxInterval, "retry-max-interval", defaults.MaxInterval, "maximum delay between attempts").
		Validate(tinyflags.Positive[time.Duration]())
	cmd.IntVar(&policy.MaxAttempts, "retry-max-attempts", defaults.MaxAttempts, "maximum attempts including the first request").
		Validate(tinyflags.Positive[int]())
}
