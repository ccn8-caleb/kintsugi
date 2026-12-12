package db

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/ccn8-caleb/kintsugi/portal/internal/pipeline"
)

// PipelineUpload is a checked bh report for one repository.
type PipelineUpload struct {
	Repository string
	Via        string // "upload" | "import"
	Actor      string // written to the audit log
	Records    []pipeline.Record
}

// SavePipelineRecords stores the records that aren't stored yet, and writes
// one audit entry for the upload, in one transaction. Records already stored
// (the same repository, run, directory, name and start) are skipped: later
// jobs upload a shared report that still holds the earlier jobs' records.
func (s *Store) SavePipelineRecords(ctx context.Context, up PipelineUpload) (added, skipped int, err error) {
	err = s.inTx(ctx, func(tx pgx.Tx) error {
		added, skipped, err = savePipelineRecords(ctx, tx, up)
		return err
	})
	return added, skipped, err
}

// savePipelineRecords is SavePipelineRecords in a transaction of the
// caller's (a GitHub sync stores its imports with the rest of the sync).
func savePipelineRecords(ctx context.Context, tx pgx.Tx, up PipelineUpload) (added, skipped int, err error) {
	err = func() error {
		batch := &pgx.Batch{}
		for i, r := range up.Records {
			summary, err := json.Marshal(nonNilSummary(r.Summary))
			if err != nil {
				return err
			}
			command := r.Command
			if command == nil {
				command = []string{}
			}
			ci := pipeline.CI{}
			if r.CI != nil {
				ci = *r.CI
			}
			batch.Queue(`
				INSERT INTO pipeline_records (repository, run_key, run_id, name, command, omitted_args, dir, started,
				    duration_ms, exit_code, outcome, signal, error, summary, bh_version, bh_build,
				    ci_platform, ci_pipeline, ci_job, ci_commit, ci_ref, ci_url, record, received_via, position)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14::jsonb, $15, $16,
				    $17, $18, $19, $20, $21, $22, $23::jsonb, $24, $25)
				ON CONFLICT (repository, run_id, dir, name, started) DO NOTHING`,
				up.Repository, r.RunKey(), r.RunID, r.Name, command, r.OmittedArgs, r.Dir, r.Started,
				r.DurationMS, r.ExitCode, r.Outcome, r.Signal, r.Error, string(summary), r.BhVersion, r.BhBuild,
				ci.Platform, ci.Pipeline, ci.Job, ci.Commit, ci.Ref, ci.URL, string(r.Raw), up.Via, i)
		}
		results := tx.SendBatch(ctx, batch)
		for i := 0; i < batch.Len(); i++ {
			tag, err := results.Exec()
			if err != nil {
				results.Close()
				return fmt.Errorf("insert pipeline record %d: %w", i, err)
			}
			if tag.RowsAffected() == 1 {
				added++
			} else {
				skipped++
			}
		}
		if err := results.Close(); err != nil {
			return err
		}
		meta, err := json.Marshal(map[string]any{"records": len(up.Records), "added": added, "skipped": skipped, "via": up.Via})
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO audit_logs (actor_email, action, target, environment, metadata)
			VALUES ($1, 'pipeline.report_received', $2, 'all', $3::jsonb)`,
			up.Actor, up.Repository, string(meta))
		return err
	}()
	return added, skipped, err
}

func nonNilSummary(m map[string]int) map[string]int {
	if m == nil {
		return map[string]int{}
	}
	return m
}

// PipelineRun is one pipeline run: the records sharing a repository and run key.
type PipelineRun struct {
	Repository string    `json:"repository"`
	RunKey     string    `json:"runKey"`
	Started    time.Time `json:"started"`
	WallMS     int64     `json:"wallMs"` // first start to last finish
	Steps      int       `json:"steps"`
	Failed     int       `json:"failed"`
	Changes    int       `json:"changes"`
	Outcome    string    `json:"outcome"` // failed if any record failed or errored, else changes, else ok
	Slowest    string    `json:"slowest"`
	SlowestMS  int64     `json:"slowestMs"`
	Platform   string    `json:"platform"`
	Pipeline   string    `json:"pipeline"`
	Ref        string    `json:"ref"`
	Commit     string    `json:"commit"`
	URL        string    `json:"url"`
}

// PipelineRunQuery selects runs, newest first.
type PipelineRunQuery struct {
	Repository string // "" = all
	Ref        string // "" = all
	FailedOnly bool
	Before     time.Time // runs that started before this (paging); zero = now
	Limit      int
}

// pipelineRunsSQL groups records into runs. $1 repository, $2 ref, $3 failed
// only, $4 before, $5 limit, $6 run key ("" = any).
const pipelineRunsSQL = `
	SELECT repository, run_key,
	       MIN(started) AS run_started,
	       (EXTRACT(EPOCH FROM MAX(started + duration_ms * INTERVAL '1 millisecond') - MIN(started)) * 1000)::BIGINT,
	       COUNT(*),
	       COUNT(*) FILTER (WHERE outcome IN ('failed', 'error')),
	       COUNT(*) FILTER (WHERE outcome = 'changes'),
	       (ARRAY_AGG(name ORDER BY duration_ms DESC))[1],
	       MAX(duration_ms),
	       MAX(ci_platform), MAX(ci_pipeline), MAX(ci_ref), MAX(ci_commit), MAX(ci_url)
	FROM pipeline_records
	WHERE ($1 = '' OR repository = $1) AND ($2 = '' OR ci_ref = $2) AND ($6 = '' OR run_key = $6)
	GROUP BY repository, run_key
	HAVING MIN(started) < $4
	   AND (NOT $3 OR COUNT(*) FILTER (WHERE outcome IN ('failed', 'error')) > 0)
	ORDER BY run_started DESC, repository, run_key
	LIMIT $5`

func scanPipelineRuns(rows pgx.Rows) ([]PipelineRun, error) {
	defer rows.Close()
	runs := []PipelineRun{}
	for rows.Next() {
		var r PipelineRun
		if err := rows.Scan(&r.Repository, &r.RunKey, &r.Started, &r.WallMS, &r.Steps, &r.Failed, &r.Changes,
			&r.Slowest, &r.SlowestMS, &r.Platform, &r.Pipeline, &r.Ref, &r.Commit, &r.URL); err != nil {
			return nil, err
		}
		switch {
		case r.Failed > 0:
			r.Outcome = pipeline.Failed
		case r.Changes > 0:
			r.Outcome = pipeline.Changes
		default:
			r.Outcome = pipeline.OK
		}
		runs = append(runs, r)
	}
	return runs, rows.Err()
}

// ListPipelineRuns returns pipeline runs, newest first.
func (s *Store) ListPipelineRuns(ctx context.Context, q PipelineRunQuery) ([]PipelineRun, error) {
	if q.Limit <= 0 || q.Limit > 200 {
		q.Limit = 50
	}
	before := q.Before
	if before.IsZero() {
		before = time.Now().Add(time.Hour)
	}
	rows, err := s.pool.Query(ctx, pipelineRunsSQL, q.Repository, q.Ref, q.FailedOnly, before, q.Limit, "")
	if err != nil {
		return nil, err
	}
	return scanPipelineRuns(rows)
}

// PipelineRecord is one stored record, as the UI shows it.
type PipelineRecord struct {
	Name        string         `json:"name"`
	RunID       string         `json:"runId"`
	Command     []string       `json:"command"`
	OmittedArgs int            `json:"omittedArgs"`
	Dir         string         `json:"dir"`
	Started     time.Time      `json:"started"`
	DurationMS  int64          `json:"durationMs"`
	ExitCode    int            `json:"exitCode"`
	Outcome     string         `json:"outcome"`
	Signal      string         `json:"signal"`
	Error       string         `json:"error"`
	Summary     map[string]int `json:"summary"`
	BhVersion   string         `json:"bhVersion"`
	Job         string         `json:"job"`
}

// PipelineRunDetail is a run and its records, in the order they ran: by
// start time, then by upload and place in the report, since bh records start
// times to the second only.
type PipelineRunDetail struct {
	Run     PipelineRun      `json:"run"`
	Records []PipelineRecord `json:"records"`
}

// GetPipelineRun returns one run, or nil if there is none.
func (s *Store) GetPipelineRun(ctx context.Context, repository, runKey string) (*PipelineRunDetail, error) {
	rows, err := s.pool.Query(ctx, pipelineRunsSQL, repository, "", false, time.Now().Add(time.Hour), 1, runKey)
	if err != nil {
		return nil, err
	}
	runs, err := scanPipelineRuns(rows)
	if err != nil || len(runs) == 0 {
		return nil, err
	}
	rows, err = s.pool.Query(ctx, `
		SELECT name, run_id, command, omitted_args, dir, started, duration_ms, exit_code, outcome, signal, error,
		       summary, bh_version, ci_job
		FROM pipeline_records
		WHERE repository = $1 AND run_key = $2
		ORDER BY started, received_at, position`, repository, runKey)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	detail := &PipelineRunDetail{Run: runs[0], Records: []PipelineRecord{}}
	for rows.Next() {
		var r PipelineRecord
		var summary []byte
		if err := rows.Scan(&r.Name, &r.RunID, &r.Command, &r.OmittedArgs, &r.Dir, &r.Started, &r.DurationMS,
			&r.ExitCode, &r.Outcome, &r.Signal, &r.Error, &summary, &r.BhVersion, &r.Job); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(summary, &r.Summary); err != nil {
			return nil, err
		}
		detail.Records = append(detail.Records, r)
	}
	return detail, rows.Err()
}

// PipelineStepStat summarises one step name over a repository's recent runs.
// A step's duration in a run is the sum of its records there (the directories
// of an --each run run one after another).
type PipelineStepStat struct {
	Name      string  `json:"name"`
	Runs      int     `json:"runs"`
	Failed    int     `json:"failed"`
	MedianMS  int64   `json:"medianMs"`
	P90MS     int64   `json:"p90Ms"`
	Durations []int64 `json:"durations"` // per run, oldest first
}

// PipelineStepStats returns per-step statistics over a repository's last
// `runs` runs, slowest (90th percentile) first.
func (s *Store) PipelineStepStats(ctx context.Context, repository string, runs int) ([]PipelineStepStat, error) {
	rows, err := s.pool.Query(ctx, `
		WITH recent AS (
			SELECT run_key, MIN(started) AS run_started
			FROM pipeline_records WHERE repository = $1
			GROUP BY run_key ORDER BY run_started DESC LIMIT $2
		), per_run AS (
			SELECT p.name, r.run_started, SUM(p.duration_ms)::BIGINT AS ms,
			       BOOL_OR(p.outcome IN ('failed', 'error')) AS failed
			FROM pipeline_records p JOIN recent r USING (run_key)
			WHERE p.repository = $1
			GROUP BY p.name, r.run_key, r.run_started
		)
		SELECT name, COUNT(*), COUNT(*) FILTER (WHERE failed),
		       PERCENTILE_CONT(0.5) WITHIN GROUP (ORDER BY ms)::BIGINT,
		       PERCENTILE_CONT(0.9) WITHIN GROUP (ORDER BY ms)::BIGINT,
		       ARRAY_AGG(ms ORDER BY run_started)
		FROM per_run
		GROUP BY name
		ORDER BY 5 DESC, name`, repository, runs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	stats := []PipelineStepStat{}
	for rows.Next() {
		var st PipelineStepStat
		if err := rows.Scan(&st.Name, &st.Runs, &st.Failed, &st.MedianMS, &st.P90MS, &st.Durations); err != nil {
			return nil, err
		}
		stats = append(stats, st)
	}
	return stats, rows.Err()
}

// PipelineRepositories lists the repositories with records, most recent first.
func (s *Store) PipelineRepositories(ctx context.Context) ([]string, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT repository FROM pipeline_records GROUP BY repository ORDER BY MAX(started) DESC, repository`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// PipelineActivity counts the runs that started since `since`, for the
// overview card.
type PipelineActivity struct {
	Runs      int
	Failed    int
	Slowest   string // the slowest step name in that period
	SlowestMS int64
}

func (s *Store) PipelineActivity(ctx context.Context, since time.Time) (PipelineActivity, error) {
	var a PipelineActivity
	err := s.pool.QueryRow(ctx, `
		WITH runs AS (
			SELECT BOOL_OR(outcome IN ('failed', 'error')) AS failed
			FROM pipeline_records
			GROUP BY repository, run_key
			HAVING MIN(started) >= $1
		)
		SELECT (SELECT COUNT(*) FROM runs), (SELECT COUNT(*) FROM runs WHERE failed),
		       COALESCE((SELECT name FROM pipeline_records WHERE started >= $1 ORDER BY duration_ms DESC LIMIT 1), ''),
		       COALESCE((SELECT MAX(duration_ms) FROM pipeline_records WHERE started >= $1), 0)`, since).
		Scan(&a.Runs, &a.Failed, &a.Slowest, &a.SlowestMS)
	return a, err
}

// PrunePipelineRecords deletes records that started more than retention ago.
func (s *Store) PrunePipelineRecords(ctx context.Context, retention time.Duration) (int64, error) {
	tag, err := s.pool.Exec(ctx, `DELETE FROM pipeline_records WHERE started < NOW() - make_interval(secs => $1)`,
		retention.Seconds())
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}
