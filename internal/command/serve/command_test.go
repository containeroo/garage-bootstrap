package serve

import (
	"testing"

	"github.com/containeroo/tinyflags"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestListenAddress(t *testing.T) {
	t.Parallel()

	t.Run("defaults to loopback", func(t *testing.T) {
		t.Parallel()
		cmd := tinyflags.NewCommand("serve", tinyflags.ContinueOnError)
		address := registerListenAddress(cmd)
		require.NoError(t, cmd.Parse(nil))
		assert.Equal(t, "127.0.0.1:8080", (*address).String())
	})

	t.Run("uses the configured address", func(t *testing.T) {
		t.Parallel()
		cmd := tinyflags.NewCommand("serve", tinyflags.ContinueOnError)
		address := registerListenAddress(cmd)
		require.NoError(t, cmd.Parse([]string{"--listen-address", "127.0.0.1:9000"}))
		assert.Equal(t, "127.0.0.1:9000", (*address).String())
	})
}
