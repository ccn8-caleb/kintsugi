package server

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ccn8-caleb/kintsugi/portal/internal/audit"
)

// writePolicy puts a minimal docker_label rule into the test repository.
func writePolicy(t *testing.T, env *testEnv, id, environment string) {
	t.Helper()
	dir := filepath.Join(env.cfg.RepoRoot, audit.PoliciesDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	body := "apiVersion: kintsugi/v1\nkind: PolicyRule\nid: " + id + "\ndescription: test rule\nscope: docker_label\n" +
		"environment: " + environment + "\nseverity: warn\nrequire:\n  - key: kintsugi.tier\n"
	if err := os.WriteFile(filepath.Join(dir, id+".yaml"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func removePolicy(t *testing.T, env *testEnv, id string) {
	t.Helper()
	if err := os.Remove(filepath.Join(env.cfg.RepoRoot, audit.PoliciesDir, id+".yaml")); err != nil {
		t.Fatal(err)
	}
}

// testRepoWithPolicies returns a temporary repository root holding a copy of
// this repository's .kintsugi/policies, so tests run against the real rules.
func testRepoWithPolicies(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	src := filepath.Join("..", "..", "..", audit.PoliciesDir)
	entries, err := os.ReadDir(src)
	if err != nil {
		t.Fatalf("read %s: %v", src, err)
	}
	dst := filepath.Join(root, audit.PoliciesDir)
	if err := os.MkdirAll(dst, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		raw, err := os.ReadFile(filepath.Join(src, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dst, e.Name()), raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}
