package server

// Branding: the portal's display name and an optional sign-in message. Public
// (served with /api/v1/auth/config) because the login page shows both.

import (
	"context"
	"net/http"
	"strings"
	"unicode"
)

const (
	brandingKey       = "branding"
	defaultPortalName = "Kintsugi"
	maxNameRunes      = 32
	maxMessageRunes   = 500
)

type Branding struct {
	Name         string `json:"name"`
	LoginMessage string `json:"loginMessage"`
}

func (b *Branding) normalize() []string {
	b.Name = strings.TrimSpace(b.Name)
	b.LoginMessage = strings.TrimSpace(strings.ReplaceAll(b.LoginMessage, "\r\n", "\n"))
	var problems []string
	if n := len([]rune(b.Name)); n == 0 || n > maxNameRunes {
		problems = append(problems, "the portal name needs 1–32 characters")
	}
	if strings.IndexFunc(b.Name, unicode.IsControl) >= 0 {
		problems = append(problems, "the portal name can't contain line breaks or control characters")
	}
	if len([]rune(b.LoginMessage)) > maxMessageRunes {
		problems = append(problems, "the sign-in message is limited to 500 characters")
	}
	if strings.IndexFunc(b.LoginMessage, func(r rune) bool { return unicode.IsControl(r) && r != '\n' }) >= 0 {
		problems = append(problems, "the sign-in message can't contain control characters")
	}
	return problems
}

// branding loads the stored branding, or the defaults (errors are logged, not fatal:
// the login page must render regardless).
func (s *Server) branding(ctx context.Context) Branding {
	b := Branding{Name: defaultPortalName}
	if _, err := s.store.Setting(ctx, brandingKey, &b); err != nil {
		s.logger.Error("load branding", "error", err)
		return Branding{Name: defaultPortalName}
	}
	if b.Name == "" {
		b.Name = defaultPortalName
	}
	return b
}

func (s *Server) handleSetBranding(w http.ResponseWriter, r *http.Request) {
	var b Branding
	if err := decodeJSON(w, r, &b); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	if p := b.normalize(); len(p) > 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "the branding is not valid", "problems": p})
		return
	}
	actor := userFrom(r).Email
	if err := s.store.SetSetting(r.Context(), brandingKey, b, actor); err != nil {
		s.serverError(w, "save branding", err)
		return
	}
	s.recordAudit(r, actor, "settings.branding", "portal", allEnvironments,
		map[string]any{"name": b.Name, "loginMessageChars": len([]rune(b.LoginMessage))})
	writeJSON(w, http.StatusOK, b)
}
