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
	Version    string             `json:"version"` // Kintsugi's VERSION`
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
	case "/api/v1/github/repositories/{owner}/{repo}":
		var list struct {
			Repositories []struct {
				FullName string `json:"fullName"`
			}
		}
		if ok, err := r.getJSON("/api/v1/github/repositories", &list); !ok || err != nil {
			return nil, err
		}
		var urls []string
		for _, repo := range list.Repositories {
			urls = append(urls, "/api/v1/github/repositories/"+repo.FullName)
		}
		return urls, nil
	case "/api/v1/github/pull-requests":
		return []string{q(path, "state", "open", "limit", "500")}, nil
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

// CardsKey is the index key of a role's card pool: every summary card the
// Customize dialog offers, computed, so the demo can answer a layout change
// (PUT /api/v1/me/dashboard) with real values.
const CardsKey = "demo:dashboard-cards"

// cardPool sets the layout to every catalog card, a dialog's worth at a
// time, keeps what the server computed, and restores the default layout.
// Layout changes aren't audited, so this leaves no trace in the recordings.
func cardPool(c *Client) (Recording, error) {
	var dash struct {
		Catalog  []struct{ ID string }
		MaxCards int
	}
	if err := c.Expect(http.MethodGet, "/api/v1/dashboard", nil, http.StatusOK, &dash); err != nil {
		return Recording{}, err
	}
	if dash.MaxCards < 1 {
		return Recording{}, fmt.Errorf("dashboard: maxCards is %d", dash.MaxCards)
	}
	var cards []json.RawMessage
	for i := 0; i < len(dash.Catalog); i += dash.MaxCards {
		var ids []string
		for _, card := range dash.Catalog[i:min(i+dash.MaxCards, len(dash.Catalog))] {
			ids = append(ids, card.ID)
		}
		var got struct{ Cards []json.RawMessage }
		if err := c.Expect(http.MethodPut, "/api/v1/me/dashboard", map[string]any{"cards": ids}, http.StatusOK, &got); err != nil {
			return Recording{}, err
		}
		cards = append(cards, got.Cards...)
	}
	if err := c.Expect(http.MethodPut, "/api/v1/me/dashboard", map[string]any{"reset": true}, http.StatusOK, nil); err != nil {
		return Recording{}, err
	}
	body, err := json.Marshal(map[string]any{"cards": cards})
	return Recording{Status: http.StatusOK, Body: body}, err
}

// Computed is a POST the demo answers from a recording when the visitor's
// request matches one (demo.ts compares the request bodies).
type Computed struct {
	Method  string          `json:"method"`
	Path    string          `json:"path"`
	Request json.RawMessage `json:"request"`
	Recording
}

// RecordComputed records the computed routes for the inputs the demo's
// pages send unchanged: each template's preview with its example values (the
// Use page and the composer), and each policy rule's dry-run as the editor
// opens it. It writes out/computed.json.
func RecordComputed(c *Client, out string) error {
	var recs []Computed
	add := func(path string, req any) error {
		raw, err := json.Marshal(req)
		if err != nil {
			return err
		}
		status, body, err := c.Do(http.MethodPost, path, req)
		if err != nil {
			return fmt.Errorf("POST %s: %w", path, err)
		}
		if status != http.StatusOK || !json.Valid(body) {
			return fmt.Errorf("POST %s %s: status %d: %s", path, raw, status, body)
		}
		recs = append(recs, Computed{Method: http.MethodPost, Path: path, Request: raw, Recording: Recording{Status: status, Body: body}})
		return nil
	}
	var list struct {
		Templates []struct {
			ID               string          `json:"id"`
			ParametersSchema json.RawMessage `json:"parametersSchema"`
			Composition      json.RawMessage `json:"composition"`
			ExampleValues    json.RawMessage `json:"exampleValues"`
		} `json:"templates"`
	}
	if err := c.Expect(http.MethodGet, "/api/v1/templates?hidden=1", nil, http.StatusOK, &list); err != nil {
		return err
	}
	for _, t := range list.Templates {
		if err := add("/api/v1/templates/preview", map[string]any{"templateId": t.ID, "values": t.ExampleValues}); err != nil {
			return err
		}
		if err := add("/api/v1/templates/preview", map[string]any{"composition": t.Composition, "parametersSchema": t.ParametersSchema, "values": t.ExampleValues}); err != nil {
			return err
		}
	}
	if err := recordAddBlock(c, add); err != nil {
		return err
	}
	var policies struct {
		Rules []struct {
			Rule   map[string]any `json:"rule"`
			Change *struct {
				Definition map[string]any `json:"definition"`
			} `json:"change"`
		} `json:"rules"`
	}
	if err := c.Expect(http.MethodGet, "/api/v1/policies", nil, http.StatusOK, &policies); err != nil {
		return err
	}
	for _, e := range policies.Rules {
		def := e.Rule
		if e.Change != nil && e.Change.Definition != nil {
			def = e.Change.Definition
		}
		if def == nil {
			continue // a retirement: nothing to dry-run
		}
		delete(def, "revision")
		delete(def, "file")
		if err := add("/api/v1/policies/dry-run", map[string]any{"definition": def}); err != nil {
			return err
		}
	}
	raw, err := json.Marshal(recs)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(out, "computed.json"), append(raw, '\n'), 0o644)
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
		pool, err := cardPool(clients[role])
		if err != nil {
			return manifest, fmt.Errorf("dashboard cards as %s: %w", role, err)
		}
		rec.got[CardsKey] = pool
		rec.order = append(rec.order, CardsKey)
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

// recordAddBlock records adding each published block to a new file, and to each
// file of the seeded templates, with the settings the builder fills in itself
// (defaultBinding in ui/src/lib/frames.ts) and "Ask for it" for each one that's
// still required. Blocks a file can't take are left out.
func recordAddBlock(c *Client, add func(string, any) error) error {
	var blocks struct {
		Blocks []struct {
			ID, Format, Status string
			ParametersSchema   struct {
				Properties map[string]struct{ Default any }
				Required   []string
			}
		}
	}
	if err := c.Expect(http.MethodGet, "/api/v1/template-blocks", nil, http.StatusOK, &blocks); err != nil {
		return err
	}
	type file struct {
		Path   string          `json:"path"`
		Format string          `json:"format"`
		Text   string          `json:"text"`
		Frames json.RawMessage `json:"frames"`
	}
	type target struct {
		file   file
		inputs map[string]bool
	}
	var targets []target
	for _, format := range []string{"k8s-yaml", "gha-yaml", "yaml", "hcl"} {
		targets = append(targets, target{file{Format: format, Frames: json.RawMessage("[]")}, map[string]bool{"app": true}})
	}
	var list struct {
		Templates []struct {
			ParametersSchema struct{ Properties map[string]any }
			Composition      struct{ Files []file }
		}
	}
	if err := c.Expect(http.MethodGet, "/api/v1/templates", nil, http.StatusOK, &list); err != nil {
		return err
	}
	for _, t := range list.Templates {
		inputs := map[string]bool{}
		for name := range t.ParametersSchema.Properties {
			inputs[name] = true
		}
		for _, f := range t.Composition.Files {
			f.Path = ""
			targets = append(targets, target{f, inputs})
		}
	}
	for _, t := range targets {
		for _, b := range blocks.Blocks {
			if b.Status != "published" {
				continue
			}
			bind := map[string]string{}
			for name := range b.ParametersSchema.Properties {
				if t.inputs[name] {
					bind[name] = "{{% ." + name + " %}}"
				} else if name == "name" && t.inputs["app"] {
					bind[name] = "{{% .app %}}"
				}
			}
			for _, name := range b.ParametersSchema.Required {
				if bind[name] == "" && b.ParametersSchema.Properties[name].Default == nil {
					bind[name] = "{{% ." + name + " %}}"
				}
			}
			req := map[string]any{"file": t.file, "block": b.ID, "bind": bind}
			status, _, err := c.Do(http.MethodPost, "/api/v1/templates/add-block", req)
			if err != nil {
				return err
			}
			if status != http.StatusOK {
				continue
			}
			if err := add("/api/v1/templates/add-block", req); err != nil {
				return err
			}
		}
	}
	return nil
}
