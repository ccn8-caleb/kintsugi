package server

// Policy Studio: rules come from the repository (.kintsugi/policies); changes
// to them are drafted and reviewed here, then landed in a checkout through the
// VSCode bridge (see docs/design/policy-studio.md).

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/ccn8-caleb/kintsugi/portal/internal/audit"
	"github.com/ccn8-caleb/kintsugi/portal/internal/db"
	"github.com/ccn8-caleb/kintsugi/portal/internal/templates"
)

const maxDryRunFindings = 200

// policyEntry is one rule as the Studio shows it: its repository version
// and/or an open change.
type policyEntry struct {
	ID     string           `json:"id"`
	Rule   *audit.Rule      `json:"rule,omitempty"`   // repository version (nil: not in the repo)
	Change *db.PolicyChange `json:"change,omitempty"` // open change, if any
	// State: active | draft | in_review | approved (not in the repo yet).
	State string `json:"state"`
	// Stale: the repository file changed since the change was based on it.
	Stale bool `json:"stale"`
	// ProposedRevision is the revision the file will have once the change lands.
	ProposedRevision string `json:"proposedRevision,omitempty"`
}

// changeRule decodes and validates a change's definition.
func (s *Server) changeRule(ctx context.Context, raw []byte) (audit.Rule, []string) {
	var r audit.Rule
	if err := json.Unmarshal(raw, &r); err != nil {
		return r, []string{"definition is not a valid rule: " + err.Error()}
	}
	r.Revision, r.File = "", ""
	if r.Require == nil {
		r.Require = []audit.Requirement{}
	}
	problems := r.Validate()
	if r.Environment != "all" && r.Environment != "" {
		if envs, err := s.environments(ctx); err == nil && !envs.has(r.Environment) {
			problems = append(problems, fmt.Sprintf("environment %q is not defined in Settings → Environments", r.Environment))
		}
	}
	return r, problems
}

// definitionFromYAML parses a rule file (as edited in VSCode) into the JSON
// definition the change endpoints store, using the same strict parser as scans.
func definitionFromYAML(path, raw string) (json.RawMessage, []string) {
	name := path[strings.LastIndex(path, "/")+1:]
	rule, problems := audit.ParseRule(name, []byte(raw))
	if len(problems) > 0 {
		return nil, problems
	}
	rule.Revision, rule.File = "", ""
	def, _ := json.Marshal(rule)
	return def, nil
}

// proposedRevision is the revision of the file a change would write.
func proposedRevision(c db.PolicyChange) string {
	if c.Action == "delete" {
		return ""
	}
	var r audit.Rule
	if json.Unmarshal(c.Definition, &r) != nil {
		return ""
	}
	raw, err := audit.MarshalRule(r)
	if err != nil {
		return ""
	}
	return audit.RevisionOf(raw)
}

func (s *Server) handleListPolicies(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	loaded := s.policyRules()
	changes, err := s.store.ListPolicyChanges(ctx)
	if err != nil {
		s.serverError(w, "list policy changes", err)
		return
	}
	repo := map[string]*audit.Rule{}
	for i := range loaded.Rules {
		repo[loaded.Rules[i].ID] = &loaded.Rules[i]
	}
	entries := map[string]*policyEntry{}
	for id, rule := range repo {
		entries[id] = &policyEntry{ID: id, Rule: rule, State: "active"}
	}
	recent := []db.PolicyChange{}
	for i := range changes {
		c := changes[i]
		proposed := proposedRevision(c)
		current := ""
		if rule := repo[c.RuleID]; rule != nil {
			current = rule.Revision
		}
		// An approved change whose result is now in the repository has landed.
		if c.Status == db.ChangeApproved && current == proposed {
			if landed, err := s.store.TransitionPolicyChange(ctx, c.ID, []string{db.ChangeApproved}, db.ChangeLanded, "repository", "", false); err == nil {
				c = landed
			}
		}
		if c.Status == db.ChangeLanded || c.Status == db.ChangeWithdrawn {
			recent = append(recent, c)
			continue
		}
		e := entries[c.RuleID]
		if e == nil {
			e = &policyEntry{ID: c.RuleID}
			entries[c.RuleID] = e
		}
		e.Change = &c
		e.State = c.Status
		e.Stale = c.BaseRevision != current
		e.ProposedRevision = proposed
	}
	list := make([]policyEntry, 0, len(entries))
	for _, e := range entries {
		list = append(list, *e)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].ID < list[j].ID })
	writeJSON(w, http.StatusOK, map[string]any{
		"rules": list, "problems": loaded.Problems, "found": loaded.Found, "recent": recent, "dir": audit.PoliciesDir,
	})
}

// canEditChange: the change's author or an admin.
func canEditChange(u *db.User, c db.PolicyChange) bool {
	return u.Role == roleAdmin || strings.EqualFold(u.Email, c.CreatedBy)
}

func (s *Server) repoRevision(id string) (string, *audit.Rule) {
	for _, r := range s.policyRules().Rules {
		if r.ID == id {
			rule := r
			return r.Revision, &rule
		}
	}
	return "", nil
}

func (s *Server) handleCreatePolicyChange(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Action     string          `json:"action"`
		RuleID     string          `json:"ruleId"`
		Definition json.RawMessage `json:"definition"`
		// Or the rule file itself (from an editor): path + yaml.
		Path string `json:"path"`
		YAML string `json:"yaml"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	if req.YAML != "" {
		def, problems := definitionFromYAML(req.Path, req.YAML)
		if len(problems) > 0 {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "the rule file is not valid", "problems": problems})
			return
		}
		req.Definition = def
	}
	var def []byte
	switch req.Action {
	case "upsert":
		rule, problems := s.changeRule(r.Context(), req.Definition)
		if len(problems) > 0 {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "the rule is not valid", "problems": problems})
			return
		}
		req.RuleID = rule.ID
		def, _ = json.Marshal(rule)
	case "delete":
		if _, rule := s.repoRevision(req.RuleID); rule == nil {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("rule %q is not in the repository", req.RuleID))
			return
		}
	default:
		writeError(w, http.StatusBadRequest, "action must be upsert or delete")
		return
	}
	base, _ := s.repoRevision(req.RuleID)
	user := userFrom(r)
	c, err := s.store.CreatePolicyChange(r.Context(), req.RuleID, req.Action, def, base, user.Email)
	if errors.Is(err, db.ErrOpenChangeExists) {
		writeError(w, http.StatusConflict, fmt.Sprintf("rule %q already has a change in progress: continue that one", req.RuleID))
		return
	}
	if err != nil {
		s.serverError(w, "create policy change", err)
		return
	}
	s.recordAudit(r, user.Email, "policy.change.create", req.RuleID, allEnvironments, map[string]any{"change": c.ID, "action": c.Action})
	writeJSON(w, http.StatusCreated, c)
}

// loadChange fetches a change, writing 404 if it does not exist.
func (s *Server) loadChange(w http.ResponseWriter, r *http.Request) (db.PolicyChange, bool) {
	c, err := s.store.PolicyChange(r.Context(), r.PathValue("id"))
	if errors.Is(err, pgx.ErrNoRows) || (err != nil && strings.Contains(err.Error(), "invalid input syntax")) {
		writeError(w, http.StatusNotFound, "no such policy change")
		return c, false
	}
	if err != nil {
		s.serverError(w, "load policy change", err)
		return c, false
	}
	return c, true
}

func (s *Server) handleUpdatePolicyChange(w http.ResponseWriter, r *http.Request) {
	c, ok := s.loadChange(w, r)
	if !ok {
		return
	}
	user := userFrom(r)
	if !canEditChange(user, c) {
		writeError(w, http.StatusForbidden, "only its author or an admin can edit this change")
		return
	}
	var req struct {
		Definition json.RawMessage `json:"definition"`
		Path       string          `json:"path"`
		YAML       string          `json:"yaml"`
		// Rebase bases the change on the repository's current version of the rule.
		Rebase bool `json:"rebase"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	if req.YAML != "" {
		def, problems := definitionFromYAML(req.Path, req.YAML)
		if len(problems) > 0 {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "the rule file is not valid", "problems": problems})
			return
		}
		req.Definition = def
	}
	def := []byte(c.Definition)
	if c.Action == "upsert" && len(req.Definition) > 0 {
		rule, problems := s.changeRule(r.Context(), req.Definition)
		if len(problems) > 0 {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "the rule is not valid", "problems": problems})
			return
		}
		if rule.ID != c.RuleID {
			writeError(w, http.StatusBadRequest, "a change can't rename its rule: withdraw it and start a new one")
			return
		}
		def, _ = json.Marshal(rule)
	}
	base := c.BaseRevision
	if req.Rebase {
		base, _ = s.repoRevision(c.RuleID)
	}
	updated, err := s.store.UpdatePolicyChangeDraft(r.Context(), c.ID, def, base)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusConflict, "only drafts can be edited")
		return
	}
	if err != nil {
		s.serverError(w, "update policy change", err)
		return
	}
	s.recordAudit(r, user.Email, "policy.change.update", c.RuleID, allEnvironments, map[string]any{"change": c.ID, "rebased": req.Rebase})
	writeJSON(w, http.StatusOK, updated)
}

// policyTransition handles submit, withdraw, approve and request-changes.
func (s *Server) policyTransition(action string) http.HandlerFunc {
	type step struct {
		from   []string
		to     string
		review bool // admin review: records reviewer and note
	}
	steps := map[string]step{
		"submit":          {[]string{db.ChangeDraft}, db.ChangeInReview, false},
		"withdraw":        {db.OpenChangeStatuses, db.ChangeWithdrawn, false},
		"approve":         {[]string{db.ChangeInReview}, db.ChangeApproved, true},
		"request-changes": {[]string{db.ChangeInReview}, db.ChangeDraft, true},
	}
	st := steps[action]
	return func(w http.ResponseWriter, r *http.Request) {
		c, ok := s.loadChange(w, r)
		if !ok {
			return
		}
		user := userFrom(r)
		if !st.review && !canEditChange(user, c) {
			writeError(w, http.StatusForbidden, "only its author or an admin can do this")
			return
		}
		var req struct {
			Note string `json:"note"`
		}
		if r.ContentLength != 0 {
			if err := decodeJSON(w, r, &req); err != nil {
				writeError(w, http.StatusBadRequest, "invalid JSON payload")
				return
			}
		}
		if action == "request-changes" && strings.TrimSpace(req.Note) == "" {
			writeError(w, http.StatusBadRequest, "say what needs to change (note)")
			return
		}
		if action == "approve" {
			if current, _ := s.repoRevision(c.RuleID); current != c.BaseRevision {
				writeError(w, http.StatusConflict, "the rule changed in the repository since this change was drafted: rebase it on the current version first")
				return
			}
		}
		updated, err := s.store.TransitionPolicyChange(r.Context(), c.ID, st.from, st.to, user.Email, req.Note, st.review)
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusConflict, fmt.Sprintf("can't %s a change that is %s", strings.ReplaceAll(action, "-", " "), strings.ReplaceAll(c.Status, "_", " ")))
			return
		}
		if err != nil {
			s.serverError(w, "update policy change", err)
			return
		}
		s.recordAudit(r, user.Email, "policy.change."+strings.ReplaceAll(action, "-", "_"), c.RuleID, allEnvironments,
			map[string]any{"change": c.ID, "note": req.Note})
		writeJSON(w, http.StatusOK, updated)
	}
}

// dryRunResult summarises one rule's evaluation for the Studio.
type dryRunResult struct {
	Counts   map[string]int          `json:"counts"`
	Findings []db.PolicyFindingInput `json:"findings"` // non-passing, capped
	Summary  string                  `json:"summary"`
	Warnings []string                `json:"warnings"`
	all      []db.PolicyFindingInput
}

func (s *Server) evaluateRule(r *http.Request, rule audit.Rule, env string) dryRunResult {
	rule.Enabled = true // preview a disabled rule as if it were on
	report := audit.RunScan(r.Context(), audit.Options{
		RepoRoot: s.cfg.RepoRoot, Environment: env, Rules: []audit.Rule{rule},
		Containers: s.docker.List, ComposeProjects: s.cfg.AuditComposeProjects, Source: "dry-run",
	})
	res := dryRunResult{Counts: map[string]int{}, Findings: []db.PolicyFindingInput{}, Summary: report.OutputTail, Warnings: report.Warnings, all: report.Findings}
	for _, f := range report.Findings {
		res.Counts[f.Status]++
		if f.Status != audit.StatusPass && len(res.Findings) < maxDryRunFindings {
			res.Findings = append(res.Findings, f)
		}
	}
	return res
}

// handlePolicyDryRun evaluates a proposed rule against the repository and
// containers without recording anything, next to the repository's version.
func (s *Server) handlePolicyDryRun(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Definition json.RawMessage `json:"definition"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	rule, problems := s.changeRule(r.Context(), req.Definition)
	if len(problems) > 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "the rule is not valid", "problems": problems})
		return
	}
	env := rule.Environment
	if env == allEnvironments {
		envs, _ := s.environments(r.Context())
		if env = envs.HostDefault; env == "" {
			env = "development"
		}
	}
	proposed := s.evaluateRule(r, rule, env)
	yml, _ := audit.MarshalRule(rule)
	// yaml is exactly what landing writes to .kintsugi/policies/<id>.yaml.
	out := map[string]any{"environment": env, "proposed": proposed, "yaml": string(yml)}
	if _, current := s.repoRevision(rule.ID); current != nil {
		cur := s.evaluateRule(r, *current, env)
		out["current"] = cur
		was := map[string]string{}
		for _, f := range cur.all {
			was[f.ResourceName] = f.Status
		}
		newlyFailing, fixed := []string{}, []string{}
		now := map[string]bool{}
		for _, f := range proposed.all {
			now[f.ResourceName] = true
			before, seen := was[f.ResourceName]
			switch {
			case f.Status != audit.StatusPass && (!seen || before == audit.StatusPass):
				newlyFailing = append(newlyFailing, f.ResourceName)
			case f.Status == audit.StatusPass && seen && before != audit.StatusPass:
				fixed = append(fixed, f.ResourceName)
			}
		}
		for name, before := range was {
			if !now[name] && before != audit.StatusPass {
				fixed = append(fixed, name) // no longer matched by the rule
			}
		}
		sort.Strings(fixed)
		out["newlyFailing"], out["fixed"] = newlyFailing, fixed
	}
	writeJSON(w, http.StatusOK, out)
}

// handlePolicyChangeLand prepares an approved change for the VSCode bridge:
// the rule's YAML (or its deletion) as a one-file generation. The link it
// returns writes the file into the user's checkout; they commit it. The change
// closes itself once the repository the portal scans contains the result.
func (s *Server) handlePolicyChangeLand(w http.ResponseWriter, r *http.Request) {
	c, ok := s.loadChange(w, r)
	if !ok {
		return
	}
	if c.Status != db.ChangeApproved {
		writeError(w, http.StatusConflict, "only approved changes can be landed")
		return
	}
	path := audit.PoliciesDir + "/" + c.RuleID + ".yaml"
	file := db.GeneratedFile{Path: path, Format: "yaml"}
	content := ""
	if c.Action == "delete" {
		file.Delete = true
	} else {
		var rule audit.Rule
		if err := json.Unmarshal(c.Definition, &rule); err != nil {
			s.serverError(w, "decode policy change", err)
			return
		}
		raw, err := audit.MarshalRule(rule)
		if err != nil {
			s.serverError(w, "render policy rule", err)
			return
		}
		content = string(raw)
	}
	sum := sha256.Sum256([]byte(content))
	file.SHA256, file.Size = hex.EncodeToString(sum[:]), len(content)
	user := userFrom(r)
	g, token, err := s.store.CreateGeneration(r.Context(), db.NewGeneration{
		PolicyChangeID: c.ID,
		Files:          []db.GeneratedFile{file},
		Contents:       []db.FileContent{{Path: path, Content: content}},
		CreatedBy:      user.Email,
	}, generationTokenTTL, generationContentsTTL)
	if err != nil {
		s.serverError(w, "create policy generation", err)
		return
	}
	s.recordAudit(r, user.Email, "policy.change.land", c.RuleID, allEnvironments, map[string]any{"change": c.ID, "generation": g.ID})
	writeJSON(w, http.StatusCreated, map[string]any{
		"generation":     g,
		"applyLink":      fmt.Sprintf("%s?generation=%s&token=%s", extensionApplyURI, g.ID, token),
		"tokenExpiresAt": time.Now().Add(generationTokenTTL),
		"path":           path,
		"content":        content,
		"delete":         file.Delete,
	})
}

const maxCheckBytes = 2 << 20

// handlePolicyCheck evaluates one file (as edited, unsaved changes included)
// against the repository's rules, for editors to show findings in place.
// Kubernetes YAML and Terraform are checked; other files get no findings.
func (s *Server) handlePolicyCheck(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxCheckBytes)
	var req struct {
		Path        string `json:"path"`
		Content     string `json:"content"`
		Environment string `json:"environment"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload (files up to 2 MiB)")
		return
	}
	if err := templates.CheckPath(req.Path); err != nil {
		writeError(w, http.StatusBadRequest, "path "+err.Error())
		return
	}
	env := req.Environment
	if env == "" || env == allEnvironments {
		envs, _ := s.environments(r.Context())
		if env = envs.HostDefault; env == "" {
			env = "development"
		}
	}
	k8s, tf := map[string]string{}, map[string]string{}
	switch {
	case strings.HasPrefix(req.Path, audit.PoliciesDir+"/"):
		// Rule files are checked by their schema, not by the rules.
	case strings.HasSuffix(req.Path, ".tf"):
		tf[req.Path] = req.Content
	case strings.HasSuffix(req.Path, ".yaml") || strings.HasSuffix(req.Path, ".yml"):
		k8s[req.Path] = req.Content
	}
	loaded := s.policyRules()
	report := audit.ScanFiles(r.Context(), k8s, tf, env, loaded.Rules)
	failing := []db.PolicyFindingInput{}
	for _, f := range report.Findings {
		if f.Status != audit.StatusPass {
			failing = append(failing, f)
		}
	}
	severity := map[string]string{}
	for _, rule := range loaded.Rules {
		severity[rule.ID] = rule.Severity
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"environment": env, "checked": len(report.Findings) > 0 || len(k8s)+len(tf) > 0,
		"findings": failing, "passed": len(report.Findings) - len(failing),
		"warnings": report.Warnings, "ruleProblems": loaded.Problems, "severity": severity,
	})
}
