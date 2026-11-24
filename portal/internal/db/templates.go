package db

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// Lifecycle states shared by blocks and templates.
const (
	StatusDraft      = "draft"
	StatusInReview   = "in_review"
	StatusPublished  = "published"
	StatusDeprecated = "deprecated"
)

var (
	ErrSlugTaken     = errors.New("a block or template with this slug already exists")
	ErrOpenVersion   = errors.New("an unpublished version already exists; edit that one instead")
	ErrInvalidStatus = errors.New("not allowed in the current status")
)

// CatalogMeta are the lifecycle fields of a block or template version.
type CatalogMeta struct {
	ID          string     `json:"id"`
	Slug        string     `json:"slug"`
	Version     int        `json:"version"`
	Name        string     `json:"name"`
	Description string     `json:"description"`
	Status      string     `json:"status"`
	ReviewNote  *string    `json:"reviewNote,omitempty"`
	CreatedBy   string     `json:"createdBy"`
	ReviewedBy  *string    `json:"reviewedBy,omitempty"`
	PublishedAt *time.Time `json:"publishedAt,omitempty"`
	CreatedAt   time.Time  `json:"createdAt"`
	UpdatedAt   time.Time  `json:"updatedAt"`
	// HiddenAt: left out of the library and pickers, still readable by id.
	HiddenAt *time.Time `json:"hiddenAt,omitempty"`
}

// TemplateBlock is one version of a block. Schema and placement are kept as
// raw JSON here; the templates package interprets them.
type TemplateBlock struct {
	CatalogMeta
	Category         string          `json:"category"`
	Format           string          `json:"format"`
	Body             string          `json:"body"`
	Placement        json.RawMessage `json:"placement"`
	Requires         []string        `json:"requires"`
	ParametersSchema json.RawMessage `json:"parametersSchema"`
}

// Template is one version of a template.
type Template struct {
	CatalogMeta
	ParametersSchema json.RawMessage `json:"parametersSchema"`
	Composition      json.RawMessage `json:"composition"`
	ExampleValues    json.RawMessage `json:"exampleValues"`
}

// catalogTable is one of the two versioned catalog tables. Table and column
// names below are constants, never user input.
type catalogTable struct {
	name, columns string
}

var (
	blocksTable = catalogTable{"template_blocks", `id, slug, version, name, COALESCE(description, ''), status, review_note, created_by,
		reviewed_by, published_at, created_at, updated_at, hidden_at, category, format, body, placement, requires, parameters_schema`}
	templatesTable = catalogTable{"templates", `id, slug, version, name, description, status, review_note, created_by,
		reviewed_by, published_at, created_at, updated_at, hidden_at, parameters_schema, composition, example_values`}
)

func scanMeta(m *CatalogMeta) []any {
	return []any{&m.ID, &m.Slug, &m.Version, &m.Name, &m.Description, &m.Status, &m.ReviewNote, &m.CreatedBy,
		&m.ReviewedBy, &m.PublishedAt, &m.CreatedAt, &m.UpdatedAt, &m.HiddenAt}
}

func scanBlock(row pgx.Row) (TemplateBlock, error) {
	var b TemplateBlock
	err := row.Scan(append(scanMeta(&b.CatalogMeta), &b.Category, &b.Format, &b.Body, &b.Placement, &b.Requires, &b.ParametersSchema)...)
	return b, err
}

func scanTemplate(row pgx.Row) (Template, error) {
	var t Template
	err := row.Scan(append(scanMeta(&t.CatalogMeta), &t.ParametersSchema, &t.Composition, &t.ExampleValues)...)
	return t, err
}

// ---- Blocks ---------------------------------------------------------------

// ListTemplateBlocks returns every block version, newest version first per slug.
func (s *Store) ListTemplateBlocks(ctx context.Context) ([]TemplateBlock, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+blocksTable.columns+` FROM template_blocks ORDER BY slug, version DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TemplateBlock{}
	for rows.Next() {
		b, err := scanBlock(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

func (s *Store) GetTemplateBlock(ctx context.Context, id string) (TemplateBlock, error) {
	b, err := scanBlock(s.pool.QueryRow(ctx, `SELECT `+blocksTable.columns+` FROM template_blocks WHERE id = $1`, id))
	return b, notFound(err)
}

// GetTemplateBlocks loads the given block versions, keyed by ID (missing IDs are absent).
func (s *Store) GetTemplateBlocks(ctx context.Context, ids []string) (map[string]TemplateBlock, error) {
	out := map[string]TemplateBlock{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := s.pool.Query(ctx, `SELECT `+blocksTable.columns+` FROM template_blocks WHERE id::text = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		b, err := scanBlock(rows)
		if err != nil {
			return nil, err
		}
		out[b.ID] = b
	}
	return out, rows.Err()
}

// CreateTemplateBlock inserts version 1 of a new slug with the given status
// (draft for user-created blocks, published for built-in starter blocks).
func (s *Store) CreateTemplateBlock(ctx context.Context, b TemplateBlock) (TemplateBlock, error) {
	created, err := scanBlock(s.pool.QueryRow(ctx, `
		INSERT INTO template_blocks (slug, version, name, description, status, created_by, category, format, body, placement, requires,
		                             parameters_schema, published_at)
		SELECT $1, 1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, CASE WHEN $4 = 'published' THEN NOW() END
		WHERE NOT EXISTS (SELECT 1 FROM template_blocks WHERE slug = $1)
		RETURNING `+blocksTable.columns,
		b.Slug, b.Name, b.Description, b.Status, b.CreatedBy, b.Category, b.Format, b.Body, b.Placement, nonNilStrings(b.Requires),
		b.ParametersSchema))
	if errors.Is(err, pgx.ErrNoRows) || isUniqueViolation(err) {
		return TemplateBlock{}, ErrSlugTaken
	}
	return created, err
}

// UpdateTemplateBlockDraft replaces the editable fields of a draft.
func (s *Store) UpdateTemplateBlockDraft(ctx context.Context, b TemplateBlock) (TemplateBlock, error) {
	updated, err := scanBlock(s.pool.QueryRow(ctx, `
		UPDATE template_blocks
		SET name = $2, description = $3, category = $4, format = $5, body = $6, placement = $7, requires = $8,
		    parameters_schema = $9, updated_at = NOW()
		WHERE id = $1 AND status = 'draft'
		RETURNING `+blocksTable.columns,
		b.ID, b.Name, b.Description, b.Category, b.Format, b.Body, b.Placement, nonNilStrings(b.Requires), b.ParametersSchema))
	return updated, s.draftUpdateError(ctx, blocksTable, b.ID, err)
}

// NewTemplateBlockVersion copies a published or deprecated version into a new draft.
func (s *Store) NewTemplateBlockVersion(ctx context.Context, fromID, actor string) (TemplateBlock, error) {
	created, err := scanBlock(s.pool.QueryRow(ctx, `
		INSERT INTO template_blocks (slug, version, name, description, status, created_by, category, format, body, placement, requires, parameters_schema)
		SELECT slug, (SELECT MAX(version) + 1 FROM template_blocks m WHERE m.slug = b.slug), name, description, 'draft', $2,
		       category, format, body, placement, requires, parameters_schema
		FROM template_blocks b WHERE id = $1 AND status IN ('published', 'deprecated')
		RETURNING `+blocksTable.columns, fromID, actor))
	return created, s.newVersionError(ctx, blocksTable, fromID, err)
}

// ---- Templates --------------------------------------------------------------

func (s *Store) ListTemplates(ctx context.Context) ([]Template, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+templatesTable.columns+` FROM templates ORDER BY slug, version DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Template{}
	for rows.Next() {
		t, err := scanTemplate(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Store) GetTemplate(ctx context.Context, id string) (Template, error) {
	t, err := scanTemplate(s.pool.QueryRow(ctx, `SELECT `+templatesTable.columns+` FROM templates WHERE id = $1`, id))
	return t, notFound(err)
}

func (s *Store) CreateTemplate(ctx context.Context, t Template) (Template, error) {
	created, err := scanTemplate(s.pool.QueryRow(ctx, `
		INSERT INTO templates (slug, version, name, description, status, created_by, parameters_schema, composition, example_values)
		SELECT $1, 1, $2, $3, 'draft', $4, $5, $6, $7
		WHERE NOT EXISTS (SELECT 1 FROM templates WHERE slug = $1)
		RETURNING `+templatesTable.columns,
		t.Slug, t.Name, t.Description, t.CreatedBy, t.ParametersSchema, t.Composition, t.ExampleValues))
	if errors.Is(err, pgx.ErrNoRows) || isUniqueViolation(err) {
		return Template{}, ErrSlugTaken
	}
	return created, err
}

func (s *Store) UpdateTemplateDraft(ctx context.Context, t Template) (Template, error) {
	updated, err := scanTemplate(s.pool.QueryRow(ctx, `
		UPDATE templates
		SET name = $2, description = $3, parameters_schema = $4, composition = $5, example_values = $6, updated_at = NOW()
		WHERE id = $1 AND status = 'draft'
		RETURNING `+templatesTable.columns,
		t.ID, t.Name, t.Description, t.ParametersSchema, t.Composition, t.ExampleValues))
	return updated, s.draftUpdateError(ctx, templatesTable, t.ID, err)
}

func (s *Store) NewTemplateVersion(ctx context.Context, fromID, actor string) (Template, error) {
	created, err := scanTemplate(s.pool.QueryRow(ctx, `
		INSERT INTO templates (slug, version, name, description, status, created_by, parameters_schema, composition, example_values)
		SELECT slug, (SELECT MAX(version) + 1 FROM templates m WHERE m.slug = t.slug), name, description, 'draft', $2,
		       parameters_schema, composition, example_values
		FROM templates t WHERE id = $1 AND status IN ('published', 'deprecated')
		RETURNING `+templatesTable.columns, fromID, actor))
	return created, s.newVersionError(ctx, templatesTable, fromID, err)
}

// ---- Lifecycle (shared) -------------------------------------------------------

// Transition moves a block ("block") or template ("template") version from one
// of the allowed statuses to `to`, recording the reviewer and note.
func (s *Store) Transition(ctx context.Context, kind, id string, from []string, to, actor, note string) (CatalogMeta, error) {
	table, err := tableFor(kind)
	if err != nil {
		return CatalogMeta{}, err
	}
	var m CatalogMeta
	err = s.pool.QueryRow(ctx, fmt.Sprintf(`
		UPDATE %s SET
			status = $3,
			review_note = CASE WHEN $3 = 'draft' THEN NULLIF($5, '') ELSE review_note END,
			reviewed_by = CASE WHEN $3 IN ('published', 'draft') AND $2::text[] @> ARRAY['in_review'] THEN $4 ELSE reviewed_by END,
			published_at = CASE WHEN $3 = 'published' THEN NOW() ELSE published_at END,
			updated_at = NOW()
		WHERE id = $1 AND status = ANY($2)
		RETURNING id, slug, version, name, COALESCE(description, ''), status, review_note, created_by,
		          reviewed_by, published_at, created_at, updated_at, hidden_at`, table.name),
		id, from, to, actor, note).Scan(scanMeta(&m)...)
	if errors.Is(err, pgx.ErrNoRows) {
		if _, getErr := s.statusOf(ctx, table, id); getErr != nil {
			return CatalogMeta{}, getErr
		}
		return CatalogMeta{}, ErrInvalidStatus
	}
	return m, notFound(err)
}

func tableFor(kind string) (catalogTable, error) {
	switch kind {
	case "block":
		return blocksTable, nil
	case "template":
		return templatesTable, nil
	}
	return catalogTable{}, fmt.Errorf("unknown catalog kind %q", kind)
}

func (s *Store) statusOf(ctx context.Context, table catalogTable, id string) (string, error) {
	var status string
	err := s.pool.QueryRow(ctx, fmt.Sprintf(`SELECT status FROM %s WHERE id = $1`, table.name), id).Scan(&status)
	return status, notFound(err)
}

// draftUpdateError explains why an UPDATE ... WHERE status = 'draft' matched nothing.
func (s *Store) draftUpdateError(ctx context.Context, table catalogTable, id string, err error) error {
	if !errors.Is(err, pgx.ErrNoRows) {
		return notFound(err)
	}
	if _, getErr := s.statusOf(ctx, table, id); getErr != nil {
		return getErr
	}
	return ErrInvalidStatus
}

func (s *Store) newVersionError(ctx context.Context, table catalogTable, id string, err error) error {
	switch {
	case err == nil:
		return nil
	case isUniqueViolation(err):
		return ErrOpenVersion
	case errors.Is(err, pgx.ErrNoRows):
		if _, getErr := s.statusOf(ctx, table, id); getErr != nil {
			return getErr
		}
		return ErrInvalidStatus
	}
	return notFound(err)
}

func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) || isInvalidUUID(err) {
		return ErrNotFound
	}
	return err
}

func nonNilStrings(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// ---- Delete and hide (docs/design/policy-studio.md §6) ---------------------

// CatalogUsage says what still refers to a version.
type CatalogUsage struct {
	Generations int `json:"generations"` // template versions: generations made from it
	PinnedBy    int `json:"pinnedBy"`    // block versions: template versions (any status) that use it
}

func (u CatalogUsage) InUse() bool { return u.Generations > 0 || u.PinnedBy > 0 }

func (s *Store) CatalogUsage(ctx context.Context, kind, id string) (CatalogUsage, error) {
	var u CatalogUsage
	if kind == "block" {
		err := s.pool.QueryRow(ctx, `
			SELECT COUNT(*) FROM templates
			WHERE jsonb_path_exists(composition, '$.files[*].blocks[*] ? (@.block == $id)', jsonb_build_object('id', $1::text))`,
			id).Scan(&u.PinnedBy)
		return u, err
	}
	err := s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM template_generations WHERE template_id = $1`, id).Scan(&u.Generations)
	return u, err
}

// DeleteCatalogVersion removes one version (callers check status and usage).
func (s *Store) DeleteCatalogVersion(ctx context.Context, kind, id string) error {
	t, err := tableFor(kind)
	if err != nil {
		return err
	}
	tag, err := s.pool.Exec(ctx, `DELETE FROM `+t.name+` WHERE id = $1`, id)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

// SetCatalogHidden hides or unhides a published or deprecated version.
func (s *Store) SetCatalogHidden(ctx context.Context, kind, id string, hidden bool, actor string) (CatalogMeta, error) {
	var m CatalogMeta
	t, err := tableFor(kind)
	if err != nil {
		return m, err
	}
	err = s.pool.QueryRow(ctx, `
		UPDATE `+t.name+` SET
			hidden_at = CASE WHEN $2 THEN NOW() ELSE NULL END,
			hidden_by = CASE WHEN $2 THEN $3 ELSE NULL END
		WHERE id = $1 AND status IN ('published', 'deprecated')
		RETURNING id, slug, version, name, COALESCE(description, ''), status, review_note, created_by,
			reviewed_by, published_at, created_at, updated_at, hidden_at`,
		id, hidden, actor).Scan(scanMeta(&m)...)
	if errors.Is(err, pgx.ErrNoRows) {
		if _, statusErr := s.statusOf(ctx, t, id); statusErr != nil {
			return m, statusErr
		}
		return m, ErrInvalidStatus
	}
	return m, err
}
