package secrets

import (
	"regexp"
	"sort"
	"strings"
)

// Recommended homes (docs/config-placement.md).
const (
	PlaceStore       = "store"       // secrets: a secret store, never Git
	PlaceEnvironment = "environment" // differs per deployment: per-environment overlay or parameter store
	PlaceShared      = "shared"      // several services must agree: one shared definition
	PlaceGit         = "git"         // deploy-time setting of one service: next to its code, in Git
)

// Names whose values usually differ per deployment: addresses, identities of
// external systems (OAuth client IDs are registered per environment), host specifics.
var perEnvironmentName = regexp.MustCompile(`(?i)(^|_)(URL|URI|HOST|HOSTNAME|DOMAIN|ISSUER_URL|ENDPOINT|ORIGIN|ADDR|PROXIES|REGION|BIND|CLIENT_ID|EMAIL|GID)$`)

// placement recommends where an item should live, and why.
func placement(it *Item) (string, string) {
	if it.Kind == KindSecret {
		return PlaceStore, "a secret: keep it in the secret store and out of Git"
	}
	// Wiring: a value built from other variables (${…}) belongs with the file
	// that wires the service together; the variables it uses are placed on their own.
	derived, literal := false, false
	scopes := map[string]bool{}
	for _, s := range it.Declared {
		if strings.Contains(s.Value, "${") {
			derived = true
		} else if s.Value != "" {
			literal = true
		}
		if s.Scope != "" {
			scopes[strings.SplitN(s.Scope, "/", 2)[0]] = true
		}
	}
	switch {
	case derived && !literal:
		return PlaceGit, "wiring: built from other variables, so it stays in the file that wires the service"
	case len(scopes) > 1:
		return PlaceShared, "used by several projects (" + strings.Join(sortedKeys(scopes), ", ") + "): define it once so they can't disagree"
	case perEnvironmentName.MatchString(it.Name):
		return PlaceEnvironment, "an address or identity that differs per deployment: per-environment overlay or parameter store"
	}
	return PlaceGit, "a setting of one service that rarely changes: keep it in Git, reviewed with the code"
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
