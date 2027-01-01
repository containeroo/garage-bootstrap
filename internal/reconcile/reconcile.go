// Package reconcile makes the declared Garage administrative state converge.
package reconcile

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/gi8lino/garage-bootstrap/internal/backoff"
	"github.com/gi8lino/garage-bootstrap/internal/config"
	"github.com/gi8lino/garage-bootstrap/internal/garage"
)

// AdminAPI is the minimal Garage Admin API surface used by Reconciler.
type AdminAPI interface {
	GetKey(context.Context, string) (*garage.Key, error)
	ListKeys(context.Context) ([]garage.Key, error)
	ImportKey(context.Context, string, string, string) (*garage.Key, error)
	CreateKey(context.Context, string) (*garage.Key, error)
	UpdateKey(context.Context, string, string, bool) error
	GetBucket(context.Context, string) (*garage.Bucket, error)
	CreateBucket(context.Context, string) (*garage.Bucket, error)
	AllowBucketKey(context.Context, string, string, garage.Permissions) error
}

// Mode determines whether reconciliation can write to Garage.
type Mode uint8

const (
	// Apply creates missing resources and grants permissions.
	Apply Mode = iota + 1
	// Plan reports changes without sending writes.
	Plan
)

// Reconciler applies or previews the configured Garage resources.
type Reconciler struct {
	// API manages Garage resources.
	API AdminAPI
	// Config declares desired resources.
	Config config.Config
	// Logger records reconciliation work.
	Logger *slog.Logger
	// Mode must be selected before contacting Garage.
	Mode Mode
	// Retry applies independently to each API call.
	Retry backoff.Policy
}

// keyUpdate identifies a key update.
type keyUpdate struct {
	// key is the current key.
	key *garage.Key
	// declaration is the desired key.
	declaration config.User
}

// grantChange identifies a permission change.
type grantChange struct {
	// bucketID identifies the bucket.
	bucketID string
	// accessKeyID identifies the key.
	accessKeyID string
	// permissions are the changed permissions.
	permissions garage.Permissions
}

// Run reconciles configured keys, buckets, and grants.
func (r Reconciler) Run(ctx context.Context) error {
	if r.Mode != Apply && r.Mode != Plan {
		return errors.New("reconciliation requires apply or plan mode")
	}

	if err := r.Retry.Validate(); err != nil {
		return err
	}

	if err := r.Config.Validate(); err != nil {
		return fmt.Errorf("validate configuration: %w", err)
	}
	if r.API == nil {
		return errors.New("reconciler API is required")
	}
	if r.Logger == nil {
		return errors.New("reconciler logger is required")
	}

	keys, err := r.ensureKeys(ctx)
	if err != nil {
		return err
	}

	buckets, err := r.ensureBuckets(ctx)
	if err != nil {
		return err
	}

	return r.ensureGrants(ctx, keys, buckets)
}

// ensureKeys reconciles configured keys.
func (r Reconciler) ensureKeys(ctx context.Context) (map[string]*garage.Key, error) {
	keys := make(map[string]*garage.Key, len(r.Config.Users))

	for _, declaration := range r.Config.Users {
		key, err := r.ensureKey(ctx, declaration)
		if err != nil {
			return nil, fmt.Errorf("reconcile key %q: %w", declaration.KeyName(), err)
		}
		keys[declaration.KeyName()] = key
	}

	return keys, nil
}

// ensureBuckets reconciles configured buckets.
func (r Reconciler) ensureBuckets(ctx context.Context) (map[string]*garage.Bucket, error) {
	declarations := r.Config.Buckets()
	buckets := make(map[string]*garage.Bucket, len(declarations))

	for _, declaration := range declarations {
		bucket, err := r.ensureBucket(ctx, declaration)
		if err != nil {
			return nil, fmt.Errorf("reconcile bucket %q: %w", declaration, err)
		}
		buckets[declaration] = bucket
	}

	return buckets, nil
}

// ensureGrants reconciles configured grants.
func (r Reconciler) ensureGrants(
	ctx context.Context,
	keys map[string]*garage.Key,
	buckets map[string]*garage.Bucket,
) error {
	for _, declaration := range r.Config.Grants() {
		bucket := buckets[declaration.Bucket]
		key := keys[declaration.User]
		if err := r.ensureGrant(ctx, bucket, key, declaration); err != nil {
			return fmt.Errorf("reconcile grant %q/%q: %w", declaration.Bucket, declaration.User, err)
		}
	}
	return nil
}

// ensureKey reconciles one key.
func (r Reconciler) ensureKey(
	ctx context.Context,
	declaration config.User,
) (*garage.Key, error) {
	key, err := r.findKey(ctx, declaration)
	if err != nil {
		return nil, err
	}

	if key != nil && keyMatchesDeclaration(key, declaration) {
		r.Logger.Info(
			"skipping access key",
			"name", declaration.KeyName(),
			"reason", "already up to date",
		)
		return key, nil
	}

	if key == nil {
		if r.Mode == Plan {
			return r.missingKey(declaration), nil
		}
		key, err = r.createKey(ctx, declaration)
		if err != nil {
			return nil, err
		}
	}

	return r.updateKey(ctx, key, declaration)
}

// findKey finds a configured key.
func (r Reconciler) findKey(ctx context.Context, declaration config.User) (*garage.Key, error) {
	if declaration.AccessKey == "" {
		return r.keyByName(ctx, declaration.KeyName())
	}

	return retry(ctx, r.Logger, r.Retry, "get key", declaration.AccessKey, r.API.GetKey)
}

// missingKey lets plan preview grants for a key that does not exist yet.
func (r Reconciler) missingKey(declaration config.User) *garage.Key {
	action := "would create access key"
	if declaration.AccessKey != "" {
		action = "would import access key"
	}
	r.Logger.Info(action, "name", declaration.KeyName())

	return &garage.Key{
		AccessKeyID: declaration.AccessKey,
		Name:        declaration.KeyName(),
		Permissions: garage.KeyPermissions{
			CreateBucket: declaration.AllowCreateBucket,
		},
	}
}

// createKey creates or imports a key.
func (r Reconciler) createKey(
	ctx context.Context,
	declaration config.User,
) (*garage.Key, error) {
	if declaration.AccessKey == "" {
		r.Logger.Info("creating access key",
			"name", declaration.KeyName(),
		)

		return retry(ctx, r.Logger, r.Retry, "create key", declaration.KeyName(), r.API.CreateKey)
	}

	r.Logger.Info("importing access key",
		"name", declaration.KeyName(),
	)

	return retry(ctx, r.Logger, r.Retry, "import key", declaration, r.importKey)
}

// importKey imports a configured key.
func (r Reconciler) importKey(ctx context.Context, declaration config.User) (*garage.Key, error) {
	return r.API.ImportKey(ctx, declaration.AccessKey, declaration.SecretKey, declaration.KeyName())
}

// updateKey applies key metadata.
func (r Reconciler) updateKey(
	ctx context.Context,
	key *garage.Key,
	declaration config.User,
) (*garage.Key, error) {
	if keyMatchesDeclaration(key, declaration) {
		return key, nil
	}

	if r.Mode == Plan {
		r.Logger.Info("would update access key",
			"name", declaration.KeyName(),
		)
		return key, nil
	}

	r.Logger.Info("updating access key",
		"name", declaration.KeyName(),
	)

	change := keyUpdate{key: key, declaration: declaration}
	if err := retryVoid(ctx, r.Logger, r.Retry, "update key", change, r.applyKeyUpdate); err != nil {
		return nil, err
	}

	key.Name = declaration.KeyName()
	key.Permissions.CreateBucket = declaration.AllowCreateBucket

	return key, nil
}

// keyMatchesDeclaration reports whether the key already matches its declaration.
func keyMatchesDeclaration(key *garage.Key, declaration config.User) bool {
	return key.Name == declaration.KeyName() &&
		key.Permissions.CreateBucket == declaration.AllowCreateBucket
}

// applyKeyUpdate updates one key.
func (r Reconciler) applyKeyUpdate(ctx context.Context, change keyUpdate) error {
	return r.API.UpdateKey(
		ctx,
		change.key.AccessKeyID,
		change.declaration.KeyName(),
		change.declaration.AllowCreateBucket,
	)
}

// keyByName finds exactly one named key.
func (r Reconciler) keyByName(ctx context.Context, name string) (*garage.Key, error) {
	keys, err := retry(ctx, r.Logger, r.Retry, "list keys", name, r.listKeys)
	if err != nil {
		return nil, err
	}

	var match *garage.Key
	for i := range keys {
		if keys[i].Name != name {
			continue
		}
		if match != nil {
			return nil, fmt.Errorf("multiple Garage keys share configured name")
		}
		match = &keys[i]
	}

	return match, nil
}

// listKeys lists keys for a name lookup.
func (r Reconciler) listKeys(ctx context.Context, _ string) ([]garage.Key, error) {
	return r.API.ListKeys(ctx)
}

// ensureBucket reconciles one bucket.
func (r Reconciler) ensureBucket(
	ctx context.Context,
	declaration string,
) (*garage.Bucket, error) {
	bucket, err := retry(ctx, r.Logger, r.Retry, "get bucket", declaration, r.API.GetBucket)
	if err != nil {
		return nil, err
	}

	if bucket != nil {
		r.Logger.Info(
			"skipping bucket creation",
			"name", declaration,
			"reason", "already exists",
		)
		return bucket, nil
	}

	if r.Mode == Plan {
		r.Logger.Info("would create bucket",
			"name", declaration,
		)

		return &garage.Bucket{}, nil
	}

	r.Logger.Info("creating bucket",
		"name", declaration,
	)

	return retry(ctx, r.Logger, r.Retry, "create bucket", declaration, r.API.CreateBucket)
}

// ensureGrant reconciles one grant.
func (r Reconciler) ensureGrant(
	ctx context.Context,
	bucket *garage.Bucket,
	key *garage.Key,
	declaration config.Grant,
) error {
	desired := garage.Permissions{
		Read:  declaration.Read,
		Write: declaration.Write,
		Owner: declaration.Owner,
	}

	if grantSatisfied(bucket, key.AccessKeyID, desired) {
		r.Logger.Info(
			"skipping bucket grant",
			"bucket", declaration.Bucket,
			"key", declaration.User,
			"reason", "permissions already granted",
		)
		return nil
	}

	if r.Mode == Plan {
		r.Logger.Info(
			"would reconcile bucket grant",
			"bucket", declaration.Bucket,
			"key", declaration.User,
			"read", desired.Read,
			"write", desired.Write,
			"owner", desired.Owner,
		)
		return nil
	}

	r.Logger.Info("granting bucket permissions",
		"bucket", declaration.Bucket,
		"key", declaration.User,
	)

	// Garage leaves false permissions unchanged, so an empty grant has no effect.
	if desired == (garage.Permissions{}) {
		return nil
	}

	change := grantChange{
		bucketID:    bucket.ID,
		accessKeyID: key.AccessKeyID,
		permissions: desired,
	}
	return retryVoid(ctx, r.Logger, r.Retry, "allow bucket key", change, r.allowBucketKey)
}

// grantSatisfied reports whether the access key has all requested bucket permissions.
func grantSatisfied(bucket *garage.Bucket, accessKeyID string, desired garage.Permissions) bool {
	current, found := bucket.KeyPermissions(accessKeyID)
	return found && hasPermissions(current, desired)
}

// hasPermissions reports whether current includes all desired permissions.
func hasPermissions(current, desired garage.Permissions) bool {
	if desired.Read && !current.Read {
		return false
	}

	if desired.Write && !current.Write {
		return false
	}

	if desired.Owner && !current.Owner {
		return false
	}

	return true
}

// allowBucketKey applies allowed permissions.
func (r Reconciler) allowBucketKey(ctx context.Context, change grantChange) error {
	return r.API.AllowBucketKey(ctx, change.bucketID, change.accessKeyID, change.permissions)
}

// retryable reports whether an error can be retried.
type retryable interface{ Retryable() bool }

// retry returns the last API error when the retry schedule is exhausted.
func retry[Input, Output any](
	ctx context.Context,
	logger *slog.Logger,
	policy backoff.Policy,
	operation string,
	input Input,
	call func(context.Context, Input) (Output, error),
) (Output, error) {
	var zero Output
	for attempt := 1; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return zero, err
		}

		result, err := call(ctx, input)
		if err == nil {
			return result, nil
		}

		if !isRetryable(err) || policy.MaxAttempts == 1 {
			return zero, fmt.Errorf("%s: %w", operation, err)
		}

		if attempt >= policy.MaxAttempts {
			return zero, fmt.Errorf("%s failed after %d attempts: %w", operation, attempt, err)
		}

		delay := policy.Delay(attempt)
		logger.Warn(
			"Garage Admin API request failed; retrying",
			"operation", operation,
			"attempt", attempt,
			"retry_in", delay,
			"error", err,
		)

		if err := wait(ctx, delay); err != nil {
			return zero, err
		}
	}
}

// retryVoid adapts API calls that return only an error to retry.
func retryVoid[Input any](
	ctx context.Context,
	logger *slog.Logger,
	policy backoff.Policy,
	operation string,
	input Input,
	call func(context.Context, Input) error,
) error {
	_, err := retry(ctx, logger, policy, operation, input, func(ctx context.Context, value Input) (struct{}, error) {
		return struct{}{}, call(ctx, value)
	})
	return err
}

// isRetryable reports whether err supports retrying.
func isRetryable(err error) bool {
	var retriable retryable
	return errors.As(err, &retriable) && retriable.Retryable()
}

// wait waits for delay or context cancellation.
func wait(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
