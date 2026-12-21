package garage

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/containeroo/tinyflags"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestClientUsesAdminAPIAndBearerToken(t *testing.T) {
	t.Parallel()

	t.Run("Uses admin API and Bearer token", func(t *testing.T) {
		t.Parallel()

		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "/v2/GetBucketInfo", r.URL.Path)
			assert.Equal(t, "backups", r.URL.Query().Get("globalAlias"))
			assert.Equal(t, "Bearer token", r.Header.Get("Authorization"))
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"bucket-id","keys":[{"accessKeyId":"key-id","permissions":{"read":true}}]}`))
		}))
		defer server.Close()

		adminURL, err := url.Parse(server.URL)
		require.NoError(t, err)

		client := NewClient(adminURL, tinyflags.NewSecret("token"), time.Second)
		bucket, err := client.GetBucket(context.Background(), "backups")

		require.NoError(t, err)
		assert.Equal(t, "bucket-id", bucket.ID)
		permissions, found := bucket.KeyPermissions("key-id")
		assert.True(t, found)
		assert.True(t, permissions.Read)
	})

	t.Run("UpdateKey builds typed request", func(t *testing.T) {
		t.Parallel()

		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Empty(t, r.Header.Get("Authorization"))
			assert.Equal(t, "/v2/UpdateKey", r.URL.Path)
			assert.Equal(t, "key-id", r.URL.Query().Get("id"))

			var body updateKeyRequest
			require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
			assert.Equal(t, "backup", body.Name)
			assert.True(t, body.Allow.CreateBucket)
		}))
		defer server.Close()

		adminURL, err := url.Parse(server.URL)
		require.NoError(t, err)
		client := NewClient(adminURL, tinyflags.Secret{}, time.Second)

		require.NoError(t, client.UpdateKey(context.Background(), "key-id", "backup", true))
	})
}

func TestClientLookupsHandleNotFound(t *testing.T) {
	t.Parallel()

	t.Run("GetKey", func(t *testing.T) {
		t.Parallel()

		client := statusClient(t, http.MethodGet, "/v2/GetKeyInfo", http.StatusNotFound)

		key, err := client.GetKey(context.Background(), "missing-key")

		require.NoError(t, err)
		assert.Nil(t, key)
	})

	t.Run("GetBucket", func(t *testing.T) {
		t.Parallel()

		client := statusClient(t, http.MethodGet, "/v2/GetBucketInfo", http.StatusNotFound)

		bucket, err := client.GetBucket(context.Background(), "missing-bucket")

		require.NoError(t, err)
		assert.Nil(t, bucket)
	})
}

func TestClientListKeysPropagatesHTTPError(t *testing.T) {
	t.Parallel()

	t.Run("not found", func(t *testing.T) {
		t.Parallel()

		client := statusClient(t, http.MethodGet, "/v2/ListKeys", http.StatusNotFound)

		keys, err := client.ListKeys(context.Background())

		assert.Nil(t, keys)
		assertAPIError(t, err, "/v2/ListKeys", http.StatusNotFound, false)
	})

	t.Run("forbidden", func(t *testing.T) {
		t.Parallel()

		client := statusClient(t, http.MethodGet, "/v2/ListKeys", http.StatusForbidden)

		keys, err := client.ListKeys(context.Background())

		assert.Nil(t, keys)
		assertAPIError(t, err, "/v2/ListKeys", http.StatusForbidden, false)
	})

	t.Run("rate limited", func(t *testing.T) {
		t.Parallel()

		client := statusClient(t, http.MethodGet, "/v2/ListKeys", http.StatusTooManyRequests)

		keys, err := client.ListKeys(context.Background())

		assert.Nil(t, keys)
		assertAPIError(t, err, "/v2/ListKeys", http.StatusTooManyRequests, true)
	})

	t.Run("server error", func(t *testing.T) {
		t.Parallel()

		client := statusClient(t, http.MethodGet, "/v2/ListKeys", http.StatusInternalServerError)

		keys, err := client.ListKeys(context.Background())

		assert.Nil(t, keys)
		assertAPIError(t, err, "/v2/ListKeys", http.StatusInternalServerError, true)
	})
}

func TestAPIErrorRetryable(t *testing.T) {
	t.Parallel()

	assert.True(t, (&APIError{Status: 0}).Retryable())
}

func TestClientLookupsPropagateOtherErrors(t *testing.T) {
	t.Parallel()

	t.Run("GetKey", func(t *testing.T) {
		t.Parallel()

		client := statusClient(t, http.MethodGet, "/v2/GetKeyInfo", http.StatusInternalServerError)

		key, err := client.GetKey(context.Background(), "key")

		assert.Nil(t, key)
		assertAPIError(t, err, "/v2/GetKeyInfo", http.StatusInternalServerError, true)
	})

	t.Run("GetBucket", func(t *testing.T) {
		t.Parallel()

		client := statusClient(t, http.MethodGet, "/v2/GetBucketInfo", http.StatusInternalServerError)

		bucket, err := client.GetBucket(context.Background(), "bucket")

		assert.Nil(t, bucket)
		assertAPIError(t, err, "/v2/GetBucketInfo", http.StatusInternalServerError, true)
	})
}

func TestClientCreateKeyDoesNotIgnoreNotFound(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(server.Close)

	adminURL, err := url.Parse(server.URL)
	require.NoError(t, err)
	client := NewClient(adminURL, tinyflags.Secret{}, time.Second)

	_, err = client.CreateKey(context.Background(), "key")
	var apiErr *APIError
	require.ErrorAs(t, err, &apiErr)
	assert.Equal(t, http.StatusNotFound, apiErr.Status)
}

func TestClientRequestReturnsRawHTTPResponse(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodGet, r.Method)
		assert.Equal(t, "/v2/ListKeys", r.URL.Path)
		assert.Equal(t, "Bearer token", r.Header.Get("Authorization"))
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte("not JSON"))
	}))
	t.Cleanup(server.Close)

	adminURL, err := url.Parse(server.URL)
	require.NoError(t, err)
	client := NewClient(adminURL, tinyflags.NewSecret("token"), time.Second)

	status, body, err := client.get(context.Background(), client.endpoint("ListKeys", nil))
	require.NoError(t, err)
	assert.Equal(t, http.StatusServiceUnavailable, status)
	assert.Equal(t, []byte("not JSON"), body)
}

func TestClientSuccessStatusesAndJSONDecoding(t *testing.T) {
	t.Parallel()

	t.Run("GetKey requires HTTP 200", func(t *testing.T) {
		t.Parallel()

		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"accessKeyId":"key-id"}`))
		}))
		t.Cleanup(server.Close)

		adminURL, err := url.Parse(server.URL)
		require.NoError(t, err)
		client := NewClient(adminURL, tinyflags.Secret{}, time.Second)

		key, err := client.GetKey(context.Background(), "key-id")
		assert.Nil(t, key)
		var apiErr *APIError
		require.ErrorAs(t, err, &apiErr)
		assert.Equal(t, http.StatusCreated, apiErr.Status)
	})

	t.Run("CreateBucket accepts HTTP 201 and decodes its body", func(t *testing.T) {
		t.Parallel()

		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, http.MethodPost, r.Method)
			assert.Equal(t, "/v2/CreateBucket", r.URL.Path)
			assert.Equal(t, "application/json", r.Header.Get("Content-Type"))
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":"bucket-id"}`))
		}))
		t.Cleanup(server.Close)

		adminURL, err := url.Parse(server.URL)
		require.NoError(t, err)
		client := NewClient(adminURL, tinyflags.Secret{}, time.Second)

		bucket, err := client.CreateBucket(context.Background(), "backups")
		require.NoError(t, err)
		assert.Equal(t, "bucket-id", bucket.ID)
	})

	t.Run("UpdateKey accepts HTTP 204 with no body", func(t *testing.T) {
		t.Parallel()

		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, http.MethodPost, r.Method)
			w.WriteHeader(http.StatusNoContent)
		}))
		t.Cleanup(server.Close)

		adminURL, err := url.Parse(server.URL)
		require.NoError(t, err)
		client := NewClient(adminURL, tinyflags.Secret{}, time.Second)

		require.NoError(t, client.UpdateKey(context.Background(), "id", "name", true))
	})

	t.Run("successful response with malformed JSON returns decode error", func(t *testing.T) {
		t.Parallel()

		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte("not JSON"))
		}))
		t.Cleanup(server.Close)

		adminURL, err := url.Parse(server.URL)
		require.NoError(t, err)
		client := NewClient(adminURL, tinyflags.Secret{}, time.Second)

		keys, err := client.ListKeys(context.Background())
		assert.Nil(t, keys)
		require.ErrorContains(t, err, "decode /v2/ListKeys response")
	})
}

func TestClientPostOperationsPropagateHTTPError(t *testing.T) {
	t.Parallel()

	t.Run("import key", func(t *testing.T) {
		t.Parallel()

		client := statusClient(t, http.MethodPost, "/v2/ImportKey", http.StatusTooManyRequests)

		_, err := client.ImportKey(context.Background(), "id", "secret", "name")

		assertAPIError(t, err, "/v2/ImportKey", http.StatusTooManyRequests, true)
	})

	t.Run("create key", func(t *testing.T) {
		t.Parallel()

		client := statusClient(t, http.MethodPost, "/v2/CreateKey", http.StatusTooManyRequests)

		_, err := client.CreateKey(context.Background(), "name")

		assertAPIError(t, err, "/v2/CreateKey", http.StatusTooManyRequests, true)
	})

	t.Run("update key", func(t *testing.T) {
		t.Parallel()

		client := statusClient(t, http.MethodPost, "/v2/UpdateKey", http.StatusTooManyRequests)

		err := client.UpdateKey(context.Background(), "id", "name", false)

		assertAPIError(t, err, "/v2/UpdateKey", http.StatusTooManyRequests, true)
	})

	t.Run("create bucket", func(t *testing.T) {
		t.Parallel()

		client := statusClient(t, http.MethodPost, "/v2/CreateBucket", http.StatusTooManyRequests)

		_, err := client.CreateBucket(context.Background(), "name")

		assertAPIError(t, err, "/v2/CreateBucket", http.StatusTooManyRequests, true)
	})

	t.Run("allow bucket key", func(t *testing.T) {
		t.Parallel()

		client := statusClient(t, http.MethodPost, "/v2/AllowBucketKey", http.StatusTooManyRequests)

		err := client.AllowBucketKey(context.Background(), "bucket", "key", Permissions{Read: true})

		assertAPIError(t, err, "/v2/AllowBucketKey", http.StatusTooManyRequests, true)
	})
}

// statusClient returns an isolated client backed by a server with a fixed status.
func statusClient(t *testing.T, method, path string, status int) *Client {
	t.Helper()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, method, r.Method)
		assert.Equal(t, path, r.URL.Path)
		w.WriteHeader(status)
		_, _ = w.Write([]byte("not JSON"))
	}))
	t.Cleanup(server.Close)

	adminURL, err := url.Parse(server.URL)
	require.NoError(t, err)

	return NewClient(adminURL, tinyflags.Secret{}, time.Second)
}

// assertAPIError checks the HTTP status, endpoint, and retry classification.
func assertAPIError(t *testing.T, err error, path string, status int, retryable bool) {
	t.Helper()

	var apiErr *APIError
	require.ErrorAs(t, err, &apiErr)
	assert.Equal(t, path, apiErr.Endpoint)
	assert.Equal(t, status, apiErr.Status)
	assert.Equal(t, retryable, apiErr.Retryable())
}
