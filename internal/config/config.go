// Package config loads and validates bootstrap declarations.
package config

import (
	"fmt"
	"net"
	"os"
	"strings"

	"go.yaml.in/yaml/v4"
)

// Config declares the Garage resources and their desired access policies.
type Config struct {
	// Users declares access keys and their assigned policies.
	Users []User `yaml:"users"`
	// Policies defines reusable permissions for named buckets.
	Policies []Policy `yaml:"policies"`
}

// User associates a Garage access key with one bootstrap policy.
type User struct {
	// Name optionally names an imported key and is required for generated keys.
	Name string `yaml:"name"`
	// AccessKey is the access key ID when importing explicit credentials.
	AccessKey string `yaml:"accessKey"`
	// SecretKey is the corresponding secret for an imported key.
	SecretKey string `yaml:"secretKey"`
	// Policy references a named bootstrap policy.
	Policy string `yaml:"policy"`
	// AllowCreateBucket controls Garage's key-level create-bucket permission.
	AllowCreateBucket bool `yaml:"allowCreateBucket"`
}

// KeyName returns the managed Garage key name, defaulting to its access key ID.
func (u User) KeyName() string {
	if u.Name != "" {
		return u.Name
	}
	return u.AccessKey
}

// Policy defines bucket permissions shared by one or more users.
type Policy struct {
	// Name identifies the policy in user declarations.
	Name string `yaml:"name"`
	// Buckets lists per-bucket permission sets and declares the buckets to create.
	Buckets []PolicyBucket `yaml:"buckets"`
}

// PolicyBucket is a policy's exact permission set for one Garage bucket.
type PolicyBucket struct {
	// Name identifies a declared bucket.
	Name string `yaml:"name"`
	// Read allows reading objects and bucket contents.
	Read bool `yaml:"read"`
	// Write allows writing and deleting objects.
	Write bool `yaml:"write"`
	// Owner allows bucket owner operations.
	Owner bool `yaml:"owner"`
}

// Grant is an explicit permission set for a user on a managed bucket.
type Grant struct {
	// Bucket identifies the managed bucket.
	Bucket string
	// User identifies the managed access key by its Garage name.
	User string
	// Read permits reads.
	Read bool
	// Write permits writes.
	Write bool
	// Owner permits owner operations.
	Owner bool
}

// Load parses and validates a single YAML configuration document.
func Load(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("read configuration: %w", err)
	}

	var cfg Config
	if err := yaml.Load(data, &cfg, yaml.WithKnownFields()); err != nil {
		return Config{}, fmt.Errorf("decode configuration: %w", err)
	}

	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}

	return cfg, nil
}

// Validate checks configuration declarations and their relationships.
func (c Config) Validate() error {
	policies, err := c.validatePolicies()
	if err != nil {
		return err
	}

	return c.validateUsers(policies)
}

// validatePolicies checks policy declarations and their bucket entries.
func (c Config) validatePolicies() (map[string]bool, error) {
	policies := make(map[string]bool, len(c.Policies))

	for i, policy := range c.Policies {
		if policy.Name == "" {
			return nil, fmt.Errorf("policies[%d]: name is required", i)
		}
		if policies[policy.Name] {
			return nil, fmt.Errorf("policies[%d]: duplicate name %q", i, policy.Name)
		}

		policies[policy.Name] = true
		if err := policy.validateBuckets(i); err != nil {
			return nil, err
		}
	}

	return policies, nil
}

// validateBuckets checks aliases and rejects duplicates within this policy.
func (policy Policy) validateBuckets(policyIndex int) error {
	seen := make(map[string]bool, len(policy.Buckets))

	for j, bucket := range policy.Buckets {
		if !validBucketName(bucket.Name) {
			return fmt.Errorf("policies[%d].buckets[%d]: invalid bucket name %q", policyIndex, j, bucket.Name)
		}
		if seen[bucket.Name] {
			return fmt.Errorf("policies[%d].buckets[%d]: duplicate bucket %q", policyIndex, j, bucket.Name)
		}

		seen[bucket.Name] = true
	}
	return nil
}

// validBucketName reports whether name meets Garage's bucket alias rules.
func validBucketName(name string) bool {
	return validBucketNameLength(name) &&
		net.ParseIP(name) == nil &&
		validBucketNameBoundary(name) &&
		!reservedBucketName(name) &&
		validBucketNameCharacters(name)
}

// validBucketNameLength reports whether name has a valid Garage alias length.
func validBucketNameLength(name string) bool {
	return len(name) >= 3 && len(name) <= 63
}

// validBucketNameBoundary reports whether name starts and ends with valid characters.
func validBucketNameBoundary(name string) bool {
	first := name[0]
	last := name[len(name)-1]

	return first != '.' && first != '-' &&
		last != '.' && last != '-'
}

// reservedBucketName reports whether name uses a reserved bucket naming pattern.
func reservedBucketName(name string) bool {
	// Reserve the Punycode prefix at the start of any DNS label.
	if strings.HasPrefix(name, "xn--") || strings.Contains(name, ".xn--") {
		return true
	}

	// Reserve the suffix used by S3 Access Point aliases.
	return strings.HasSuffix(name, "-s3alias")
}

// validBucketNameCharacters reports whether name contains only valid Garage alias characters.
func validBucketNameCharacters(name string) bool {
	for _, character := range name {
		if !validBucketNameCharacter(character) {
			return false
		}
	}
	return true
}

// validBucketNameCharacter reports whether character is valid in a Garage bucket alias.
func validBucketNameCharacter(character rune) bool {
	return character == '.' || character == '-' ||
		(character >= 'a' && character <= 'z') ||
		(character >= '0' && character <= '9')
}

// validateUsers checks user credentials, uniqueness, and policy references.
func (c Config) validateUsers(policies map[string]bool) error {
	users := make(map[string]bool, len(c.Users))
	accessKeys := make(map[string]bool, len(c.Users))

	for i, user := range c.Users {
		hasAccessKey := user.AccessKey != ""
		hasSecretKey := user.SecretKey != ""
		if hasAccessKey != hasSecretKey {
			return fmt.Errorf("users[%d]: accessKey and secretKey must be provided together", i)
		}

		name := user.KeyName()
		if name == "" {
			return fmt.Errorf("users[%d]: name is required when accessKey and secretKey are omitted", i)
		}

		if users[name] {
			return fmt.Errorf("users[%d]: duplicate name %q", i, name)
		}
		users[name] = true

		if hasAccessKey {
			if accessKeys[user.AccessKey] {
				return fmt.Errorf("users[%d]: duplicate accessKey %q", i, user.AccessKey)
			}
			accessKeys[user.AccessKey] = true
		}

		if !policies[user.Policy] {
			return fmt.Errorf("users[%d]: unknown policy %q", i, user.Policy)
		}
	}

	return nil
}

// Buckets returns unique bucket aliases in declaration order.
func (c Config) Buckets() []string {
	seen := make(map[string]bool)
	buckets := make([]string, 0)

	for _, policy := range c.Policies {
		for _, bucket := range policy.Buckets {
			if seen[bucket.Name] {
				continue
			}

			seen[bucket.Name] = true
			buckets = append(buckets, bucket.Name)
		}
	}

	return buckets
}

// Grants returns explicitly declared grants in user and bucket declaration order.
func (c Config) Grants() []Grant {
	policies := c.policyBuckets()
	grants := make([]Grant, 0)

	for _, user := range c.Users {
		for _, bucket := range policies[user.Policy] {
			grants = append(grants, bucket.grant(user.KeyName()))
		}
	}

	return grants
}

// policyBuckets indexes bucket permissions by policy name.
func (c Config) policyBuckets() map[string][]PolicyBucket {
	policies := make(map[string][]PolicyBucket, len(c.Policies))

	for _, policy := range c.Policies {
		policies[policy.Name] = policy.Buckets
	}

	return policies
}

// grant returns the bucket permissions granted to the given user.
func (b PolicyBucket) grant(user string) Grant {
	return Grant{
		Bucket: b.Name,
		User:   user,
		Read:   b.Read,
		Write:  b.Write,
		Owner:  b.Owner,
	}
}
