package server

// Template generations (docs/design/template-builder.md §6): render a
// published template version with parameter values, store the result, and
// hand it to the VSCode extension (one-time token) or a .zip download.

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/ccn8-caleb/kintsugi/portal/internal/db"
	"github.com/ccn8-caleb/kintsugi/portal/internal/templates"
)

const (
	// generationTokenTTL is how long the "Open in VSCode" link can fetch the files.
	generationTokenTTL = 10 * time.Minute
	// generationContentsTTL is how long file contents are kept (the record stays).
	generationContentsTTL = 24 * time.Hour
	// extensionApplyURI is handled by tools/vscode-bridge (publisher.name).
	extensionApplyURI  = "vscode://concatn8.kintsugi-bridge/apply"
	maxGenerationsList = 50
)

// generationResponse is returned by generate and regenerate.
type generationResponse struct {
	Generation db.Generation `json:"generation"`
	// ApplyLink opens the extension; it carries the one-time token, so it is
	// shown once and never stored.
	ApplyLink      string         `json:"applyLink"`
	TokenExpiresAt time.Time      `json:"tokenExpiresAt"`
	ZipURL         string         `json:"zipUrl"`
	Policy         map[string]any `json:"policy"`
	// Regenerate only: whether the files match the original byte for byte,
	// and which paths differ if not.
	Identical   *bool    `json:"identical,omitempty"`
	Differences []string `json:"differences,omitempty"`
}

// handleGenerate renders a published template with the given values.
func (s *Server) handleGenerate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Values map[string]any `json:"values"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	t, err := s.store.GetTemplate(r.Context(), r.PathValue("id"))
	if err == nil && !visible(r, t.Status) {
		err = db.ErrNotFound
	}
	if err != nil {
		s.writeCatalogError(w, "template", err)
		return
	}
	switch t.Status {
	case db.StatusPublished:
	case db.StatusDeprecated:
		writeError(w, http.StatusConflict, "this template version is deprecated; use its newest version")
		return
	default:
		writeError(w, http.StatusConflict, "only published templates can generate files; use the preview while editing")
		return
	}
	values, err := json.Marshal(req.Values)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid values")
		return
	}
	resp, ok := s.generate(w, r, t, values, nil)
	if ok {
		writeJSON(w, http.StatusCreated, resp)
	}
}

// generate renders t with values, stores the generation and writes the audit
// entry. On failure it writes the response and returns false.
func (s *Server) generate(w http.ResponseWriter, r *http.Request, t db.Template, values json.RawMessage, from *string) (generationResponse, bool) {
	user := userFrom(r)
	res, _, err := s.renderTemplate(r.Context(), t.Composition, t.ParametersSchema, values)
	if err != nil {
		s.serverError(w, "render template", err)
		return generationResponse{}, false
	}
	if !res.OK() {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{
			"error":    "these values don't produce valid files; check the highlighted fields",
			"problems": res.Problems,
		})
		return generationResponse{}, false
	}
	params, err := json.Marshal(res.Values)
	if err != nil {
		s.serverError(w, "encode parameters", err)
		return generationResponse{}, false
	}
	manifest, contents := splitFiles(res.Files)
	gen, token, err := s.store.CreateGeneration(r.Context(), db.NewGeneration{
		TemplateID: t.ID, Parameters: params, Files: manifest, Contents: contents,
		CreatedBy: user.Email, RegeneratedFrom: from,
	}, generationTokenTTL, generationContentsTTL)
	if err != nil {
		s.serverError(w, "store generation", err)
		return generationResponse{}, false
	}
	policy, err := s.policyCheck(r.Context(), res)
	if err != nil {
		s.serverError(w, "load policy rules", err)
		return generationResponse{}, false
	}

	meta := map[string]any{"generation": gen.ID, "template": t.ID, "files": len(manifest)}
	if from != nil {
		meta["regeneratedFrom"] = *from
	}
	envs, _ := s.environments(r.Context()) // defaults on error; this only labels the audit entry
	s.recordAudit(r, user.Email, "template.generate", fmt.Sprintf("%s@v%d", t.Slug, t.Version), previewEnvironment(res.Values, envs), meta)

	return generationResponse{
		Generation:     gen,
		ApplyLink:      extensionApplyURI + "?" + url.Values{"generation": {gen.ID}, "token": {token}}.Encode(),
		TokenExpiresAt: time.Now().Add(generationTokenTTL).UTC(),
		ZipURL:         "/api/v1/generations/" + gen.ID + "/zip",
		Policy:         policy,
	}, true
}

// splitFiles separates rendered files into the permanent manifest and the
// expiring contents.
func splitFiles(files []templates.File) ([]db.GeneratedFile, []db.FileContent) {
	manifest := make([]db.GeneratedFile, len(files))
	contents := make([]db.FileContent, len(files))
	for i, f := range files {
		sum := sha256.Sum256([]byte(f.Content))
		manifest[i] = db.GeneratedFile{Path: f.Path, Format: string(f.Format), SHA256: hex.EncodeToString(sum[:]), Size: len(f.Content)}
		contents[i] = db.FileContent{Path: f.Path, Content: f.Content}
	}
	return manifest, contents
}

// canSeeGeneration: generations are visible to the user who made them and to admins.
func canSeeGeneration(r *http.Request, g db.Generation) bool {
	u := userFrom(r)
	return strings.EqualFold(u.Email, g.CreatedBy) || u.Role == roleAdmin
}

// loadGeneration fetches a generation the caller may see, or writes 404.
func (s *Server) loadGeneration(w http.ResponseWriter, r *http.Request) (db.Generation, bool) {
	id := r.PathValue("id")
	if !uuidPattern.MatchString(id) {
		writeError(w, http.StatusNotFound, "generation not found")
		return db.Generation{}, false
	}
	g, err := s.store.GetGeneration(r.Context(), id)
	if err == nil && !canSeeGeneration(r, g) {
		err = db.ErrNotFound // don't reveal other people's generations
	}
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "generation not found")
		return db.Generation{}, false
	}
	if err != nil {
		s.serverError(w, "load generation", err)
		return db.Generation{}, false
	}
	return g, true
}

// handleListGenerations lists the caller's generations; admins can add ?all=1.
func (s *Server) handleListGenerations(w http.ResponseWriter, r *http.Request) {
	user := userFrom(r)
	createdBy := user.Email
	if r.URL.Query().Get("all") == "1" && user.Role == roleAdmin {
		createdBy = ""
	}
	list, err := s.store.ListGenerations(r.Context(), createdBy, maxGenerationsList)
	if err != nil {
		s.serverError(w, "list generations", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"generations": list})
}

func (s *Server) handleGetGeneration(w http.ResponseWriter, r *http.Request) {
	if g, ok := s.loadGeneration(w, r); ok {
		writeJSON(w, http.StatusOK, g)
	}
}

// handleGenerationZip downloads the files as a .zip while their contents exist.
func (s *Server) handleGenerationZip(w http.ResponseWriter, r *http.Request) {
	g, ok := s.loadGeneration(w, r)
	if !ok {
		return
	}
	contents, err := s.store.GetGenerationContents(r.Context(), g.ID)
	if errors.Is(err, db.ErrContentsExpired) {
		writeError(w, http.StatusGone, err.Error())
		return
	}
	if err != nil {
		s.serverError(w, "load generation contents", err)
		return
	}
	data, err := zipFiles(contents, g.CreatedAt)
	if err != nil {
		s.serverError(w, "build zip", err)
		return
	}
	user := userFrom(r)
	s.recordAudit(r, user.Email, "template.download", fmt.Sprintf("%s@v%d", g.TemplateSlug, g.TemplateVersion), "all",
		map[string]any{"generation": g.ID, "files": len(contents)})
	name := fmt.Sprintf("%s-v%d-%s.zip", g.TemplateSlug, g.TemplateVersion, g.ID[:8])
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name))
	_, _ = w.Write(data)
}

// zipFiles packs files at their repository paths (re-checked, as the
// extension does) with a fixed timestamp, so the same files give the same zip.
func zipFiles(files []db.FileContent, modified time.Time) ([]byte, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range files {
		if err := templates.CheckPath(f.Path); err != nil {
			return nil, fmt.Errorf("path %w", err)
		}
		fw, err := zw.CreateHeader(&zip.FileHeader{Name: f.Path, Method: zip.Deflate, Modified: modified.UTC()})
		if err != nil {
			return nil, err
		}
		if _, err := fw.Write([]byte(f.Content)); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// handleRegenerate renders an earlier generation's template version again with
// its stored parameters, as a new generation, and reports whether the files
// are identical to the original.
func (s *Server) handleRegenerate(w http.ResponseWriter, r *http.Request) {
	orig, ok := s.loadGeneration(w, r)
	if !ok {
		return
	}
	if orig.Kind != "template" || orig.TemplateID == nil {
		writeError(w, http.StatusBadRequest, "only template generations can be generated again")
		return
	}
	// The exact version used before, even if it has since been deprecated.
	t, err := s.store.GetTemplate(r.Context(), *orig.TemplateID)
	if err != nil {
		s.serverError(w, "load template", err)
		return
	}
	resp, ok := s.generate(w, r, t, orig.Parameters, &orig.ID)
	if !ok {
		return
	}
	diff := compareManifests(orig.Files, resp.Generation.Files)
	identical := len(diff) == 0
	resp.Identical, resp.Differences = &identical, diff
	writeJSON(w, http.StatusCreated, resp)
}

// compareManifests lists paths that were added, removed or changed.
func compareManifests(before, after []db.GeneratedFile) []string {
	old := map[string]string{}
	for _, f := range before {
		old[f.Path] = f.SHA256
	}
	var diff []string
	for _, f := range after {
		if sum, ok := old[f.Path]; !ok || sum != f.SHA256 {
			diff = append(diff, f.Path)
		}
		delete(old, f.Path)
	}
	for p := range old {
		diff = append(diff, p)
	}
	slices.Sort(diff)
	return diff
}

// ---------- VSCode extension (one-time token instead of a session) ----------

// bearerToken returns the token from "Authorization: Bearer <token>".
func bearerToken(r *http.Request) string {
	token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	return strings.TrimSpace(token)
}

// handleFetchGenerationFiles hands the files to the extension, once.
func (s *Server) handleFetchGenerationFiles(w http.ResponseWriter, r *http.Request) {
	ip := s.clientIP(r)
	if wait := s.genTokens.retryAfter(ip); wait > 0 {
		writeTooManyAttempts(w, wait)
		return
	}
	id, token := r.PathValue("id"), bearerToken(r)
	if token == "" || !uuidPattern.MatchString(id) {
		s.genTokens.fail(ip)
		writeError(w, http.StatusUnauthorized, db.ErrTokenInvalid.Error())
		return
	}
	g, contents, err := s.store.FetchGenerationByToken(r.Context(), id, token)
	if errors.Is(err, db.ErrTokenInvalid) {
		s.genTokens.fail(ip)
		writeError(w, http.StatusUnauthorized, err.Error())
		return
	}
	if err != nil {
		s.serverError(w, "fetch generation", err)
		return
	}
	type file struct {
		db.GeneratedFile
		Content string `json:"content"`
	}
	byPath := map[string]string{}
	for _, c := range contents {
		byPath[c.Path] = c.Content
	}
	files := make([]file, len(g.Files))
	for i, f := range g.Files {
		files[i] = file{GeneratedFile: f, Content: byPath[f.Path]}
	}
	writeJSON(w, http.StatusOK, map[string]any{"generation": g, "files": files})
}

// handleGenerationApplied records what the extension wrote (and skipped).
func (s *Server) handleGenerationApplied(w http.ResponseWriter, r *http.Request) {
	ip := s.clientIP(r)
	if wait := s.genTokens.retryAfter(ip); wait > 0 {
		writeTooManyAttempts(w, wait)
		return
	}
	var req struct {
		Written []string `json:"written"`
		Skipped []string `json:"skipped"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	id, token := r.PathValue("id"), bearerToken(r)
	if token == "" || !uuidPattern.MatchString(id) {
		s.genTokens.fail(ip)
		writeError(w, http.StatusUnauthorized, db.ErrTokenInvalid.Error())
		return
	}
	g, err := s.store.GetGeneration(r.Context(), id)
	if err != nil && !errors.Is(err, db.ErrNotFound) {
		s.serverError(w, "load generation", err)
		return
	}
	if err == nil {
		if msg := checkAppliedPaths(g.Files, req.Written, req.Skipped); msg != "" {
			writeError(w, http.StatusBadRequest, msg)
			return
		}
	}
	summary, _ := json.Marshal(map[string][]string{"written": nonNil(req.Written), "skipped": nonNil(req.Skipped)})
	g, err = s.store.RecordGenerationApplied(r.Context(), id, token, summary)
	if errors.Is(err, db.ErrTokenInvalid) {
		s.genTokens.fail(ip)
		writeError(w, http.StatusUnauthorized, err.Error())
		return
	}
	if err != nil {
		s.serverError(w, "record generation applied", err)
		return
	}
	if g.Kind == "policy" {
		s.recordAudit(r, g.CreatedBy, "policy.change.applied", g.TemplateSlug, "all",
			map[string]any{"generation": g.ID, "change": g.PolicyChangeID, "written": len(req.Written), "skipped": len(req.Skipped), "via": "vscode"})
	} else {
		s.recordAudit(r, g.CreatedBy, "template.applied", fmt.Sprintf("%s@v%d", g.TemplateSlug, g.TemplateVersion), "all",
			map[string]any{"generation": g.ID, "written": len(req.Written), "skipped": len(req.Skipped), "via": "vscode"})
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "recorded"})
}

// checkAppliedPaths makes sure the report only names generated files, once each.
func checkAppliedPaths(manifest []db.GeneratedFile, written, skipped []string) string {
	known := map[string]bool{}
	for _, f := range manifest {
		known[f.Path] = true
	}
	seen := map[string]bool{}
	for _, p := range append(slices.Clone(written), skipped...) {
		if !known[p] {
			return fmt.Sprintf("%q is not one of the generated files", p)
		}
		if seen[p] {
			return fmt.Sprintf("%q is listed twice", p)
		}
		seen[p] = true
	}
	return ""
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// expireGenerations deletes file contents past their expiry (maintenance loop).
func (s *Server) expireGenerations(ctx context.Context) {
	if n, err := s.store.ExpireGenerationContents(ctx); err != nil {
		s.logger.Error("failed to expire generation contents", "error", err)
	} else if n > 0 {
		s.logger.Info("expired generated file contents", "generations", n)
	}
}
