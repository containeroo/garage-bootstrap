package cli

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gi8lino/garage-bootstrap/internal/server"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParse(t *testing.T) {
	t.Parallel()

	t.Run("rejects relative admin URL", func(t *testing.T) {
		t.Parallel()

		args := []string{
			"serve",
			"--admin-url", "/admin",
			"--config", "/config/bootstrap.yaml",
		}

		err := Run(t.Context(), "test", args, io.Discard, io.Discard)

		assert.Error(t, err)
	})

	t.Run("rejects unsupported check interval", func(t *testing.T) {
		t.Parallel()

		args := []string{
			"serve",
			"--admin-url", "https://garage.example",
			"--config", "/config/bootstrap.yaml",
			"--check-interval", "30s",
		}

		err := Run(t.Context(), "test", args, io.Discard, io.Discard)

		assert.Error(t, err)
	})
}

func TestCommandScope(t *testing.T) {
	t.Parallel()

	t.Run("requires a command", func(t *testing.T) {
		t.Parallel()
		err := Run(t.Context(), "test", nil, io.Discard, io.Discard)
		require.Error(t, err)
	})

	t.Run("rejects unknown commands", func(t *testing.T) {
		t.Parallel()
		err := Run(t.Context(), "test", []string{"deploy"}, io.Discard, io.Discard)
		require.Error(t, err)
	})

	t.Run("validate rejects API flags", func(t *testing.T) {
		t.Parallel()
		err := Run(t.Context(), "test", []string{"validate", "--config", "config.yaml", "--admin-url", "https://garage.example"}, io.Discard, io.Discard)
		require.ErrorContains(t, err, "admin-url")
	})

	t.Run("plan requires an Admin URL", func(t *testing.T) {
		t.Parallel()
		err := Run(t.Context(), "test", []string{"plan", "--config", "config.yaml"}, io.Discard, io.Discard)
		require.ErrorContains(t, err, "admin-url")
	})

	t.Run("apply rejects health server flags", func(t *testing.T) {
		t.Parallel()
		err := Run(t.Context(), "test", []string{"apply", "--config", "config.yaml", "--admin-url", "https://garage.example", "--listen-address", ":8080"}, io.Discard, io.Discard)
		require.ErrorContains(t, err, "listen-address")
	})
}

func TestManagementHandler(t *testing.T) {
	t.Parallel()

	t.Run("GET healthz", func(t *testing.T) {
		t.Parallel()

		handler := server.ManagementHandler()
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodGet, "/healthz", nil)

		handler.ServeHTTP(recorder, request)

		assert.Equal(t, http.StatusOK, recorder.Code)
		assert.Equal(t, "ok\n", recorder.Body.String())
	})

	t.Run("POST healthz", func(t *testing.T) {
		t.Parallel()

		handler := server.ManagementHandler()
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodPost, "/healthz", nil)

		handler.ServeHTTP(recorder, request)

		assert.Equal(t, http.StatusMethodNotAllowed, recorder.Code)
	})

	t.Run("unknown path", func(t *testing.T) {
		t.Parallel()

		handler := server.ManagementHandler()
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodGet, "/missing", nil)

		handler.ServeHTTP(recorder, request)

		assert.Equal(t, http.StatusNotFound, recorder.Code)
	})
}

func TestRunReconcilesOnceBeforeServingHealth(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32
	admin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		assert.Equal(t, "/v2/ListKeys", r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[ { "accessKeyId": "key-id", "name": "backup", "permissions": { "createBucket": false } } ]`))
	}))
	defer admin.Close()

	path := filepath.Join(t.TempDir(), "bootstrap.yaml")
	require.NoError(t, os.WriteFile(path, []byte("users:\n  - name: backup\n    policy: none\npolicies:\n  - name: none\n"), 0o600))

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	address := listener.Addr().String()
	require.NoError(t, listener.Close())

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stderr := &bytes.Buffer{}
	done := make(chan error, 1)
	go func() {
		done <- Run(ctx, "test", []string{
			"serve",
			"--admin-url", admin.URL,
			"--config", path,
			"--listen-address", address,
		}, &bytes.Buffer{}, stderr)
	}()

	healthURL := "http://" + address + "/healthz"
	client := &http.Client{Timeout: 100 * time.Millisecond}
	deadline := time.Now().Add(3 * time.Second)
	for {
		response, err := client.Get(healthURL)
		if err == nil {
			require.Equal(t, http.StatusOK, response.StatusCode)
			_ = response.Body.Close()
			break
		}
		select {
		case runErr := <-done:
			t.Fatalf("server exited before becoming healthy: %v", runErr)
		default:
		}
		if time.Now().After(deadline) {
			t.Fatalf("health endpoint did not become available: %v", err)
		}
		time.Sleep(10 * time.Millisecond)
	}

	assert.EqualValues(t, 1, calls.Load())
	cancel()
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(3 * time.Second):
		t.Fatal("server did not shut down")
	}
	assert.Contains(t, stderr.String(), "starting garage bootstrap")
	assert.Contains(t, stderr.String(), "configuration loaded")
	assert.Contains(t, stderr.String(), "starting reconciliation")
	assert.Contains(t, stderr.String(), "starting server")
}

func TestRunFailsBeforeStartingHealthServer(t *testing.T) {
	t.Parallel()

	admin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer admin.Close()

	path := filepath.Join(t.TempDir(), "bootstrap.yaml")
	require.NoError(t, os.WriteFile(path, []byte("users:\n  - name: backup\n    policy: none\npolicies:\n  - name: none\n"), 0o600))

	err := Run(context.Background(), "test", []string{
		"serve",
		"--admin-url", admin.URL,
		"--config", path,
		"--listen-address", "127.0.0.1:0",
	}, &bytes.Buffer{}, &bytes.Buffer{})
	require.Error(t, err)
	assert.ErrorContains(t, err, "HTTP 401")
}

func TestApply(t *testing.T) {
	t.Parallel()

	t.Run("exits after reconciliation without serving health checks", func(t *testing.T) {
		t.Parallel()

		path := filepath.Join(t.TempDir(), "bootstrap.yaml")
		require.NoError(t, os.WriteFile(path, []byte("users: []\npolicies: []\n"), 0o600))

		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		defer cancel()
		var logs bytes.Buffer
		err := Run(ctx, "test", []string{
			"apply",
			"--admin-url", "https://garage.example",
			"--config", path,
		}, &bytes.Buffer{}, &logs)

		require.NoError(t, err)
		require.NoError(t, ctx.Err())
		assert.Contains(t, logs.String(), "reconciliation complete")
		assert.NotContains(t, logs.String(), "starting server")
	})

	t.Run("returns configuration errors", func(t *testing.T) {
		t.Parallel()

		path := filepath.Join(t.TempDir(), "bootstrap.yaml")
		require.NoError(t, os.WriteFile(path, []byte("users: [{}]\n"), 0o600))

		err := Run(t.Context(), "test", []string{
			"apply",
			"--admin-url", "https://garage.example",
			"--config", path,
		}, &bytes.Buffer{}, &bytes.Buffer{})

		require.ErrorContains(t, err, "name is required")
	})
}

func TestValidate(t *testing.T) {
	t.Parallel()

	t.Run("checks a policy without Garage credentials", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "bootstrap.yaml")
		require.NoError(t, os.WriteFile(path, []byte("policies: [{name: backups, buckets: [{name: db-backups}]}]"), 0o600))

		var stdout bytes.Buffer
		err := Run(t.Context(), "test", []string{"validate", "--config", path}, &stdout, &bytes.Buffer{})
		require.NoError(t, err)
		assert.Equal(t, "Configuration is valid.\n", stdout.String())
	})

	t.Run("rejects an unknown policy", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "bootstrap.yaml")
		require.NoError(t, os.WriteFile(path, []byte("users: [{name: backup, policy: missing}]"), 0o600))

		err := Run(t.Context(), "test", []string{"validate", "--config", path}, &bytes.Buffer{}, &bytes.Buffer{})
		require.ErrorContains(t, err, "unknown policy")
	})
}

func TestPlan(t *testing.T) {
	t.Parallel()

	admin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodGet, r.Method)
		assert.Equal(t, "/v2/GetBucketInfo", r.URL.Path)
		w.WriteHeader(http.StatusNotFound)
	}))
	defer admin.Close()

	path := filepath.Join(t.TempDir(), "bootstrap.yaml")
	require.NoError(t, os.WriteFile(path, []byte("policies: [{name: backups, buckets: [{name: db-backups}]}]"), 0o600))

	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	var logs bytes.Buffer
	err := Run(ctx, "test", []string{"plan", "--config", path, "--admin-url", admin.URL}, &bytes.Buffer{}, &logs)
	require.NoError(t, err)
	require.NoError(t, ctx.Err())
	assert.Contains(t, logs.String(), "would create bucket")
	assert.Contains(t, logs.String(), "db-backups")
}
