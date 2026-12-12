package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strings"

	"github.com/ccn8-caleb/kintsugi/portal/internal/audit"
	"github.com/ccn8-caleb/kintsugi/portal/internal/db"
	"github.com/ccn8-caleb/kintsugi/portal/internal/templates"
)

// ---- Starter blocks ------------------------------------------------------------

// SeedStarterBlocks loads the built-in blocks as published version 1 of each
// slug that doesn't exist yet. Existing slugs (including edited ones) are left alone.
func SeedStarterBlocks(ctx context.Context, store *db.Store, logger *slog.Logger) error {
	starters, err := templates.StarterBlocks()
	if err != nil {
		return fmt.Errorf("load starter blocks: %w", err)
	}
	added := 0
	for _, b := range starters {
		row, err := blockRow(b)
		if err != nil {
			return err
		}
		row.Status, row.CreatedBy = db.StatusPublished, "kintsugi (starter)"
		if _, err := store.CreateTemplateBlock(ctx, row); errors.Is(err, db.ErrSlugTaken) {
			continue
		} else if err != nil {
			return fmt.Errorf("seed %s: %w", b.Slug, err)
		}
		added++
	}
	if added > 0 {
		logger.Info("added starter template blocks", "count", added)
	}
	return nil
}

// ---- Conversions -----------------------------------------------------------------

// blockRow converts a validated catalog block into a database row.
func blockRow(b templates.CatalogBlock) (db.TemplateBlock, error) {
	placement, err := json.Marshal(b.Placement)
	if err != nil {
		return db.TemplateBlock{}, err
	}
	schema, err := json.Marshal(b.Params)
	if err != nil {
		return db.TemplateBlock{}, err
	}
	return db.TemplateBlock{
		CatalogMeta: db.CatalogMeta{Slug: b.Slug, Name: b.Name, Description: b.Description},
		Category:    b.Category, Format: string(b.Format), Body: b.Body,
		Placement: placement, Requires: b.Requires, ParametersSchema: schema,
	}, nil
}

// engineBlock converts a stored block version for the render engine.
func engineBlock(row db.TemplateBlock) (templates.Block, error) {
	b := templates.Block{ID: row.ID, Slug: row.Slug, Name: row.Name, Version: row.Version,
		Format: templates.Format(row.Format), Body: row.Body, Requires: row.Requires}
	if err := json.Unmarshal(row.Placement, &b.Placement); err != nil {
		return b, fmt.Errorf("block %s: placement: %w", row.Slug, err)
	}
	if err := json.Unmarshal(row.ParametersSchema, &b.Params); err != nil {
		return b, fmt.Errorf("block %s: parameters: %w", row.Slug, err)
	}
	return b, nil
}

// decodeStrict decodes raw JSON into dst, rejecting unknown fields (typos).
func decodeStrict(raw json.RawMessage, dst any) error {
	if len(raw) == 0 {
		raw = json.RawMessage("{}")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	return dec.Decode(dst)
}

// ---- Visibility --------------------------------------------------------------------

// canSeeUnpublished: operators and admins see drafts; viewers only published/deprecated versions.
func canSeeUnpublished(r *http.Request) bool {
	return roleRank[userFrom(r).Role] >= roleRank[roleOperator]
}

func visible(r *http.Request, status string) bool {
	return canSeeUnpublished(r) || status == db.StatusPublished || status == db.StatusDeprecated
}

// writeCatalogError maps store errors to responses.
func (s *Server) writeCatalogError(w http.ResponseWriter, what string, err error) {
	switch {
	case errors.Is(err, db.ErrNotFound):
		writeError(w, http.StatusNotFound, what+" not found")
	case errors.Is(err, db.ErrSlugTaken), errors.Is(err, db.ErrOpenVersion):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, db.ErrInvalidStatus):
		writeError(w, http.StatusConflict, "this action is not allowed in the "+what+"'s current status")
	default:
		s.serverError(w, what, err)
	}
}

// ---- Blocks ------------------------------------------------------------------------

type blockRequest struct {
	Slug             string              `json:"slug"`
	Name             string              `json:"name"`
	Description      string              `json:"description"`
	Category         string              `json:"category"`
	Format           templates.Format    `json:"format"`
	Body             string              `json:"body"`
	Placement        templates.Placement `json:"placement"`
	Requires         []string            `json:"requires"`
	ParametersSchema templates.Schema    `json:"parametersSchema"`
}

func (req blockRequest) catalogBlock() templates.CatalogBlock {
	return templates.CatalogBlock{
		Block: templates.Block{Slug: req.Slug, Name: req.Name, Format: req.Format, Body: req.Body,
			Placement: req.Placement, Requires: req.Requires, Params: req.ParametersSchema},
		Category: req.Category, Description: req.Description,
	}
}

// readBlockRequest decodes and validates a block; on failure it responds and returns false.
func readBlockRequest(w http.ResponseWriter, r *http.Request) (templates.CatalogBlock, bool) {
	var req blockRequest
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid block: "+err.Error())
		return templates.CatalogBlock{}, false
	}
	b := req.catalogBlock()
	if problems := templates.CheckBlock(b); len(problems) > 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "the block is not valid", "problems": problems})
		return templates.CatalogBlock{}, false
	}
	return b, true
}

func (s *Server) handleListBlocks(w http.ResponseWriter, r *http.Request) {
	rows, err := s.store.ListTemplateBlocks(r.Context())
	if err != nil {
		s.serverError(w, "list blocks", err)
		return
	}
	out := []db.TemplateBlock{}
	withHidden := listHidden(r)
	for _, b := range rows {
		if visible(r, b.Status) && (b.HiddenAt == nil || withHidden) {
			out = append(out, b)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"blocks": out})
}

func (s *Server) handleGetBlock(w http.ResponseWriter, r *http.Request) {
	b, err := s.store.GetTemplateBlock(r.Context(), r.PathValue("id"))
	if err == nil && !visible(r, b.Status) {
		err = db.ErrNotFound
	}
	if err != nil {
		s.writeCatalogError(w, "block", err)
		return
	}
	usage, err := s.store.CatalogUsage(r.Context(), "block", b.ID)
	if err != nil {
		s.serverError(w, "count block usage", err)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		db.TemplateBlock
		Usage db.CatalogUsage `json:"usage"`
	}{b, usage})
}

func (s *Server) handleCreateBlock(w http.ResponseWriter, r *http.Request) {
	b, ok := readBlockRequest(w, r)
	if !ok {
		return
	}
	row, err := blockRow(b)
	if err != nil {
		s.serverError(w, "encode block", err)
		return
	}
	row.Status, row.CreatedBy = db.StatusDraft, userFrom(r).Email
	created, err := s.store.CreateTemplateBlock(r.Context(), row)
	if err != nil {
		s.writeCatalogError(w, "block", err)
		return
	}
	s.recordAudit(r, userFrom(r).Email, "template.block.create", created.Slug, "all", map[string]any{"version": created.Version})
	writeJSON(w, http.StatusCreated, created)
}

func (s *Server) handleUpdateBlock(w http.ResponseWriter, r *http.Request) {
	b, ok := readBlockRequest(w, r)
	if !ok {
		return
	}
	row, err := blockRow(b)
	if err != nil {
		s.serverError(w, "encode block", err)
		return
	}
	row.ID = r.PathValue("id")
	existing, err := s.store.GetTemplateBlock(r.Context(), row.ID)
	if err != nil {
		s.writeCatalogError(w, "block", err)
		return
	}
	if existing.Slug != b.Slug {
		writeError(w, http.StatusBadRequest, "a block's slug can't be changed")
		return
	}
	updated, err := s.store.UpdateTemplateBlockDraft(r.Context(), row)
	if err != nil {
		s.writeCatalogError(w, "block", err)
		return
	}
	s.recordAudit(r, userFrom(r).Email, "template.block.update", updated.Slug, "all", map[string]any{"version": updated.Version})
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleNewBlockVersion(w http.ResponseWriter, r *http.Request) {
	created, err := s.store.NewTemplateBlockVersion(r.Context(), r.PathValue("id"), userFrom(r).Email)
	if err != nil {
		s.writeCatalogError(w, "block", err)
		return
	}
	s.recordAudit(r, userFrom(r).Email, "template.block.new_version", created.Slug, "all", map[string]any{"version": created.Version})
	writeJSON(w, http.StatusCreated, created)
}

// ---- Templates -----------------------------------------------------------------------

type templateRequest struct {
	Slug             string                `json:"slug"`
	Name             string                `json:"name"`
	Description      string                `json:"description"`
	ParametersSchema templates.Schema      `json:"parametersSchema"`
	Composition      templates.Composition `json:"composition"`
	ExampleValues    map[string]any        `json:"exampleValues"`
}

// readTemplateRequest decodes and structurally validates a template (schema,
// referenced blocks exist and are visible to the editor).
func (s *Server) readTemplateRequest(w http.ResponseWriter, r *http.Request) (db.Template, bool) {
	var req templateRequest
	r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid template: "+err.Error())
		return db.Template{}, false
	}
	var problems []string
	if !templateSlugOK(req.Slug) {
		problems = append(problems, "slug must be lowercase letters, digits and dashes (2–63 characters)")
	}
	if strings.TrimSpace(req.Name) == "" {
		problems = append(problems, "name is required")
	}
	problems = append(problems, templates.CheckSchema(req.ParametersSchema)...)
	if len(req.Composition.Files) > templates.MaxFiles {
		problems = append(problems, fmt.Sprintf("too many files (max %d)", templates.MaxFiles))
	}
	var ids []string
	for _, f := range req.Composition.Files {
		for _, msg := range templates.CheckFile(f) {
			problems = append(problems, f.Path+": "+msg)
		}
		for _, inst := range f.Blocks {
			ids = append(ids, inst.Block)
		}
	}
	found, err := s.store.GetTemplateBlocks(r.Context(), ids)
	if err != nil {
		s.serverError(w, "load blocks", err)
		return db.Template{}, false
	}
	for _, id := range ids {
		if _, ok := found[id]; !ok {
			problems = append(problems, fmt.Sprintf("block %q does not exist", id))
		}
	}
	if len(problems) > 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "the template is not valid", "problems": problems})
		return db.Template{}, false
	}
	schema, _ := json.Marshal(req.ParametersSchema)
	composition, _ := json.Marshal(req.Composition)
	if req.ExampleValues == nil {
		req.ExampleValues = map[string]any{}
	}
	examples, _ := json.Marshal(req.ExampleValues)
	return db.Template{
		CatalogMeta:      db.CatalogMeta{Slug: req.Slug, Name: req.Name, Description: req.Description, CreatedBy: userFrom(r).Email},
		ParametersSchema: schema, Composition: composition, ExampleValues: examples,
	}, true
}

var templateSlugPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{1,62}$`)

func templateSlugOK(slug string) bool { return templateSlugPattern.MatchString(slug) }

func (s *Server) handleListTemplates(w http.ResponseWriter, r *http.Request) {
	rows, err := s.store.ListTemplates(r.Context())
	if err != nil {
		s.serverError(w, "list templates", err)
		return
	}
	out := []db.Template{}
	withHidden := listHidden(r)
	for _, t := range rows {
		if visible(r, t.Status) && (t.HiddenAt == nil || withHidden) {
			out = append(out, t)
		}
	}
	if wantsText(r) {
		for i := range out {
			if _, err := s.convertToText(r.Context(), &out[i]); err != nil {
				s.serverError(w, "convert templates to text", err)
				return
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"templates": out})
}

func (s *Server) handleGetTemplate(w http.ResponseWriter, r *http.Request) {
	t, err := s.store.GetTemplate(r.Context(), r.PathValue("id"))
	if err == nil && !visible(r, t.Status) {
		err = db.ErrNotFound
	}
	if err != nil {
		s.writeCatalogError(w, "template", err)
		return
	}
	usage, err := s.store.CatalogUsage(r.Context(), "template", t.ID)
	if err != nil {
		s.serverError(w, "count template usage", err)
		return
	}
	problems := []templates.Problem{}
	if wantsText(r) {
		if problems, err = s.convertToText(r.Context(), &t); err != nil {
			s.serverError(w, "convert template to text", err)
			return
		}
	}
	writeJSON(w, http.StatusOK, struct {
		db.Template
		Usage db.CatalogUsage `json:"usage"`
		// Problems are blocks that couldn't be placed when converting to text.
		Problems []templates.Problem `json:"problems,omitempty"`
	}{t, usage, problems})
}

// wantsText: ?as=text asks for files as text with frames, as the template
// editor works on them, also for versions stored as a list of blocks. Stored
// versions aren't changed, so what a published one generates stays the same.
func wantsText(r *http.Request) bool { return r.URL.Query().Get("as") == "text" }

func (s *Server) convertToText(ctx context.Context, t *db.Template) ([]templates.Problem, error) {
	var comp templates.Composition
	if err := decodeStrict(t.Composition, &comp); err != nil {
		return nil, fmt.Errorf("stored composition of %s: %w", t.Slug, err)
	}
	blocks, _, err := s.blocksOf(ctx, comp, nil)
	if err != nil {
		return nil, err
	}
	converted, problems := templates.ToText(comp, blocks)
	t.Composition, err = json.Marshal(converted)
	return problems, err
}

// handleAddBlock adds a block's text to a file being edited, at the place the
// block names, and returns the file. Nothing is saved.
func (s *Server) handleAddBlock(w http.ResponseWriter, r *http.Request) {
	var req struct {
		File  templates.FileSpec `json:"file"`
		Block string             `json:"block"`
		Bind  map[string]string  `json:"bind"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request: "+err.Error())
		return
	}
	if problems := templates.CheckFile(req.File); len(problems) > 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "the file is not valid", "problems": problems})
		return
	}
	row, err := s.store.GetTemplateBlock(r.Context(), req.Block)
	if err != nil {
		s.writeCatalogError(w, "block", err)
		return
	}
	b, err := engineBlock(row)
	if err != nil {
		s.serverError(w, "decode block", err)
		return
	}
	file, added, err := templates.AddBlock(req.File, b, templates.Instance{Block: b.ID, Bind: req.Bind})
	var refused *templates.PlaceError
	if errors.As(err, &refused) {
		resp := map[string]any{"error": refused.Error()}
		if len(refused.Params) > 0 {
			resp["error"], resp["parameters"] = "some settings are not valid", refused.Params
		}
		writeJSON(w, http.StatusUnprocessableEntity, resp)
		return
	}
	if err != nil {
		s.serverError(w, "add block", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"file": file, "added": added})
}

func (s *Server) handleCreateTemplate(w http.ResponseWriter, r *http.Request) {
	t, ok := s.readTemplateRequest(w, r)
	if !ok {
		return
	}
	created, err := s.store.CreateTemplate(r.Context(), t)
	if err != nil {
		s.writeCatalogError(w, "template", err)
		return
	}
	s.recordAudit(r, userFrom(r).Email, "template.create", created.Slug, "all", map[string]any{"version": created.Version})
	writeJSON(w, http.StatusCreated, created)
}

func (s *Server) handleUpdateTemplate(w http.ResponseWriter, r *http.Request) {
	t, ok := s.readTemplateRequest(w, r)
	if !ok {
		return
	}
	t.ID = r.PathValue("id")
	existing, err := s.store.GetTemplate(r.Context(), t.ID)
	if err != nil {
		s.writeCatalogError(w, "template", err)
		return
	}
	if existing.Slug != t.Slug {
		writeError(w, http.StatusBadRequest, "a template's slug can't be changed")
		return
	}
	updated, err := s.store.UpdateTemplateDraft(r.Context(), t)
	if err != nil {
		s.writeCatalogError(w, "template", err)
		return
	}
	s.recordAudit(r, userFrom(r).Email, "template.update", updated.Slug, "all", map[string]any{"version": updated.Version})
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleNewTemplateVersion(w http.ResponseWriter, r *http.Request) {
	created, err := s.store.NewTemplateVersion(r.Context(), r.PathValue("id"), userFrom(r).Email)
	if err != nil {
		s.writeCatalogError(w, "template", err)
		return
	}
	s.recordAudit(r, userFrom(r).Email, "template.new_version", created.Slug, "all", map[string]any{"version": created.Version})
	writeJSON(w, http.StatusCreated, created)
}

// ---- Lifecycle ---------------------------------------------------------------------------

// transition handles submit / publish / request-changes / deprecate for a block or template.
func (s *Server) transition(kind, action string) http.HandlerFunc {
	type rule struct {
		from []string
		to   string
	}
	rules := map[string]rule{
		"submit":          {[]string{db.StatusDraft}, db.StatusInReview},
		"publish":         {[]string{db.StatusInReview}, db.StatusPublished},
		"request-changes": {[]string{db.StatusInReview}, db.StatusDraft},
		"deprecate":       {[]string{db.StatusPublished}, db.StatusDeprecated},
	}
	rl := rules[action]
	return func(w http.ResponseWriter, r *http.Request) {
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
		id := r.PathValue("id")
		if action == "publish" {
			if msg, err := s.publishProblems(r.Context(), kind, id); err != nil {
				s.writeCatalogError(w, kind, err)
				return
			} else if msg != "" {
				writeError(w, http.StatusConflict, msg)
				return
			}
		}
		meta, err := s.store.Transition(r.Context(), kind, id, rl.from, rl.to, userFrom(r).Email, req.Note)
		if err != nil {
			s.writeCatalogError(w, kind, err)
			return
		}
		action := "template." + strings.ReplaceAll(action, "-", "_")
		if kind == "block" {
			action = "template.block." + strings.TrimPrefix(action, "template.")
		}
		s.recordAudit(r, userFrom(r).Email, action, meta.Slug, "all", map[string]any{"version": meta.Version, "note": req.Note})
		writeJSON(w, http.StatusOK, meta)
	}
}

// publishProblems checks that a version can be published: blocks must be
// valid; templates must use only published blocks and render cleanly with
// their example values.
func (s *Server) publishProblems(ctx context.Context, kind, id string) (string, error) {
	if kind == "block" {
		row, err := s.store.GetTemplateBlock(ctx, id)
		if err != nil {
			return "", err
		}
		b, err := engineBlock(row)
		if err != nil {
			return err.Error(), nil
		}
		if problems := templates.CheckBlock(templates.CatalogBlock{Block: b, Category: row.Category}); len(problems) > 0 {
			return "the block is not valid: " + strings.Join(problems, "; "), nil
		}
		return "", nil
	}
	t, err := s.store.GetTemplate(ctx, id)
	if err != nil {
		return "", err
	}
	res, blocks, err := s.renderTemplate(ctx, t.Composition, t.ParametersSchema, t.ExampleValues)
	if err != nil {
		return "", err
	}
	for _, b := range blocks {
		if b.Status != db.StatusPublished && b.Status != db.StatusDeprecated {
			return fmt.Sprintf("block %q (version %d) is not published yet", b.Slug, b.Version), nil
		}
	}
	if !res.OK() {
		return "the template does not render with its example values: " + res.Problems[0].Message, nil
	}
	return "", nil
}

// ---- Preview ---------------------------------------------------------------------------------

// renderTemplate loads the referenced blocks and renders a composition.
func (s *Server) renderTemplate(ctx context.Context, compositionJSON, schemaJSON, valuesJSON json.RawMessage) (templates.Result, map[string]db.TemplateBlock, error) {
	var comp templates.Composition
	var schema templates.Schema
	values := map[string]any{}
	if err := decodeStrict(compositionJSON, &comp); err != nil {
		return templates.Result{}, nil, fmt.Errorf("stored composition: %w", err)
	}
	if err := decodeStrict(schemaJSON, &schema); err != nil {
		return templates.Result{}, nil, fmt.Errorf("stored parameters: %w", err)
	}
	if len(valuesJSON) > 0 {
		if err := json.Unmarshal(valuesJSON, &values); err != nil {
			return templates.Result{}, nil, fmt.Errorf("values: %w", err)
		}
	}
	return s.render(ctx, comp, schema, values)
}

func (s *Server) render(ctx context.Context, comp templates.Composition, schema templates.Schema, values map[string]any) (templates.Result, map[string]db.TemplateBlock, error) {
	return s.renderWith(ctx, comp, schema, values, nil)
}

// renderWith renders a composition; inline blocks (unsaved edits) take
// precedence over stored blocks with the same ID.
func (s *Server) renderWith(ctx context.Context, comp templates.Composition, schema templates.Schema, values map[string]any, inline map[string]templates.Block) (templates.Result, map[string]db.TemplateBlock, error) {
	blocks, rows, err := s.blocksOf(ctx, comp, inline)
	if err != nil {
		return templates.Result{}, nil, err
	}
	return templates.Render(comp, blocks, schema, values), rows, nil
}

// blocksOf loads the blocks a composition refers to.
func (s *Server) blocksOf(ctx context.Context, comp templates.Composition, inline map[string]templates.Block) (map[string]templates.Block, map[string]db.TemplateBlock, error) {
	var ids []string
	for _, f := range comp.Files {
		for _, inst := range f.Blocks {
			if _, ok := inline[inst.Block]; !ok && uuidPattern.MatchString(inst.Block) {
				ids = append(ids, inst.Block)
			}
		}
	}
	rows, err := s.store.GetTemplateBlocks(ctx, ids)
	if err != nil {
		return nil, nil, err
	}
	blocks := map[string]templates.Block{}
	for id, row := range rows {
		b, err := engineBlock(row)
		if err != nil {
			return nil, nil, err
		}
		blocks[id] = b
	}
	for id, b := range inline {
		blocks[id] = b
	}
	return blocks, rows, nil
}

// handlePreview renders a template (by ID, for anyone who can see it) or an
// unsaved composition (operators, while editing), and checks the output
// against the policy rules.
func (s *Server) handlePreview(w http.ResponseWriter, r *http.Request) {
	var req struct {
		TemplateID       string                 `json:"templateId"`
		Composition      *templates.Composition `json:"composition"`
		ParametersSchema templates.Schema       `json:"parametersSchema"`
		Values           map[string]any         `json:"values"`
		// InlineBlocks are unsaved block definitions (keyed by a temporary ID
		// the composition refers to), so the block editor can preview edits.
		InlineBlocks map[string]blockRequest `json:"inlineBlocks"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid preview request: "+err.Error())
		return
	}

	var res templates.Result
	var err error
	switch {
	case req.TemplateID != "":
		t, getErr := s.store.GetTemplate(r.Context(), req.TemplateID)
		if getErr == nil && !visible(r, t.Status) {
			getErr = db.ErrNotFound
		}
		if getErr != nil {
			s.writeCatalogError(w, "template", getErr)
			return
		}
		values, _ := json.Marshal(req.Values)
		res, _, err = s.renderTemplate(r.Context(), t.Composition, t.ParametersSchema, values)
	case req.Composition != nil:
		if !canSeeUnpublished(r) {
			writeError(w, http.StatusForbidden, "only operators can preview unsaved templates")
			return
		}
		inline := map[string]templates.Block{}
		for id, b := range req.InlineBlocks {
			cb := b.catalogBlock()
			if problems := templates.CheckBlock(cb); len(problems) > 0 {
				writeJSON(w, http.StatusOK, map[string]any{"files": []any{}, "values": map[string]any{},
					"problems": []templates.Problem{{Instance: -1, Block: b.Slug, Message: strings.Join(problems, "; ")}}})
				return
			}
			cb.Block.ID = id
			inline[id] = cb.Block
		}
		res, _, err = s.renderWith(r.Context(), *req.Composition, req.ParametersSchema, req.Values, inline)
	default:
		writeError(w, http.StatusBadRequest, "templateId or composition is required")
		return
	}
	if err != nil {
		s.serverError(w, "render template", err)
		return
	}

	resp := map[string]any{"files": res.Files, "problems": res.Problems, "values": res.Values}
	if res.OK() {
		policy, err := s.policyCheck(r.Context(), res)
		if err != nil {
			s.serverError(w, "load policy rules", err)
			return
		}
		resp["policy"] = policy
	}
	writeJSON(w, http.StatusOK, resp)
}

// policyCheck runs the audit policy rules over rendered files, as the UI shows
// them next to a preview or generation.
func (s *Server) policyCheck(ctx context.Context, res templates.Result) (map[string]any, error) {
	rules := s.policyRules().Rules
	// Check by format: generated files can have any path.
	k8s, tf := map[string]string{}, map[string]string{}
	for _, f := range res.Files {
		switch f.Format {
		case templates.FormatK8sYAML:
			k8s[f.Path] = f.Content
		case templates.FormatHCL:
			tf[f.Path] = f.Content
		}
	}
	envs, err := s.environments(ctx)
	if err != nil {
		return nil, err
	}
	report := audit.ScanFiles(ctx, k8s, tf, previewEnvironment(res.Values, envs), rules)
	return map[string]any{"exitCode": report.ExitCode, "findings": report.Findings, "warnings": report.Warnings}, nil
}

// previewEnvironment picks which environment's rules apply: a template
// parameter named "env" if it names a configured environment, else the first one.
func previewEnvironment(values map[string]any, envs EnvironmentSettings) string {
	if env, ok := values["env"].(string); ok && envs.has(env) {
		return env
	}
	if len(envs.Environments) > 0 {
		return envs.Environments[0].Slug
	}
	return "development"
}

// handleRenderBlock renders one block with the given values, for inserting
// it into a file in an editor (VSCode extension). It also says where the
// block normally goes, so the editor can tell the user.
func (s *Server) handleRenderBlock(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Values map[string]any `json:"values"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	row, err := s.store.GetTemplateBlock(r.Context(), r.PathValue("id"))
	if err == nil && !visible(r, row.Status) {
		err = db.ErrNotFound
	}
	if err != nil {
		s.writeCatalogError(w, "block", err)
		return
	}
	b, err := engineBlock(row)
	if err != nil {
		s.serverError(w, "decode block", err)
		return
	}
	text, values, problems, err := templates.RenderBlock(b, req.Values)
	if len(problems) > 0 {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": "some parameters are not valid", "parameters": problems})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": "the block did not render: " + err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"text": text, "values": values, "format": b.Format, "placement": b.Placement})
}
