package appflags

import (
	"testing"

	"github.com/containeroo/tinyflags"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAdminTokenEnvironment(t *testing.T) {
	t.Setenv("GARAGE_BOOTSTRAP__ADMIN_TOKEN", "private-token")
	root := tinyflags.NewCommand("garage-bootstrap", tinyflags.ContinueOnError)
	root.EnvPrefix("GARAGE_BOOTSTRAP_")
	flags := RegisterAdmin(root.Command("apply", ""))
	require.NoError(t, root.Parse([]string{"apply", "--admin-url", "https://garage.example"}))
	assert.Equal(t, "https://garage.example", flags.AdminURL.String())
	assert.Equal(t, "private-token", flags.AdminToken.Reveal())
	assert.Equal(t, "[REDACTED]", flags.AdminToken.String())
}
