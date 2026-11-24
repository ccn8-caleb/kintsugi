package server

// Deleting and hiding template and block versions (docs/design/policy-studio.md §6).
//
// Delete: a draft or in-review version (its author or an admin), or a
// published/deprecated version nothing refers to (admins). Hide: a published
// or deprecated version that generations or templates still refer to stays
// readable by id but leaves the library and pickers (admins).

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/ccn8-caleb/kintsugi/portal/internal/db"
)

// catalogMeta loads a version's lifecycle fields (404 when missing).
func (s *Server) catalogMeta(w http.ResponseWriter, r *http.Request, kind string) (db.CatalogMeta, bool) {
	var meta db.CatalogMeta
	var err error
	if kind == "block" {
		var b db.TemplateBlock
		b, err = s.store.GetTemplateBlock(r.Context(), r.PathValue("id"))
		meta = b.CatalogMeta
	} else {
		var t db.Template
		t, err = s.store.GetTemplate(r.Context(), r.PathValue("id"))
		meta = t.CatalogMeta
	}
	if err != nil {
		s.writeCatalogError(w, kind, err)
		return meta, false
	}
	return meta, true
}

func auditPrefix(kind string) string {
	if kind == "block" {
		return "template.block."
	}
	return "template."
}

func (s *Server) handleCatalogDelete(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		meta, ok := s.catalogMeta(w, r, kind)
		if !ok {
			return
		}
		user := userFrom(r)
		ctx := r.Context()
		switch meta.Status {
		case db.StatusDraft, db.StatusInReview:
			if user.Role != roleAdmin && !strings.EqualFold(user.Email, meta.CreatedBy) {
				writeError(w, http.StatusForbidden, "only its author or an admin can delete this version")
				return
			}
		default:
			if user.Role != roleAdmin {
				writeError(w, http.StatusForbidden, "only admins can delete published versions")
				return
			}
		}
		// Anything still referring to it (a generation, or a template pinning a
		// block) means hide instead: deleting would break history.
		usage, err := s.store.CatalogUsage(ctx, kind, meta.ID)
		if err != nil {
			s.serverError(w, "count catalog usage", err)
			return
		}
		if usage.InUse() {
			what := fmt.Sprintf("%d generation(s) were made from it", usage.Generations)
			if kind == "block" {
				what = fmt.Sprintf("%d template version(s) use it", usage.PinnedBy)
			}
			writeJSON(w, http.StatusConflict, map[string]any{
				"error": fmt.Sprintf("can't delete: %s. Hide it instead to remove it from the library.", what),
				"usage": usage,
			})
			return
		}
		if err := s.store.DeleteCatalogVersion(ctx, kind, meta.ID); err != nil {
			s.writeCatalogError(w, kind, err)
			return
		}
		s.recordAudit(r, user.Email, auditPrefix(kind)+"delete", meta.Slug, allEnvironments,
			map[string]any{"version": meta.Version, "status": meta.Status})
		writeJSON(w, http.StatusOK, map[string]any{"deleted": meta.ID})
	}
}

func (s *Server) handleCatalogHide(kind string, hidden bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := userFrom(r)
		meta, err := s.store.SetCatalogHidden(r.Context(), kind, r.PathValue("id"), hidden, user.Email)
		if errors.Is(err, db.ErrInvalidStatus) {
			writeError(w, http.StatusConflict, "only published or deprecated versions can be hidden; delete drafts instead")
			return
		}
		if err != nil {
			s.writeCatalogError(w, kind, err)
			return
		}
		action := "unhide"
		if hidden {
			action = "hide"
		}
		s.recordAudit(r, user.Email, auditPrefix(kind)+action, meta.Slug, allEnvironments, map[string]any{"version": meta.Version})
		writeJSON(w, http.StatusOK, meta)
	}
}

// listHidden: admins may ask lists to include hidden versions (?hidden=1).
func listHidden(r *http.Request) bool {
	return r.URL.Query().Get("hidden") == "1" && userFrom(r).Role == roleAdmin
}
