package backoff

import (
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPolicy(t *testing.T) {
	t.Parallel()

	t.Run("caps exponential delays between doubling steps", func(t *testing.T) {
		t.Parallel()
		p := Default()
		p.MaxInterval = 3 * time.Second
		assert.Equal(t, time.Second, p.Delay(1))
		assert.Equal(t, 2*time.Second, p.Delay(2))
		assert.Equal(t, 3*time.Second, p.Delay(3))
		assert.Equal(t, 3*time.Second, p.Delay(1000))
	})

	t.Run("caps before duration overflow", func(t *testing.T) {
		t.Parallel()
		p := Default()
		p.MaxInterval = time.Duration(math.MaxInt64)
		assert.Equal(t, p.MaxInterval, p.Delay(1000))
	})

	t.Run("rejects a cap below the initial interval", func(t *testing.T) {
		t.Parallel()
		p := Default()
		p.Interval = 6 * time.Minute
		require.ErrorContains(t, p.Validate(), "retry-max-interval")
	})
}
