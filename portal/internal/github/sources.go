// Package github syncs a dated copy of what's happening in GitHub repositories
// (branches, pull requests, Actions runs, release state) through GitHub's REST
// API. Decision 006; docs/design/github-repositories.md.
//
// It only reads from GitHub. Tokens come from the environment and never
// appear in an error, a log line or a response.
package github

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
)

// Source is one token and the repositories it's used for.
type Source struct {
	Name          string   `json:"name"`
	TokenEnv      string   `json:"token_env"`
	AllAccessible bool     `json:"all_accessible"`
	Repositories  []string `json:"repositories"`
	Exclude       []string `json:"exclude"`

	// Token is read from TokenEnv by LoadSources. Never serialised.
	Token string `json:"-"`
}

var (
	repoNameRe   = regexp.MustCompile(`^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$`)
	sourceNameRe = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)
	envNameRe    = regexp.MustCompile(`^GITHUB_TOKEN_[A-Z0-9_]+$`)
)

// ValidRepo reports whether name is a GitHub OWNER/REPO.
func ValidRepo(name string) bool {
	return len(name) <= 140 && repoNameRe.MatchString(name) && !strings.Contains(name, "..")
}

// LoadSources reads and checks GITHUB_SOURCES_FILE, then reads each source's
// token from the environment (getenv; os.Getenv in production).
func LoadSources(path string, getenv func(string) string) ([]Source, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("GITHUB_SOURCES_FILE: %w", err)
	}
	sources, err := ParseSources(bytes.NewReader(data), getenv)
	if err != nil {
		return nil, fmt.Errorf("GITHUB_SOURCES_FILE %s: %w", path, err)
	}
	return sources, nil
}

// ParseSources decodes strictly: an unknown field, a source with both or
// neither of repositories and all_accessible, a repeated name or a token
// variable that isn't set is an error naming the source.
func ParseSources(r io.Reader, getenv func(string) string) ([]Source, error) {
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	var doc struct {
		Sources []Source `json:"sources"`
	}
	if err := dec.Decode(&doc); err != nil {
		return nil, err
	}
	if dec.More() {
		return nil, errors.New("more than one JSON value")
	}
	if len(doc.Sources) == 0 {
		return nil, errors.New("no sources")
	}
	names := map[string]bool{}
	for i := range doc.Sources {
		s := &doc.Sources[i]
		switch {
		case !sourceNameRe.MatchString(s.Name):
			return nil, fmt.Errorf("source %d: name %q must be 1-64 letters, digits, '.', '_' or '-'", i+1, s.Name)
		case names[s.Name]:
			return nil, fmt.Errorf("source %q is listed twice", s.Name)
		case !envNameRe.MatchString(s.TokenEnv):
			return nil, fmt.Errorf("source %q: token_env must be GITHUB_TOKEN_ followed by capitals, digits or '_'", s.Name)
		case s.AllAccessible == (len(s.Repositories) > 0):
			return nil, fmt.Errorf("source %q: give either repositories or all_accessible: true", s.Name)
		case len(s.Exclude) > 0 && !s.AllAccessible:
			return nil, fmt.Errorf("source %q: exclude only applies with all_accessible", s.Name)
		}
		names[s.Name] = true
		for _, list := range [][]string{s.Repositories, s.Exclude} {
			for _, repo := range list {
				if !ValidRepo(repo) {
					return nil, fmt.Errorf("source %q: %q isn't OWNER/REPO", s.Name, repo)
				}
			}
		}
		s.Token = strings.TrimSpace(getenv(s.TokenEnv))
		if s.Token == "" {
			return nil, fmt.Errorf("source %q: %s is not set", s.Name, s.TokenEnv)
		}
	}
	return doc.Sources, nil
}
