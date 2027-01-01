// Package appflags binds flags shared by commands that contact Garage.
package appflags

import (
	"fmt"
	"net/url"
	"time"

	"github.com/containeroo/tinyflags"

	"github.com/gi8lino/garage-bootstrap/internal/app"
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
