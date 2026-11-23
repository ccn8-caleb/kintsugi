package db

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/ccn8-caleb/kintsugi/portal/internal/auth"
)

var (
	// ErrTokenInvalid covers unknown, used and expired generation tokens alike,
	// so a caller can't tell which.
	ErrTokenInvalid = errors.New("this link is invalid, already used or expired; generate the files again in the portal")
	// ErrContentsExpired means the generation record exists but its file
	// contents have been deleted; regenerate to get them back.
	ErrContentsExpired = errors.New("the generated files have expired; use Generate again")
)

// GeneratedFile is one entry of a generation's permanent manifest.
type GeneratedFile struct {
	Path   string `json:"path"`
	Format string `json:"format"`
	SHA256 string `json:"sha256"`
	Size   int    `json:"size"`
}

// FileContent is a generated file's text, kept until contents_expires_at.
type FileContent struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

// Generation is one "Generate" of a published template version (migration 011).
type Generation struct {
	ID                string          `json:"id"`
	TemplateID        string          `json:"templateId"`
	TemplateSlug      string          `json:"templateSlug"`
	TemplateName      string          `json:"templateName"`
	TemplateVersion   int             `json:"templateVersion"`
	Parameters        json.RawMessage `json:"parameters"`
	Files             []GeneratedFile `json:"files"`
	ContentsAvailable bool            `json:"contentsAvailable"`
	ContentsExpiresAt time.Time       `json:"contentsExpiresAt"`
	CreatedBy         string          `json:"createdBy"`
	CreatedAt         time.Time       `json:"createdAt"`
	FetchedAt         *time.Time      `json:"fetchedAt,omitempty"`
	AppliedAt         *time.Time      `json:"appliedAt,omitempty"`
	AppliedSummary    json.RawMessage `json:"appliedSummary,omitempty"`
	RegeneratedFrom   *string         `json:"regeneratedFrom,omitempty"`
}

// NewGeneration is what CreateGeneration stores.
type NewGeneration struct {
	TemplateID      string
	Parameters      json.RawMessage
	Files           []GeneratedFile
	Contents        []FileContent
	CreatedBy       string
	RegeneratedFrom *string
}

// generationColumns selects a Generation from "g" (template_generations) joined to "t" (templates).
const generationColumns = `g.id, g.template_id, t.slug, t.name, t.version, g.parameters, g.files,
	g.contents IS NOT NULL, g.contents_expires_at, g.created_by, g.created_at,
	g.fetched_at, g.applied_at, g.applied_summary, g.regenerated_from`

func scanGeneration(row pgx.Row, extra ...any) (Generation, error) {
	var g Generation
	var files, summary []byte
	dest := append([]any{&g.ID, &g.TemplateID, &g.TemplateSlug, &g.TemplateName, &g.TemplateVersion,
		&g.Parameters, &files, &g.ContentsAvailable, &g.ContentsExpiresAt, &g.CreatedBy, &g.CreatedAt,
		&g.FetchedAt, &g.AppliedAt, &summary, &g.RegeneratedFrom}, extra...)
	if err := row.Scan(dest...); err != nil {
		return Generation{}, err
	}
	if err := json.Unmarshal(files, &g.Files); err != nil {
		return Generation{}, err
	}
	if len(summary) > 0 {
		g.AppliedSummary = summary
	}
	return g, nil
}

// CreateGeneration stores a generation and returns it with the raw one-time
// token (shown once, stored hashed). The token can fetch the files within
// tokenTTL; the contents are deleted after contentsTTL.
func (s *Store) CreateGeneration(ctx context.Context, n NewGeneration, tokenTTL, contentsTTL time.Duration) (Generation, string, error) {
	files, err := json.Marshal(n.Files)
	if err != nil {
		return Generation{}, "", err
	}
	contents, err := json.Marshal(n.Contents)
	if err != nil {
		return Generation{}, "", err
	}
	raw := auth.RandomToken()
	g, err := scanGeneration(s.pool.QueryRow(ctx, `
		WITH g AS (
			INSERT INTO template_generations (template_id, parameters, files, contents, contents_expires_at,
				created_by, token_hash, token_expires_at, regenerated_from)
			VALUES ($1, $2, $3, $4, NOW() + make_interval(secs => $5), $6, $7, NOW() + make_interval(secs => $8), $9)
			RETURNING *
		)
		SELECT `+generationColumns+` FROM g JOIN templates t ON t.id = g.template_id`,
		n.TemplateID, n.Parameters, files, contents, contentsTTL.Seconds(),
		n.CreatedBy, auth.HashToken(raw), tokenTTL.Seconds(), n.RegeneratedFrom))
	if err != nil {
		return Generation{}, "", err
	}
	return g, raw, nil
}

// GetGeneration returns a generation's record (without file contents).
func (s *Store) GetGeneration(ctx context.Context, id string) (Generation, error) {
	g, err := scanGeneration(s.pool.QueryRow(ctx, `
		SELECT `+generationColumns+` FROM template_generations g JOIN templates t ON t.id = g.template_id
		WHERE g.id = $1`, id))
	return g, notFound(err)
}

// ListGenerations returns the newest generations, of one user or (createdBy
// "") of everyone.
func (s *Store) ListGenerations(ctx context.Context, createdBy string, limit int) ([]Generation, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT `+generationColumns+` FROM template_generations g JOIN templates t ON t.id = g.template_id
		WHERE $1 = '' OR g.created_by = $1
		ORDER BY g.created_at DESC LIMIT $2`, createdBy, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Generation{}
	for rows.Next() {
		g, err := scanGeneration(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// GetGenerationContents returns the file contents, or ErrContentsExpired.
func (s *Store) GetGenerationContents(ctx context.Context, id string) ([]FileContent, error) {
	var raw []byte
	err := s.pool.QueryRow(ctx, `SELECT contents FROM template_generations WHERE id = $1`, id).Scan(&raw)
	if err != nil {
		return nil, notFound(err)
	}
	if raw == nil {
		return nil, ErrContentsExpired
	}
	var out []FileContent
	return out, json.Unmarshal(raw, &out)
}

// FetchGenerationByToken hands the files to the VSCode extension, once: the
// token must match, be unexpired and unused, and the contents still exist.
// Check and update are one statement, so two concurrent fetches can't both succeed.
func (s *Store) FetchGenerationByToken(ctx context.Context, id, rawToken string) (Generation, []FileContent, error) {
	var contents []byte
	g, err := scanGeneration(s.pool.QueryRow(ctx, `
		WITH g AS (
			UPDATE template_generations SET fetched_at = NOW()
			WHERE id = $1 AND token_hash = $2 AND fetched_at IS NULL
				AND token_expires_at > NOW() AND contents IS NOT NULL
			RETURNING *
		)
		SELECT `+generationColumns+`, g.contents FROM g JOIN templates t ON t.id = g.template_id`,
		id, auth.HashToken(rawToken)), &contents)
	if errors.Is(err, pgx.ErrNoRows) {
		return Generation{}, nil, ErrTokenInvalid
	}
	if err != nil {
		return Generation{}, nil, err
	}
	var files []FileContent
	return g, files, json.Unmarshal(contents, &files)
}

// RecordGenerationApplied stores what the extension wrote. It needs the same
// token, after a fetch and before the contents expire, and clears the token.
func (s *Store) RecordGenerationApplied(ctx context.Context, id, rawToken string, summary json.RawMessage) (Generation, error) {
	g, err := scanGeneration(s.pool.QueryRow(ctx, `
		WITH g AS (
			UPDATE template_generations
			SET applied_at = NOW(), applied_summary = $3, token_hash = NULL
			WHERE id = $1 AND token_hash = $2 AND fetched_at IS NOT NULL AND applied_at IS NULL
				AND contents_expires_at > NOW()
			RETURNING *
		)
		SELECT `+generationColumns+` FROM g JOIN templates t ON t.id = g.template_id`,
		id, auth.HashToken(rawToken), summary))
	if errors.Is(err, pgx.ErrNoRows) {
		return Generation{}, ErrTokenInvalid
	}
	return g, err
}

// ExpireGenerationContents deletes file contents (and any unused token) past
// their expiry. The records themselves are kept.
func (s *Store) ExpireGenerationContents(ctx context.Context) (int64, error) {
	tag, err := s.pool.Exec(ctx, `
		UPDATE template_generations SET contents = NULL, token_hash = NULL
		WHERE contents IS NOT NULL AND contents_expires_at <= NOW()`)
	return tag.RowsAffected(), err
}
