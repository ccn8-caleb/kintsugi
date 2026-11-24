package server

// Environments: the list behind the toolbar filter, policy rule targets and
// template previews, plus how watched containers are assigned to one. Stored
// as one portal_settings document; slugs are immutable references, names and
// colours can change freely.

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"

	"github.com/ccn8-caleb/kintsugi/portal/internal/docker"
)

const (
	environmentsKey = "environments"
	// EnvLabel assigns a container to an environment, overriding Compose mappings.
	envLabel        = "kintsugi.env"
	maxEnvironments = 20
	// allEnvironments is the reserved "every environment" target on policy rules.
	allEnvironments = "all"
)

type Environment struct {
	Slug   string `json:"slug"`
	Name   string `json:"name"`
	Colour string `json:"colour"`
}

// EnvironmentSettings is the stored document. Order of Environments is display order.
type EnvironmentSettings struct {
	Environments []Environment `json:"environments"`
	// ComposeProjects maps a Docker Compose project name to an environment slug.
	ComposeProjects map[string]string `json:"composeProjects"`
	// HostDefault is the environment for watched containers with no label or mapping ("" = none).
	HostDefault string `json:"hostDefault"`
}

func defaultEnvironments() EnvironmentSettings {
	return EnvironmentSettings{
		Environments: []Environment{
			{Slug: "development", Name: "Development", Colour: "#4f9cf0"},
			{Slug: "staging", Name: "Staging", Colour: "#e4ba6a"},
			{Slug: "production", Name: "Production", Colour: "#e0626b"},
		},
		ComposeProjects: map[string]string{},
		// The portal's own Docker host has always been treated as development (audit scans).
		HostDefault: "development",
	}
}

var (
	slugPattern   = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,30}[a-z0-9])?$`)
	colourPattern = regexp.MustCompile(`^#[0-9a-f]{6}$`)
)

func (e EnvironmentSettings) has(slug string) bool {
	for _, env := range e.Environments {
		if env.Slug == slug {
			return true
		}
	}
	return false
}

func (e EnvironmentSettings) slugs() []string {
	out := make([]string, len(e.Environments))
	for i, env := range e.Environments {
		out[i] = env.Slug
	}
	return out
}

// normalize trims input and returns every problem found, so the form can show them all.
func (e *EnvironmentSettings) normalize() []string {
	var problems []string
	if len(e.Environments) == 0 {
		problems = append(problems, "keep at least one environment")
	}
	if len(e.Environments) > maxEnvironments {
		problems = append(problems, fmt.Sprintf("at most %d environments", maxEnvironments))
	}
	seen := map[string]bool{}
	for i := range e.Environments {
		env := &e.Environments[i]
		env.Slug = strings.TrimSpace(env.Slug)
		env.Name = strings.TrimSpace(env.Name)
		env.Colour = strings.ToLower(strings.TrimSpace(env.Colour))
		switch {
		case env.Slug == allEnvironments:
			problems = append(problems, `"all" is reserved for rules that apply everywhere`)
		case !slugPattern.MatchString(env.Slug):
			problems = append(problems, fmt.Sprintf("slug %q: use 1–32 lowercase letters, digits and inner hyphens", env.Slug))
		case seen[env.Slug]:
			problems = append(problems, fmt.Sprintf("slug %q is used twice", env.Slug))
		}
		seen[env.Slug] = true
		if env.Name == "" || len([]rune(env.Name)) > 40 {
			problems = append(problems, fmt.Sprintf("%s: the name needs 1–40 characters", env.Slug))
		}
		if !colourPattern.MatchString(env.Colour) {
			problems = append(problems, fmt.Sprintf("%s: the colour must look like #4f9cf0", env.Slug))
		}
	}
	clean := map[string]string{}
	for project, slug := range e.ComposeProjects {
		project = strings.TrimSpace(project)
		if project == "" || len(project) > 128 {
			problems = append(problems, "Compose project names need 1–128 characters")
			continue
		}
		if !seen[slug] {
			problems = append(problems, fmt.Sprintf("Compose project %q maps to unknown environment %q", project, slug))
		}
		clean[project] = slug
	}
	e.ComposeProjects = clean
	e.HostDefault = strings.TrimSpace(e.HostDefault)
	if e.HostDefault != "" && !seen[e.HostDefault] {
		problems = append(problems, fmt.Sprintf("host default %q is not an environment", e.HostDefault))
	}
	return problems
}

// environments loads the stored settings, or the defaults if never saved.
func (s *Server) environments(ctx context.Context) (EnvironmentSettings, error) {
	var e EnvironmentSettings
	found, err := s.store.Setting(ctx, environmentsKey, &e)
	if err != nil || !found {
		return defaultEnvironments(), err
	}
	if e.ComposeProjects == nil {
		e.ComposeProjects = map[string]string{}
	}
	return e, nil
}

// containerEnvironment resolves a watched container's environment:
// kintsugi.env label, then its Compose project's mapping, then the host default.
func (e EnvironmentSettings) containerEnvironment(c docker.WatchedContainer) string {
	return e.resolve(c.Labels, c.ComposeProject)
}

// resolve is containerEnvironment for any Docker workload (watched or not).
func (e EnvironmentSettings) resolve(labels map[string]string, composeProject string) string {
	if slug := labels[envLabel]; e.has(slug) {
		return slug
	}
	if slug, ok := e.ComposeProjects[composeProject]; ok && composeProject != "" {
		return slug
	}
	return e.HostDefault
}

// watch is docker.Watch with each container's environment filled in.
func (s *Server) watch(ctx context.Context) docker.WatchReport {
	report := s.docker.Watch(ctx)
	envs, err := s.environments(ctx)
	if err != nil {
		s.logger.Error("load environments", "error", err)
	}
	for i := range report.Containers {
		report.Containers[i].Environment = envs.containerEnvironment(report.Containers[i])
	}
	return report
}

func (s *Server) handleGetEnvironments(w http.ResponseWriter, r *http.Request) {
	e, err := s.environments(r.Context())
	if err != nil {
		s.serverError(w, "load environments", err)
		return
	}
	writeJSON(w, http.StatusOK, e)
}

func (s *Server) handleSetEnvironments(w http.ResponseWriter, r *http.Request) {
	var req struct {
		EnvironmentSettings
		// Reassign moves findings, snapshots and runs from a removed slug to a kept one.
		Reassign map[string]string `json:"reassign"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	next := req.EnvironmentSettings
	if p := next.normalize(); len(p) > 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "the environment settings are not valid", "problems": p})
		return
	}
	ctx := r.Context()
	current, err := s.environments(ctx)
	if err != nil {
		s.serverError(w, "load environments", err)
		return
	}

	var removed []string
	for _, slug := range current.slugs() {
		if !next.has(slug) {
			removed = append(removed, slug)
		}
	}
	for from, to := range req.Reassign {
		if next.has(from) || !current.has(from) || !next.has(to) {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("can only reassign a removed environment to a kept one (%s → %s)", from, to))
			return
		}
	}
	// Rules live in the repository, which the portal can't edit: they must be
	// changed (Settings → Policy Studio) before their environment can go.
	ruleUsers := map[string][]string{}
	for _, rule := range s.policyRules().Rules {
		for _, slug := range removed {
			if rule.Environment == slug {
				ruleUsers[slug] = append(ruleUsers[slug], rule.ID)
			}
		}
	}
	if len(ruleUsers) > 0 {
		writeJSON(w, http.StatusConflict, map[string]any{
			"error": "policy rules still target some removed environments; change them first",
			"rules": ruleUsers,
		})
		return
	}
	inUse := map[string]any{}
	for _, slug := range removed {
		if _, ok := req.Reassign[slug]; ok {
			continue
		}
		u, err := s.store.EnvironmentUsage(ctx, slug)
		if err != nil {
			s.serverError(w, "count environment usage", err)
			return
		}
		if u.Total() > 0 {
			inUse[slug] = u
		}
	}
	if len(inUse) > 0 {
		writeJSON(w, http.StatusConflict, map[string]any{
			"error": "some removed environments are still in use; choose where their data moves",
			"inUse": inUse,
		})
		return
	}

	actor := userFrom(r).Email
	if err := s.store.SaveSettingReassigning(ctx, environmentsKey, next, actor, req.Reassign); err != nil {
		s.serverError(w, "save environments", err)
		return
	}
	sort.Strings(removed)
	s.recordAudit(r, actor, "settings.environments", "portal", allEnvironments, map[string]any{
		"environments": next.slugs(), "removed": removed, "reassigned": req.Reassign,
		"composeProjects": len(next.ComposeProjects), "hostDefault": next.HostDefault,
	})
	writeJSON(w, http.StatusOK, next)
}
