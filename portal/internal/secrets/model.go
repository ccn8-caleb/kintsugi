// Package secrets builds the Configs & Secrets inventory from three layers:
// what the repository declares, what watched containers use, and what the
// secret store (AWS SSM or OpenBao) holds. Metadata only: secret values are
// never read from the store, and repository values are kept only for configs.
// Design: docs/design/secrets-inventory.md.
package secrets

import (
	"regexp"
	"strings"
	"time"
)

// Kinds.
const (
	KindSecret = "secret"
	KindConfig = "config"
)

// Findings.
const (
	FindingMissingInStore = "missing-in-store" // declared, not in the store
	FindingNotDeclared    = "not-declared"     // in the store, referenced nowhere in the repository
	FindingNotInRuntime   = "not-in-runtime"   // declared for a Compose project whose containers lack it
	FindingRotationDue    = "rotation-due"     // store entry unchanged for longer than the limit
	FindingHardcoded      = "hardcoded"        // a secret written as a literal value in the repository
)

// Source is one place an item appears.
type Source struct {
	Layer  string `json:"layer"`  // declared | runtime | store
	Origin string `json:"origin"` // e.g. compose, env-example, ExternalSecret, ConfigMap, docker
	File   string `json:"file,omitempty"`
	Line   int    `json:"line,omitempty"`
	// Scope is the Compose project, Kubernetes namespace or container it belongs to.
	Scope string `json:"scope,omitempty"`
	// Ref is a store path the repository names (ExternalSecret remoteRef.key).
	Ref    string `json:"ref,omitempty"`
	Detail string `json:"detail,omitempty"`
	// Value: a config value as written in the repository (never set for secrets).
	Value string `json:"value,omitempty"`
	// Literal: the repository writes a value here (not a ${VAR} reference or an empty example).
	Literal bool `json:"literal,omitempty"`
}

// StoreEntry is a secret store item's metadata.
type StoreEntry struct {
	Path         string            `json:"path"`
	Type         string            `json:"type"` // SSM: String | StringList | SecureString; OpenBao: kv
	Version      int64             `json:"version"`
	LastModified time.Time         `json:"lastModified"`
	ModifiedBy   string            `json:"modifiedBy,omitempty"`
	Description  string            `json:"description,omitempty"`
	Metadata     map[string]string `json:"metadata,omitempty"` // OpenBao custom_metadata
}

// Secret reports whether the entry holds a secret (vs. plain configuration).
func (e StoreEntry) Secret() bool { return e.Type != "String" && e.Type != "StringList" }

var (
	secretName = regexp.MustCompile(`(?i)(PASSWORD|PASSWD|SECRET|TOKEN|API_?KEY|(^|_)KEY$|PRIVATE|CREDENTIAL|DSN|SALT)`)
	// Settings about a secret rather than the secret itself (TOKEN_URL, COOKIE_SECURE…).
	settingName = regexp.MustCompile(`(?i)_(URL|URI|ENDPOINT|ENABLED|SECURE|PATH|FILE|NAME|ID|TTL|EXPIRY|EXPIRES|LIFETIME|LENGTH|HEADER|ALGORITHM|TYPE|ATTRIBUTE_PATH|BACKEND|PREFIX|MOUNT|NAMESPACE|DAYS|MAX_AGE_DAYS)$`)
	// Connection strings that usually embed credentials.
	connectionName = regexp.MustCompile(`(?i)(DATABASE_URL|_DSN|DB_URL|REDIS_URL|AMQP_URL|MONGO(DB)?_URI|CONNECTION_STRING)$`)
)

// SecretByName guesses from a variable name whether it holds a secret.
func SecretByName(name string) bool {
	if connectionName.MatchString(name) {
		return true
	}
	return secretName.MatchString(name) && !settingName.MatchString(name)
}

// Normalize is the name items are matched by: the last path segment,
// upper-case, with '-', '.' and '/' as '_'.
func Normalize(name string) string {
	if i := strings.LastIndex(name, "/"); i >= 0 {
		name = name[i+1:]
	}
	return strings.ToUpper(strings.NewReplacer("-", "_", ".", "_").Replace(name))
}
