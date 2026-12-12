package db

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/ccn8-caleb/kintsugi/portal/internal/github"
)

// GitHubState returns what the last sync of repo stored (internal/github's
// Store interface). A repository never synced gives an empty state.
func (s *Store) GitHubState(ctx context.Context, repo string) (github.State, error) {
	st := github.State{Branches: map[string]github.BranchState{}, RunUpdated: map[int64]time.Time{}, RunsChecked: map[int64]bool{}}
	var pullsSince *time.Time
	var defaultBranch string
	err := s.pool.QueryRow(ctx, `
		SELECT default_branch, release_heads, unreleased_commits, pulls_since
		FROM github_repositories WHERE full_name = $1`, repo).
		Scan(&defaultBranch, &st.ReleaseHeads, &st.Unreleased, &pullsSince)
	if errors.Is(err, pgx.ErrNoRows) {
		return st, nil
	}
	if err != nil {
		return st, err
	}
	if pullsSince != nil {
		st.PullsSince = *pullsSince
	}
	rows, err := s.pool.Query(ctx, `
		SELECT name, head_sha, ahead, behind FROM github_branches
		WHERE repository = $1 AND deleted_at IS NULL`, repo)
	if err != nil {
		return st, err
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		var b github.BranchState
		if err := rows.Scan(&name, &b.HeadSHA, &b.Ahead, &b.Behind); err != nil {
			return st, err
		}
		st.Branches[name] = b
	}
	if err := rows.Err(); err != nil {
		return st, err
	}
	st.DefaultHead = st.Branches[defaultBranch].HeadSHA

	rows, err = s.pool.Query(ctx, `SELECT run_id, updated_at, artifacts_checked FROM github_ci_runs WHERE repository = $1`, repo)
	if err != nil {
		return st, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var at time.Time
		var checked bool
		if err := rows.Scan(&id, &at, &checked); err != nil {
			return st, err
		}
		st.RunUpdated[id] = at
		st.RunsChecked[id] = checked
	}
	return st, rows.Err()
}

// SaveGitHubSync stores one repository's sync in one transaction: the parts
// it reached, and how it went.
func (s *Store) SaveGitHubSync(ctx context.Context, snap github.Snapshot) error {
	return s.inTx(ctx, func(tx pgx.Tx) error {
		r, res := snap.Repo, snap.Result
		var syncedAt *time.Time
		if res.Error == "" {
			t := res.StartedAt
			syncedAt = &t
		}
		var pullsSince *time.Time
		if !snap.PullsSince.IsZero() {
			pullsSince = &snap.PullsSince
		}
		if snap.RepoOK {
			if _, err := tx.Exec(ctx, `
				INSERT INTO github_repositories (full_name, source, html_url, default_branch, private, archived,
				    latest_release, latest_tag, unreleased_commits, release_heads, pulls_since, synced_at, sync_error)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
				ON CONFLICT (full_name) DO UPDATE SET
				    source = $2, html_url = $3, default_branch = $4, private = $5, archived = $6,
				    latest_release = $7, latest_tag = $8, unreleased_commits = $9, release_heads = $10,
				    pulls_since = COALESCE($11, github_repositories.pulls_since),
				    synced_at = COALESCE($12, github_repositories.synced_at), sync_error = $13`,
				r.FullName, r.Source, r.HTMLURL, r.DefaultBranch, r.Private, r.Archived,
				r.LatestRelease, r.LatestTag, r.Unreleased, r.ReleaseHeads, pullsSince, syncedAt, res.Error); err != nil {
				return fmt.Errorf("save repository: %w", err)
			}
		} else if _, err := tx.Exec(ctx, `
			INSERT INTO github_repositories (full_name, source, sync_error) VALUES ($1, $2, $3)
			ON CONFLICT (full_name) DO UPDATE SET source = $2, sync_error = $3`,
			r.FullName, r.Source, res.Error); err != nil {
			return fmt.Errorf("save repository: %w", err)
		}

		batch := &pgx.Batch{}
		if snap.BranchesOK {
			names := make([]string, 0, len(snap.Branches))
			for _, b := range snap.Branches {
				names = append(names, b.Name)
				batch.Queue(`
					INSERT INTO github_branches (repository, name, head_sha, ahead, behind, protected, deleted_at)
					VALUES ($1, $2, $3, $4, $5, $6, NULL)
					ON CONFLICT (repository, name) DO UPDATE SET
					    head_sha = $3, ahead = $4, behind = $5, protected = $6, deleted_at = NULL`,
					r.FullName, b.Name, b.HeadSHA, b.Ahead, b.Behind, b.Protected)
			}
			batch.Queue(`
				UPDATE github_branches SET deleted_at = $3
				WHERE repository = $1 AND deleted_at IS NULL AND NOT (name = ANY($2))`,
				r.FullName, names, res.StartedAt)
		}
		for _, p := range snap.Pulls {
			batch.Queue(`
				INSERT INTO github_pull_requests (repository, number, title, author, head_ref, head_sha, head_repository,
				    base_ref, draft, state, html_url, created_at, updated_at, closed_at, merged_at, review_state, ci_state)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17)
				ON CONFLICT (repository, number) DO UPDATE SET
				    title = $3, author = $4, head_ref = $5, head_sha = $6, head_repository = $7, base_ref = $8,
				    draft = $9, state = $10, html_url = $11, created_at = $12, updated_at = $13, closed_at = $14,
				    merged_at = $15,
				    review_state = CASE WHEN $18 THEN $16 ELSE github_pull_requests.review_state END,
				    ci_state = CASE WHEN $19 THEN $17 ELSE github_pull_requests.ci_state END`,
				r.FullName, p.Number, p.Title, p.Author, p.HeadRef, p.HeadSHA, p.HeadRepository, p.BaseRef,
				p.Draft, p.State, p.HTMLURL, p.CreatedAt, p.UpdatedAt, p.ClosedAt, p.MergedAt,
				p.ReviewState, p.CIState, p.ReviewKnown, p.CIKnown)
		}
		for _, run := range snap.Runs {
			var jobs *string
			if run.Jobs != nil {
				b, err := json.Marshal(run.Jobs)
				if err != nil {
					return err
				}
				js := string(b)
				jobs = &js
			}
			var started *time.Time
			if !run.StartedAt.IsZero() {
				started = &run.StartedAt
			}
			batch.Queue(`
				INSERT INTO github_ci_runs (repository, run_id, workflow, event, head_sha, head_branch, from_fork,
				    status, conclusion, html_url, started_at, updated_at, jobs, run_number, artifacts_checked, pipeline_run_key)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, COALESCE($13::jsonb, '[]'::jsonb), $14, $15, $16)
				ON CONFLICT (repository, run_id) DO UPDATE SET
				    workflow = $3, event = $4, head_sha = $5, head_branch = $6, from_fork = $7, status = $8,
				    conclusion = $9, html_url = $10, started_at = $11, updated_at = $12,
				    jobs = COALESCE($13::jsonb, github_ci_runs.jobs), run_number = $14, artifacts_checked = $15,
				    pipeline_run_key = CASE WHEN $16 <> '' THEN $16 ELSE github_ci_runs.pipeline_run_key END`,
				r.FullName, run.ID, run.Workflow, run.Event, run.HeadSHA, run.HeadBranch, run.FromFork,
				run.Status, run.Conclusion, run.HTMLURL, started, run.UpdatedAt, jobs, run.RunNumber,
				run.ArtifactsChecked, run.PipelineRunKey)
		}
		batch.Queue(`
			INSERT INTO github_sync_results (repository, started_at, trigger, requested_by, duration_ms, requests,
			    not_modified, initial, error, rate_remaining, rate_limit)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`,
			r.FullName, res.StartedAt, res.Trigger, res.RequestedBy, res.DurationMS, res.Requests,
			res.NotModified, res.Initial, res.Error, known(res.RateRemaining), known(res.RateLimit))
		if err := tx.SendBatch(ctx, batch).Close(); err != nil {
			return err
		}
		// bh reports from the runs' artifacts, as Pipelines records (§6.2).
		for _, imp := range snap.Imports {
			if _, _, err := savePipelineRecords(ctx, tx, PipelineUpload{
				Repository: r.FullName, Via: "import", Actor: githubImportActor, Records: imp.Records,
			}); err != nil {
				return fmt.Errorf("import %s of run %d: %w", imp.Artifact, imp.RunID, err)
			}
		}
		return nil
	})
}

// githubImportActor is the audit log's actor for reports the sync imports.
const githubImportActor = "github-sync"

// GitHubRepository is a synced repository, as the API returns it.
type GitHubRepository struct {
	FullName          string     `json:"fullName"`
	HTMLURL           string     `json:"htmlUrl"`
	DefaultBranch     string     `json:"defaultBranch"`
	Private           bool       `json:"private"`
	Archived          bool       `json:"archived"`
	LatestRelease     string     `json:"latestRelease"`
	LatestTag         string     `json:"latestTag"`
	UnreleasedCommits *int       `json:"unreleasedCommits"`
	SyncedAt          *time.Time `json:"syncedAt"`
	SyncError         string     `json:"syncError"`
	// Source is the GITHUB_SOURCES_FILE source it's read with: the page
	// shows it, so an admin sees what each token exposes.
	Source              string `json:"source"`
	OpenPullRequests    int    `json:"openPullRequests"`
	FailingPullRequests int    `json:"failingPullRequests"` // open, CI failing
	Branches            int    `json:"branches"`
	// BranchesWithoutPullRequest are the branches other than the default,
	// master and development with no open pull request from this
	// repository (at most maxIdleBranchesSQL, most behind first).
	BranchesWithoutPullRequest []GitHubBranch `json:"branchesWithoutPullRequest"`
	// The latest run of each workflow on the default branch, summed up:
	// '', pending, success or failure.
	DefaultBranchCI string `json:"defaultBranchCi"`
}

const githubRepositoriesSQL = `
	SELECT r.full_name, r.html_url, r.default_branch, r.private, r.archived, r.latest_release, r.latest_tag,
	       r.unreleased_commits, r.synced_at, r.sync_error, r.source,
	       (SELECT COUNT(*) FROM github_pull_requests p WHERE p.repository = r.full_name AND p.state = 'open'),
	       (SELECT COUNT(*) FROM github_pull_requests p WHERE p.repository = r.full_name AND p.state = 'open' AND p.ci_state = 'failure'),
	       (SELECT COUNT(*) FROM github_branches b WHERE b.repository = r.full_name AND b.deleted_at IS NULL),
	       COALESCE((
	           SELECT json_agg(json_build_object('name', i.name, 'headSha', i.head_sha, 'ahead', i.ahead, 'behind', i.behind,
	                                             'protected', i.protected))
	           FROM (
	               SELECT b.name, b.head_sha, b.ahead, b.behind, b.protected FROM github_branches b
	               WHERE b.repository = r.full_name AND b.deleted_at IS NULL
	                 AND b.name NOT IN (r.default_branch, 'master', 'development')
	                 AND NOT EXISTS (
	                     SELECT 1 FROM github_pull_requests p
	                     WHERE p.repository = r.full_name AND p.state = 'open' AND p.head_ref = b.name
	                       AND LOWER(p.head_repository) = LOWER(r.full_name))
	               ORDER BY b.behind DESC NULLS LAST, b.name
	               LIMIT ` + maxIdleBranchesSQL + `) i), '[]'),
	       COALESCE((
	           WITH latest AS (
	               SELECT DISTINCT ON (c.workflow) c.status, c.conclusion
	               FROM github_ci_runs c
	               JOIN github_branches b ON b.repository = c.repository AND b.name = r.default_branch AND b.head_sha = c.head_sha
	               WHERE c.repository = r.full_name AND NOT c.from_fork
	               ORDER BY c.workflow, c.started_at DESC NULLS LAST
	           )
	           SELECT CASE
	               WHEN BOOL_OR(status = 'completed' AND conclusion NOT IN ('success', 'neutral', 'skipped')) THEN 'failure'
	               WHEN BOOL_OR(status <> 'completed') THEN 'pending'
	               WHEN COUNT(*) > 0 THEN 'success'
	               ELSE '' END
	           FROM latest), '')
	FROM github_repositories r`

// maxIdleBranchesSQL caps a repository's BranchesWithoutPullRequest.
const maxIdleBranchesSQL = "20"

func scanGitHubRepositories(rows pgx.Rows) ([]GitHubRepository, error) {
	defer rows.Close()
	out := []GitHubRepository{}
	for rows.Next() {
		var g GitHubRepository
		var idle []byte
		if err := rows.Scan(&g.FullName, &g.HTMLURL, &g.DefaultBranch, &g.Private, &g.Archived, &g.LatestRelease,
			&g.LatestTag, &g.UnreleasedCommits, &g.SyncedAt, &g.SyncError, &g.Source, &g.OpenPullRequests,
			&g.FailingPullRequests, &g.Branches, &idle, &g.DefaultBranchCI); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(idle, &g.BranchesWithoutPullRequest); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// ListGitHubRepositories lists the synced repositories by name.
func (s *Store) ListGitHubRepositories(ctx context.Context) ([]GitHubRepository, error) {
	rows, err := s.pool.Query(ctx, githubRepositoriesSQL+` ORDER BY LOWER(r.full_name)`)
	if err != nil {
		return nil, err
	}
	return scanGitHubRepositories(rows)
}

// GitHubBranch is a branch of a synced repository.
type GitHubBranch struct {
	Name      string `json:"name"`
	HeadSHA   string `json:"headSha"`
	Ahead     *int   `json:"ahead"`
	Behind    *int   `json:"behind"`
	Protected bool   `json:"protected"`
}

// GitHubPullRequest is a synced pull request.
type GitHubPullRequest struct {
	Repository     string     `json:"repository"`
	Number         int        `json:"number"`
	Title          string     `json:"title"`
	Author         string     `json:"author"`
	HeadRef        string     `json:"headRef"`
	HeadSHA        string     `json:"headSha"`
	HeadRepository string     `json:"headRepository"`
	BaseRef        string     `json:"baseRef"`
	Draft          bool       `json:"draft"`
	State          string     `json:"state"`
	HTMLURL        string     `json:"htmlUrl"`
	CreatedAt      time.Time  `json:"createdAt"`
	UpdatedAt      time.Time  `json:"updatedAt"`
	ClosedAt       *time.Time `json:"closedAt"`
	MergedAt       *time.Time `json:"mergedAt"`
	ReviewState    string     `json:"reviewState"`
	CIState        string     `json:"ciState"`
}

// GitHubRun is a synced GitHub Actions run.
type GitHubRun struct {
	ID         int64        `json:"id"`
	Workflow   string       `json:"workflow"`
	Event      string       `json:"event"`
	HeadSHA    string       `json:"headSha"`
	HeadBranch string       `json:"headBranch"`
	FromFork   bool         `json:"fromFork"`
	Status     string       `json:"status"`
	Conclusion string       `json:"conclusion"`
	HTMLURL    string       `json:"htmlUrl"`
	StartedAt  *time.Time   `json:"startedAt"`
	UpdatedAt  time.Time    `json:"updatedAt"`
	Jobs       []github.Job `json:"jobs"`
	RunNumber  int64        `json:"runNumber"`
	// PipelineRunKey is the Pipelines run imported from its bh-report
	// artifacts, '' when none was.
	PipelineRunKey string `json:"pipelineRunKey"`
}

// GitHubSyncResult is one stored sync.
type GitHubSyncResult struct {
	StartedAt     time.Time `json:"startedAt"`
	Trigger       string    `json:"trigger"`
	DurationMS    int64     `json:"durationMs"`
	Requests      int       `json:"requests"`
	Error         string    `json:"error"`
	RateRemaining *int      `json:"rateRemaining"`
}

// GitHubRepositoryDetail is one repository with its branches, pull requests
// (open ones and the latest 50 others), latest 50 runs and latest 10 syncs.
type GitHubRepositoryDetail struct {
	Repository   GitHubRepository    `json:"repository"`
	Branches     []GitHubBranch      `json:"branches"`
	PullRequests []GitHubPullRequest `json:"pullRequests"`
	Runs         []GitHubRun         `json:"runs"`
	Syncs        []GitHubSyncResult  `json:"syncs"`
}

const githubPullsSelect = `
	SELECT repository, number, title, author, head_ref, head_sha, head_repository, base_ref, draft, state,
	       html_url, created_at, updated_at, closed_at, merged_at, review_state, ci_state
	FROM github_pull_requests`

func scanGitHubPulls(rows pgx.Rows) ([]GitHubPullRequest, error) {
	defer rows.Close()
	out := []GitHubPullRequest{}
	for rows.Next() {
		var p GitHubPullRequest
		if err := rows.Scan(&p.Repository, &p.Number, &p.Title, &p.Author, &p.HeadRef, &p.HeadSHA, &p.HeadRepository,
			&p.BaseRef, &p.Draft, &p.State, &p.HTMLURL, &p.CreatedAt, &p.UpdatedAt, &p.ClosedAt, &p.MergedAt,
			&p.ReviewState, &p.CIState); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// GetGitHubRepository returns one repository's detail, or ErrNotFound.
func (s *Store) GetGitHubRepository(ctx context.Context, fullName string) (GitHubRepositoryDetail, error) {
	var d GitHubRepositoryDetail
	rows, err := s.pool.Query(ctx, githubRepositoriesSQL+` WHERE LOWER(r.full_name) = LOWER($1)`, fullName)
	if err != nil {
		return d, err
	}
	repos, err := scanGitHubRepositories(rows)
	if err != nil {
		return d, err
	}
	if len(repos) == 0 {
		return d, ErrNotFound
	}
	d.Repository = repos[0]
	name := d.Repository.FullName

	rows, err = s.pool.Query(ctx, `
		SELECT name, head_sha, ahead, behind, protected FROM github_branches
		WHERE repository = $1 AND deleted_at IS NULL
		ORDER BY name = $2 DESC, name`, name, d.Repository.DefaultBranch)
	if err != nil {
		return d, err
	}
	d.Branches, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (GitHubBranch, error) {
		var b GitHubBranch
		err := row.Scan(&b.Name, &b.HeadSHA, &b.Ahead, &b.Behind, &b.Protected)
		return b, err
	})
	if err != nil {
		return d, err
	}
	if d.Branches == nil {
		d.Branches = []GitHubBranch{}
	}

	rows, err = s.pool.Query(ctx, githubPullsSelect+` WHERE repository = $1 AND state = 'open'
		UNION ALL (`+githubPullsSelect+` WHERE repository = $1 AND state <> 'open' ORDER BY updated_at DESC LIMIT 50)
		ORDER BY 13 DESC`, name)
	if err != nil {
		return d, err
	}
	if d.PullRequests, err = scanGitHubPulls(rows); err != nil {
		return d, err
	}

	rows, err = s.pool.Query(ctx, `
		SELECT run_id, workflow, event, head_sha, head_branch, from_fork, status, conclusion, html_url,
		       started_at, updated_at, jobs, run_number, pipeline_run_key
		FROM github_ci_runs WHERE repository = $1
		ORDER BY started_at DESC NULLS LAST, run_id DESC LIMIT 50`, name)
	if err != nil {
		return d, err
	}
	d.Runs, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (GitHubRun, error) {
		var r GitHubRun
		var jobs []byte
		if err := row.Scan(&r.ID, &r.Workflow, &r.Event, &r.HeadSHA, &r.HeadBranch, &r.FromFork, &r.Status,
			&r.Conclusion, &r.HTMLURL, &r.StartedAt, &r.UpdatedAt, &jobs, &r.RunNumber, &r.PipelineRunKey); err != nil {
			return r, err
		}
		r.Jobs = []github.Job{}
		return r, json.Unmarshal(jobs, &r.Jobs)
	})
	if err != nil {
		return d, err
	}
	if d.Runs == nil {
		d.Runs = []GitHubRun{}
	}

	rows, err = s.pool.Query(ctx, `
		SELECT started_at, trigger, duration_ms, requests, error, rate_remaining
		FROM github_sync_results WHERE repository = $1 ORDER BY started_at DESC LIMIT 10`, name)
	if err != nil {
		return d, err
	}
	d.Syncs, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (GitHubSyncResult, error) {
		var r GitHubSyncResult
		err := row.Scan(&r.StartedAt, &r.Trigger, &r.DurationMS, &r.Requests, &r.Error, &r.RateRemaining)
		return r, err
	})
	if d.Syncs == nil {
		d.Syncs = []GitHubSyncResult{}
	}
	return d, err
}

// GitHubPullQuery filters ListGitHubPullRequests. Empty fields match all.
type GitHubPullQuery struct {
	State      string    // open, closed, merged
	Since      time.Time // updated at or after
	Repository string
	Limit      int // 1–500, default 100
}

// ListGitHubPullRequests lists pull requests, most recently updated first.
func (s *Store) ListGitHubPullRequests(ctx context.Context, q GitHubPullQuery) ([]GitHubPullRequest, error) {
	if q.Limit <= 0 || q.Limit > 500 {
		q.Limit = 100
	}
	rows, err := s.pool.Query(ctx, githubPullsSelect+`
		WHERE ($1 = '' OR state = $1) AND updated_at >= $2 AND ($3 = '' OR LOWER(repository) = LOWER($3))
		ORDER BY updated_at DESC LIMIT $4`, q.State, q.Since, q.Repository, q.Limit)
	if err != nil {
		return nil, err
	}
	return scanGitHubPulls(rows)
}

// PruneGitHub deletes closed pull requests, runs, deleted branches and sync
// results older than retention. Open pull requests are kept however old.
func (s *Store) PruneGitHub(ctx context.Context, retention time.Duration) (int64, error) {
	var total int64
	for _, q := range []string{
		`DELETE FROM github_pull_requests WHERE state <> 'open' AND updated_at < NOW() - make_interval(secs => $1)`,
		`DELETE FROM github_ci_runs WHERE updated_at < NOW() - make_interval(secs => $1)`,
		`DELETE FROM github_branches WHERE deleted_at < NOW() - make_interval(secs => $1)`,
		`DELETE FROM github_sync_results WHERE started_at < NOW() - make_interval(secs => $1)`,
	} {
		tag, err := s.pool.Exec(ctx, q, retention.Seconds())
		if err != nil {
			return total, err
		}
		total += tag.RowsAffected()
	}
	return total, nil
}

// known is nil for GitHub's "didn't say" (-1).
func known(n int64) *int64 {
	if n < 0 {
		return nil
	}
	return &n
}

// GitHubSyncCost is what recent syncs of one repository cost.
type GitHubSyncCost struct {
	Repository string
	Source     string
	Syncs      int // syncs averaged (the last 10 that worked)
	// OnlyInitial: the only syncs so far are first syncs, which read
	// everything; later ones cost less. Else first syncs aren't averaged.
	OnlyInitial bool
	Counted     float64 // requests GitHub counted per sync (304s excluded)
	Total       float64 // all requests per sync: the cost if every answer had changed
	RateLimit   int64   // the token's requests an hour, 0 when unknown
}

// GitHubSyncCosts averages each repository's last 10 syncs that worked,
// leaving out first syncs once there are later ones.
func (s *Store) GitHubSyncCosts(ctx context.Context) ([]GitHubSyncCost, error) {
	rows, err := s.pool.Query(ctx, `
		WITH ok AS (
			SELECT repository, requests, not_modified, rate_limit, initial, started_at,
			       BOOL_AND(initial) OVER (PARTITION BY repository) AS only_initial
			FROM github_sync_results WHERE error = ''
		), recent AS (
			SELECT *, ROW_NUMBER() OVER (PARTITION BY repository ORDER BY started_at DESC) AS n
			FROM ok WHERE only_initial OR NOT initial
		)
		SELECT r.full_name, r.source, COUNT(x.repository), COALESCE(BOOL_AND(x.only_initial), FALSE),
		       COALESCE(AVG(x.requests - x.not_modified), 0)::FLOAT8, COALESCE(AVG(x.requests), 0)::FLOAT8,
		       COALESCE(MAX(x.rate_limit), 0)::BIGINT
		FROM github_repositories r
		LEFT JOIN recent x ON x.repository = r.full_name AND x.n <= 10
		GROUP BY r.full_name, r.source
		ORDER BY r.full_name`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (GitHubSyncCost, error) {
		var c GitHubSyncCost
		err := row.Scan(&c.Repository, &c.Source, &c.Syncs, &c.OnlyInitial, &c.Counted, &c.Total, &c.RateLimit)
		return c, err
	})
}
