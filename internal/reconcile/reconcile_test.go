package reconcile

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"testing"
	"testing/synctest"
	"time"

	"github.com/gi8lino/garage-bootstrap/internal/backoff"
	"github.com/gi8lino/garage-bootstrap/internal/config"
	"github.com/gi8lino/garage-bootstrap/internal/garage"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type permissionKey struct {
	bucketID string
	keyID    string
}

type fakeAPI struct {
	keys        map[string]*garage.Key
	buckets     map[string]*garage.Bucket
	permissions map[permissionKey]garage.Permissions
	created     int
	imported    int
	updated     int
	calls       int
}

func newFakeAPI() *fakeAPI {
	return &fakeAPI{
		keys:        make(map[string]*garage.Key),
		buckets:     make(map[string]*garage.Bucket),
		permissions: make(map[permissionKey]garage.Permissions),
	}
}

func newReconciler(api *fakeAPI, cfg config.Config) Reconciler {
	return Reconciler{
		Retry:  backoff.Default(),
		Mode:   Apply,
		API:    api,
		Config: cfg,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
}

func (f *fakeAPI) GetKey(_ context.Context, id string) (*garage.Key, error) {
	f.calls++
	return f.keys[id], nil
}

func (f *fakeAPI) ListKeys(context.Context) ([]garage.Key, error) {
	f.calls++

	keys := make([]garage.Key, 0, len(f.keys))
	for _, key := range f.keys {
		keys = append(keys, *key)
	}

	return keys, nil
}

func (f *fakeAPI) ImportKey(_ context.Context, id, secret, name string) (*garage.Key, error) {
	f.calls++
	if secret == "" {
		return nil, fmt.Errorf("secret is required")
	}

	f.imported++
	key := &garage.Key{
		AccessKeyID: id,
		Name:        name,
	}
	f.keys[id] = key

	return key, nil
}

func (f *fakeAPI) CreateKey(_ context.Context, name string) (*garage.Key, error) {
	f.calls++
	f.created++

	id := "generated-" + name
	key := &garage.Key{
		AccessKeyID: id,
		Name:        name,
	}
	f.keys[id] = key

	return key, nil
}

func (f *fakeAPI) UpdateKey(_ context.Context, id, name string, allowCreateBucket bool) error {
	f.calls++
	f.updated++

	key := f.keys[id]
	key.Name = name
	key.Permissions.CreateBucket = allowCreateBucket

	return nil
}

func (f *fakeAPI) GetBucket(_ context.Context, alias string) (*garage.Bucket, error) {
	f.calls++
	return f.buckets[alias], nil
}

func (f *fakeAPI) CreateBucket(_ context.Context, alias string) (*garage.Bucket, error) {
	f.calls++

	bucket := &garage.Bucket{ID: "bucket-" + alias}
	f.buckets[alias] = bucket

	return bucket, nil
}

func (f *fakeAPI) AllowBucketKey(_ context.Context, bucketID, keyID string, p garage.Permissions) error {
	f.calls++

	id := permissionKey{
		bucketID: bucketID,
		keyID:    keyID,
	}
	current := f.permissions[id]
	current.Read = current.Read || p.Read
	current.Write = current.Write || p.Write
	current.Owner = current.Owner || p.Owner
	f.permissions[id] = current

	return nil
}

func TestRun(t *testing.T) {
	t.Parallel()

	t.Run("requires a mode before contacting Garage", func(t *testing.T) {
		t.Parallel()
		api := newFakeAPI()
		r := Reconciler{API: api, Logger: slog.New(slog.DiscardHandler)}
		require.ErrorContains(t, r.Run(t.Context()), "mode")
		assert.Zero(t, api.calls)
	})

	t.Run("reconciles explicit policy grants", func(t *testing.T) {
		t.Parallel()

		api := newFakeAPI()
		api.permissions[permissionKey{bucketID: "bucket-backups", keyID: "GKONE"}] = garage.Permissions{Owner: true}
		api.permissions[permissionKey{bucketID: "bucket-media", keyID: "GKONE"}] = garage.Permissions{
			Read:  true,
			Write: true,
			Owner: true,
		}
		api.permissions[permissionKey{bucketID: "bucket-unmanaged", keyID: "GKONE"}] = garage.Permissions{
			Read:  true,
			Write: true,
		}

		cfg := config.Config{
			Users: []config.User{
				{
					AccessKey: "GKONE",
					SecretKey: "first",
					Policy:    "cnpg",
				},
				{
					AccessKey: "GKTWO",
					SecretKey: "second",
					Policy:    "cnpg",
				},
				{
					Name:   "readonly",
					Policy: "reader",
				},
			},
			Policies: []config.Policy{
				{
					Name: "cnpg",
					Buckets: []config.PolicyBucket{
						{
							Name:  "backups",
							Read:  true,
							Write: true,
						},
					},
				},
				{
					Name: "reader",
					Buckets: []config.PolicyBucket{
						{
							Name: "backups",
							Read: true,
						},
					},
				},
			},
		}
		r := newReconciler(api, cfg)

		err := r.Run(context.Background())

		require.NoError(t, err)
		assert.Equal(t, 2, api.imported)
		assert.Equal(t, 1, api.created)
		assert.Equal(t, garage.Permissions{
			Read:  true,
			Write: true,
			Owner: true,
		}, api.permissions[permissionKey{bucketID: "bucket-backups", keyID: "GKONE"}])
		assert.Equal(t, garage.Permissions{
			Read:  true,
			Write: true,
		}, api.permissions[permissionKey{bucketID: "bucket-backups", keyID: "GKTWO"}])
		assert.Equal(t, garage.Permissions{Read: true}, api.permissions[permissionKey{bucketID: "bucket-backups", keyID: "generated-readonly"}])
		assert.Equal(t, garage.Permissions{
			Read:  true,
			Write: true,
			Owner: true,
		}, api.permissions[permissionKey{bucketID: "bucket-media", keyID: "GKONE"}])
		assert.Equal(t, garage.Permissions{
			Read:  true,
			Write: true,
		}, api.permissions[permissionKey{bucketID: "bucket-unmanaged", keyID: "GKONE"}])
	})

	t.Run("reconciliation is idempotent", func(t *testing.T) {
		t.Parallel()

		api := newFakeAPI()
		cfg := config.Config{
			Users: []config.User{
				{
					AccessKey: "GKONE",
					SecretKey: "secret",
					Policy:    "backup",
				},
				{
					Name:   "generated",
					Policy: "backup",
				},
			},
			Policies: []config.Policy{
				{
					Name: "backup",
					Buckets: []config.PolicyBucket{
						{
							Name: "backups",
							Read: true,
						},
					},
				},
			},
		}
		r := newReconciler(api, cfg)

		require.NoError(t, r.Run(context.Background()))
		require.NoError(t, r.Run(context.Background()))

		assert.Equal(t, 1, api.imported)
		assert.Equal(t, 1, api.created)
	})

	t.Run("logs skipped resources", func(t *testing.T) {
		t.Parallel()

		api := newFakeAPI()
		api.keys["GKONE"] = &garage.Key{
			AccessKeyID: "GKONE",
			Name:        "backup",
		}
		api.buckets["backups"] = &garage.Bucket{ID: "bucket-backups"}

		cfg := config.Config{
			Users: []config.User{
				{
					AccessKey: "GKONE",
					SecretKey: "secret",
					Name:      "backup",
					Policy:    "none",
				},
			},
			Policies: []config.Policy{
				{
					Name: "none",
					Buckets: []config.PolicyBucket{
						{Name: "backups"},
					},
				},
			},
		}
		var logs bytes.Buffer
		r := newReconciler(api, cfg)
		r.Logger = slog.New(slog.NewTextHandler(&logs, nil))

		err := r.Run(context.Background())

		require.NoError(t, err)
		assert.Contains(t, logs.String(), "skipping access key")
		assert.Contains(t, logs.String(), "skipping bucket creation")
	})

	t.Run("skips satisfied grants", func(t *testing.T) {
		t.Parallel()

		api := newFakeAPI()
		api.keys["GKONE"] = &garage.Key{
			AccessKeyID: "GKONE",
			Name:        "backup",
		}
		api.buckets["backups"] = &garage.Bucket{
			ID: "bucket-backups",
			Keys: []garage.BucketKey{
				{
					AccessKeyID: "GKONE",
					Permissions: garage.Permissions{
						Read:  true,
						Write: true,
					},
				},
			},
		}
		cfg := config.Config{
			Users: []config.User{
				{
					AccessKey: "GKONE",
					SecretKey: "secret",
					Name:      "backup",
					Policy:    "backup",
				},
			},
			Policies: []config.Policy{
				{
					Name: "backup",
					Buckets: []config.PolicyBucket{
						{
							Name:  "backups",
							Read:  true,
							Write: true,
						},
					},
				},
			},
		}
		var logs bytes.Buffer
		r := newReconciler(api, cfg)
		r.Logger = slog.New(slog.NewTextHandler(&logs, nil))

		err := r.Run(context.Background())

		require.NoError(t, err)
		assert.Empty(t, api.permissions)
		assert.Contains(t, logs.String(), "skipping bucket grant")
	})

	t.Run("rejects invalid configuration before API calls", func(t *testing.T) {
		t.Parallel()

		api := newFakeAPI()
		cfg := config.Config{
			Users: []config.User{
				{
					Name:   "backup",
					Policy: "missing",
				},
			},
		}

		err := newReconciler(api, cfg).Run(context.Background())

		require.ErrorContains(t, err, `unknown policy "missing"`)
		assert.Zero(t, api.calls)
	})

	t.Run("plan does not mutate Garage", func(t *testing.T) {
		t.Parallel()

		api := newFakeAPI()
		cfg := config.Config{
			Users: []config.User{
				{
					AccessKey: "GKONE",
					SecretKey: "secret",
					Policy:    "backup",
				},
			},
			Policies: []config.Policy{
				{
					Name: "backup",
					Buckets: []config.PolicyBucket{
						{
							Name:  "backups",
							Write: true,
						},
					},
				},
			},
		}
		r := newReconciler(api, cfg)
		r.Mode = Plan

		err := r.Run(context.Background())

		require.NoError(t, err)
		assert.Zero(t, api.created)
		assert.Zero(t, api.imported)
		assert.Empty(t, api.buckets)
		assert.Empty(t, api.permissions)
	})
}

func TestRetryVoid(t *testing.T) {
	t.Parallel()

	t.Run("retries a transient failure with the same input", func(t *testing.T) {
		t.Parallel()

		synctest.Test(t, func(t *testing.T) {
			attempts := 0
			err := retryVoid(t.Context(), slog.New(slog.DiscardHandler), backoff.Default(), "update key", "key-id", func(_ context.Context, id string) error {
				attempts++
				assert.Equal(t, "key-id", id)
				if attempts == 1 {
					return &garage.APIError{Status: http.StatusServiceUnavailable}
				}
				return nil
			})

			require.NoError(t, err)
			assert.Equal(t, 2, attempts)
		})
	})

	t.Run("wraps a permanent failure without retrying", func(t *testing.T) {
		t.Parallel()

		attempts := 0
		failure := &garage.APIError{Status: http.StatusForbidden}
		err := retryVoid(t.Context(), slog.New(slog.DiscardHandler), backoff.Default(), "update key", "key-id", func(_ context.Context, _ string) error {
			attempts++
			require.Equal(t, 1, attempts)
			return failure
		})

		require.ErrorIs(t, err, failure)
		assert.ErrorContains(t, err, "update key:")
	})
}

func TestRetry(t *testing.T) {
	t.Parallel()

	t.Run("returns the last error immediately after nine failed attempts", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			start := time.Now()
			var calls []time.Duration
			var last *garage.APIError
			err := retryVoid(t.Context(), slog.New(slog.DiscardHandler), backoff.Default(), "update key", "id", func(context.Context, string) error {
				calls = append(calls, time.Since(start))
				require.LessOrEqual(t, len(calls), 9)
				last = &garage.APIError{Status: http.StatusServiceUnavailable}
				return last
			})
			require.ErrorIs(t, err, last)
			assert.ErrorContains(t, err, "update key failed after 9 attempts")
			assert.Equal(t, []time.Duration{
				0, time.Second, 3 * time.Second, 7 * time.Second, 15 * time.Second,
				31 * time.Second, 63 * time.Second, 127 * time.Second, 255 * time.Second,
			}, calls)
			assert.Equal(t, 255*time.Second, time.Since(start))
		})
	})

	t.Run("accepts success on the final attempt", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			attempts := 0
			result, err := retry(t.Context(), slog.New(slog.DiscardHandler), backoff.Default(), "get key", "id", func(context.Context, string) (string, error) {
				attempts++
				if attempts < 9 {
					return "", &garage.APIError{Status: http.StatusTooManyRequests}
				}
				return "found", nil
			})
			require.NoError(t, err)
			assert.Equal(t, "found", result)
			assert.Equal(t, 9, attempts)
		})
	})

	t.Run("cancellation interrupts the last wait", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
			defer cancel()
			attempts := 0
			err := retryVoid(ctx, slog.New(slog.DiscardHandler), backoff.Default(), "update key", "id", func(context.Context, string) error {
				attempts++
				return &garage.APIError{Status: http.StatusServiceUnavailable}
			})
			require.ErrorIs(t, err, context.DeadlineExceeded)
			assert.Equal(t, 8, attempts)
		})
	})
}

func TestRetryPolicy(t *testing.T) {
	t.Parallel()

	t.Run("linear retries use fixed intervals", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			policy := backoff.Default()
			policy.Strategy = backoff.Linear
			policy.Interval = 10 * time.Second
			policy.MaxAttempts = 4
			start := time.Now()
			var calls []time.Duration
			err := retryVoid(t.Context(), slog.New(slog.DiscardHandler), policy, "update key", "id", func(context.Context, string) error {
				calls = append(calls, time.Since(start))
				return &garage.APIError{Status: http.StatusServiceUnavailable}
			})
			require.ErrorContains(t, err, "4 attempts")
			assert.Equal(t, []time.Duration{0, 10 * time.Second, 20 * time.Second, 30 * time.Second}, calls)
		})
	})

	t.Run("one attempt disables retries", func(t *testing.T) {
		t.Parallel()
		policy := backoff.Default()
		policy.MaxAttempts = 1
		attempts := 0
		failure := &garage.APIError{Status: http.StatusServiceUnavailable}
		err := retryVoid(t.Context(), slog.New(slog.DiscardHandler), policy, "update key", "id", func(context.Context, string) error {
			attempts++
			return failure
		})
		require.ErrorIs(t, err, failure)
		assert.Equal(t, 1, attempts)
	})
}
