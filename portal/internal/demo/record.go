package demo

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/ccn8-caleb/kintsugi/portal/internal/server"
)

// Recording is one recorded response, as the demo layer replays it.
type Recording struct {
	Status int             `json:"status"`
	Body   json.RawMessage `json:"body"`
}

// Manifest describes a recording: what was built from what, and every
// route's demo mode for the browser's demo layer.
type Manifest struct {
	Built      time.Time          `json:"built"`
	InfraNexus *InfraNexusInfo    `json:"infraNexus,omitempty"`
	Roles      []string           `json:"roles"`
	Routes     []server.DemoRoute `json:"routes"`
	Counts     map[string]int     `json:"counts"` // recordings per role
}

// InfraNexusInfo names the infra-nexus checkout the demo's public scan used.
type InfraNexusInfo struct {
	Ref    string `json:"ref"`
	Commit string `json:"commit"`
}

// recorder records GET responses for one role.
type recorder struct {
	c     *Client
	got   map[string]Recording // by Key
	order []string
}

func (r *recorder) get(rawURL string) (Recording, error) {
	key, err := Key(rawURL)
	if err != nil {
		return Recording{}, err
	}
	if rec, ok := r.got[key]; ok {
		return rec, nil
	}
	status, body, err := r.c.Do(http.MethodGet, key, nil)
	if err != nil {
		return Recording{}, fmt.Errorf("GET %s: %w", key, err)
	}
	if !json.Valid(body) {
		return Recording{}, fmt.Errorf("GET %s: status %d, not JSON", key, status)
	}
	rec := Recording{Status: status, Body: json.RawMessage(body)}
	r.got[key] = rec
	r.order = append(r.order, key)
	return rec, nil
}

// getJSON records rawURL and decodes it into out when it answered 200.
func (r *recorder) getJSON(rawURL string, out any) (bool, error) {
	rec, err := r.get(rawURL)
	if err != nil || rec.Status != http.StatusOK {
		return false, err
	}
	return true, json.Unmarshal(rec.Body, out)
}

// variants lists the URLs the pages request for a route, beyond its bare
// path: the query strings they build and the IDs their lists link to.
// Paging cursors are followed to the end.
func (r *recorder) variants(path string) ([]string, error) {
	q := func(base string, kv ...string) string {
		v := url.Values{}
		for i := 0; i+1 < len(kv); i += 2 {
			if kv[i+1] != "" {
				v.Set(kv[i], kv[i+1])
			}
		}
		if len(v) == 0 {
			return base
		}
		return base + "?" + v.Encode()
	}
	switch path {
	case "/api/v1/pipelines", "/api/v1/pipelines/run", "/api/v1/pipelines/steps":
		var first struct{ Repositories []string }
		if ok, err := r.getJSON("/api/v1/pipelines", &first); !ok || err != nil {
			return nil, err
		}
		var urls []string
		for _, repo := range append([]string{""}, first.Repositories...) {
			for _, outcome := range []string{"", "failed"} {
				// Every page the list's "load more" reaches, and each run on them.
				for before := ""; ; {
					u := q("/api/v1/pipelines", "repository", repo, "outcome", outcome, "before", before)
					urls = append(urls, u)
					var page struct {
						Runs []struct {
							Repository string `json:"repository"`
							RunKey     string `json:"runKey"`
						}
						Next *string `json:"next"`
					}
					if ok, err := r.getJSON(u, &page); !ok || err != nil {
						return nil, err
					}
					for _, run := range page.Runs {
						urls = append(urls, q("/api/v1/pipelines/run", "repository", run.Repository, "key", run.RunKey))
					}
					if page.Next == nil {
						break
					}
					before = *page.Next
				}
			}
			if repo != "" {
				urls = append(urls, q("/api/v1/pipelines/steps", "repository", repo))
			}
		}
		return filterPrefix(urls, path), nil
	case "/api/v1/audit/log":
		var envs struct {
			Environments []struct{ Slug string }
		}
		if _, err := r.getJSON("/api/v1/environments", &envs); err != nil {
			return nil, err
		}
		var urls []string
		for _, env := range append([]string{""}, slugs(envs.Environments)...) {
			for before := ""; ; {
				u := q("/api/v1/audit/log", "limit", "50", "env", env, "before", before)
				urls = append(urls, u)
				var page struct{ Next *string }
				ok, err := r.getJSON(u, &page)
				if err != nil {
					return nil, err
				}
				if !ok || page.Next == nil {
					break
				}
				before = *page.Next
			}
		}
		return urls, nil
	case "/api/v1/template-blocks", "/api/v1/templates":
		return []string{path, path + "?hidden=1"}, nil
	case "/api/v1/template-blocks/{id}", "/api/v1/templates/{id}":
		list, field := strings.TrimSuffix(path, "/{id}"), "blocks"
		if list == "/api/v1/templates" {
			field = "templates"
		}
		var body map[string][]struct{ ID string }
		var urls []string
		for _, u := range []string{list, list + "?hidden=1"} {
			if ok, err := r.getJSON(u, &body); !ok || err != nil {
				continue
			}
			for _, item := range body[field] {
				urls = append(urls, list+"/"+url.PathEscape(item.ID))
			}
		}
		return urls, nil
	case "/api/v1/secrets":
		return []string{path, path + "?refresh=1"}, nil
	}
	if strings.Contains(path, "{") {
		return nil, fmt.Errorf("the recorder doesn't know where %s's IDs come from: add it to variants", path)
	}
	return []string{path}, nil
}

func slugs(envs []struct{ Slug string }) []string {
	out := make([]string, len(envs))
	for i, e := range envs {
		out[i] = e.Slug
	}
	return out
}

func filterPrefix(urls []string, path string) []string {
	var out []string
	for _, u := range urls {
		if strings.SplitN(u, "?", 2)[0] == path {
			out = append(out, u)
		}
	}
	return out
}

// Record requests every recorded route as each role and writes the
// responses under out: out/<role>/index.json maps each request's Key to a
// file in that directory. It fails when a route the demo records has no
// successful recording for any role, so a new page can't ship without data.
func Record(clients Clients, routes []server.DemoRoute, out string, manifest Manifest) (Manifest, error) {
	manifest.Roles, manifest.Routes, manifest.Counts = Roles, routes, map[string]int{}
	answered := map[string]bool{}
	for _, role := range Roles {
		rec := &recorder{c: clients[role], got: map[string]Recording{}}
		for _, rt := range routes {
			if rt.Mode != "record" {
				continue
			}
			urls, err := rec.variants(rt.Path)
			if err != nil {
				return manifest, fmt.Errorf("%s as %s: %w", rt.Pattern, role, err)
			}
			for _, u := range urls {
				got, err := rec.get(u)
				if err != nil {
					return manifest, fmt.Errorf("%s as %s: %w", rt.Pattern, role, err)
				}
				if got.Status == http.StatusOK {
					answered[rt.Pattern] = true
				}
			}
		}
		if err := writeRole(filepath.Join(out, role), rec); err != nil {
			return manifest, err
		}
		manifest.Counts[role] = len(rec.order)
	}
	var missing []string
	for _, rt := range routes {
		if rt.Mode == "record" && !answered[rt.Pattern] {
			missing = append(missing, rt.Pattern)
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		return manifest, fmt.Errorf("no role got a recording for: %s", strings.Join(missing, ", "))
	}
	raw, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return manifest, err
	}
	return manifest, os.WriteFile(filepath.Join(out, "manifest.json"), append(raw, '\n'), 0o644)
}

func writeRole(dir string, rec *recorder) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	index := map[string]string{}
	for i, key := range rec.order {
		name := fmt.Sprintf("%04d.json", i)
		raw, err := json.Marshal(rec.got[key])
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, name), raw, 0o644); err != nil {
			return err
		}
		index[key] = name
	}
	raw, err := json.MarshalIndent(index, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "index.json"), append(raw, '\n'), 0o644)
}
