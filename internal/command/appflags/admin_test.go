package appflags

import (
	"testing"
	"time"

	"github.com/gi8lino/garage-bootstrap/internal/backoff"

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

func TestRetryFlags(t *testing.T) {
	t.Parallel()

	t.Run("uses shared defaults", func(t *testing.T) {
		t.Parallel()
		cmd := tinyflags.NewCommand("serve", tinyflags.ContinueOnError)
		flags := RegisterAdmin(cmd)
		require.NoError(t, cmd.Parse([]string{"--admin-url", "https://garage.example"}))
		assert.Equal(t, backoff.Default(), flags.Retry)
	})

	t.Run("binds custom settings", func(t *testing.T) {
		t.Parallel()
		cmd := tinyflags.NewCommand("plan", tinyflags.ContinueOnError)
		flags := RegisterAdmin(cmd)
		require.NoError(t, cmd.Parse([]string{
			"--admin-url", "https://garage.example",
			"--retry-strategy", "linear",
			"--retry-interval", "10s",
			"--retry-max-interval", "30s",
			"--retry-max-attempts", "4",
		}))
		assert.Equal(t, backoff.Policy{Strategy: backoff.Linear, Interval: 10 * time.Second, MaxInterval: 30 * time.Second, MaxAttempts: 4}, flags.Retry)
	})

	t.Run("rejects unknown strategies", func(t *testing.T) {
		t.Parallel()
		cmd := tinyflags.NewCommand("apply", tinyflags.ContinueOnError)
		RegisterAdmin(cmd)
		require.Error(t, cmd.Parse([]string{"--admin-url", "https://garage.example", "--retry-strategy", "unknown"}))
	})
}
