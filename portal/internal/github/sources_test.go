package github

import (
	"strings"
	"testing"
)

func TestParseSources(t *testing.T) {
	env := map[string]string{"GITHUB_TOKEN_A": " tok-a \n", "GITHUB_TOKEN_B": "tok-b"}
	getenv := func(k string) string { return env[k] }

	sources, err := ParseSources(strings.NewReader(`{"sources": [
		{"name": "public", "token_env": "GITHUB_TOKEN_A", "repositories": ["o/r", "o/r.go"]},
		{"name": "mine", "token_env": "GITHUB_TOKEN_B", "all_accessible": true, "exclude": ["o/x"]}]}`), getenv)
	if err != nil {
		t.Fatal(err)
	}
	if len(sources) != 2 || sources[0].Token != "tok-a" || !sources[1].AllAccessible {
		t.Fatalf("sources: %+v", sources)
	}

	bad := map[string]string{
		"unknown field":   `{"sources": [{"name": "a", "token_env": "GITHUB_TOKEN_A", "repositories": ["o/r"], "token": "x"}]}`,
		"no sources":      `{"sources": []}`,
		"both":            `{"sources": [{"name": "a", "token_env": "GITHUB_TOKEN_A", "repositories": ["o/r"], "all_accessible": true}]}`,
		"neither":         `{"sources": [{"name": "a", "token_env": "GITHUB_TOKEN_A"}]}`,
		"exclude on list": `{"sources": [{"name": "a", "token_env": "GITHUB_TOKEN_A", "repositories": ["o/r"], "exclude": ["o/x"]}]}`,
		"repeated name": `{"sources": [{"name": "a", "token_env": "GITHUB_TOKEN_A", "repositories": ["o/r"]},
			{"name": "a", "token_env": "GITHUB_TOKEN_B", "repositories": ["o/s"]}]}`,
		"other env var": `{"sources": [{"name": "a", "token_env": "DATABASE_URL", "repositories": ["o/r"]}]}`,
		"token unset":   `{"sources": [{"name": "a", "token_env": "GITHUB_TOKEN_C", "repositories": ["o/r"]}]}`,
		"bad repo":      `{"sources": [{"name": "a", "token_env": "GITHUB_TOKEN_A", "repositories": ["../etc"]}]}`,
		"two values":    `{"sources": [{"name": "a", "token_env": "GITHUB_TOKEN_A", "repositories": ["o/r"]}]} {}`,
	}
	for name, doc := range bad {
		if _, err := ParseSources(strings.NewReader(doc), getenv); err == nil {
			t.Errorf("%s: accepted", name)
		} else if strings.Contains(err.Error(), "tok-") {
			t.Errorf("%s: token in error: %v", name, err)
		}
	}
}

func TestResolveRefusesOtherHosts(t *testing.T) {
	c, err := NewClient("https://api.github.com", "t", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.resolve("https://evil.example/repos/o/r/pulls?page=2"); err == nil {
		t.Fatal("followed a link to another host")
	}
	u, err := c.resolve("https://api.github.com/repos/o/r/pulls?page=2")
	if err != nil || u.String() != "https://api.github.com/repos/o/r/pulls?page=2" {
		t.Fatalf("%v %v", u, err)
	}
}
