package server

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/ccn8-caleb/kintsugi/portal/internal/db"
	"github.com/ccn8-caleb/kintsugi/portal/internal/pipeline"
)

// maxPipelineReportBytes caps an uploaded bh report: 5,000 records of a few
// hundred bytes each, with room to spare.
const maxPipelineReportBytes = 8 << 20

// stepStatRuns is how many of a repository's recent runs the step statistics cover.
const stepStatRuns = 30

// handleCLIPipelineReport stores a bh run report (`bh run --report`) uploaded
// with `kintsugi-audit upload-bh-report`, for the repository named in
// ?repository=OWNER/REPO (bh's records don't name one).
func (s *Server) handleCLIPipelineReport(w http.ResponseWriter, r *http.Request) {
	repo := r.URL.Query().Get("repository")
	if !pipeline.ValidRepository(repo) {
		writeError(w, http.StatusBadRequest, "repository must be OWNER/REPO (letters, digits, '.', '_', '-')")
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxPipelineReportBytes))
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeError(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("report is larger than %d MiB", maxPipelineReportBytes>>20))
			return
		}
		writeError(w, http.StatusBadRequest, "could not read the report")
		return
	}
	records, err := pipeline.Parse(data, time.Now())
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	added, skipped, err := s.store.SavePipelineRecords(r.Context(), db.PipelineUpload{
		Repository: repo, Via: "upload", Actor: s.cfg.AdminEmail, Records: records,
	})
	if err != nil {
		s.serverError(w, "save pipeline records", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "recorded", "repository": repo, "records": len(records), "added": added, "skipped": skipped,
	})
}

// handleListPipelines returns pipeline runs, newest first, and the
// repositories that have any. Query: repository, ref, outcome=failed,
// before (RFC 3339, for the next page), limit.
func (s *Server) handleListPipelines(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	query := db.PipelineRunQuery{Repository: q.Get("repository"), Ref: q.Get("ref"), FailedOnly: q.Get("outcome") == "failed", Limit: 50}
	if query.Repository != "" && !pipeline.ValidRepository(query.Repository) {
		writeError(w, http.StatusBadRequest, "invalid repository")
		return
	}
	if len(query.Ref) > 200 {
		writeError(w, http.StatusBadRequest, "ref is too long")
		return
	}
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 200 {
			writeError(w, http.StatusBadRequest, "limit must be 1 to 200")
			return
		}
		query.Limit = n
	}
	if v := q.Get("before"); v != "" {
		t, err := time.Parse(time.RFC3339Nano, v)
		if err != nil {
			writeError(w, http.StatusBadRequest, "before must be an RFC 3339 time")
			return
		}
		query.Before = t
	}
	runs, err := s.store.ListPipelineRuns(r.Context(), query)
	if err != nil {
		s.serverError(w, "list pipeline runs", err)
		return
	}
	repos, err := s.store.PipelineRepositories(r.Context())
	if err != nil {
		s.serverError(w, "list pipeline repositories", err)
		return
	}
	var next *string
	if len(runs) == query.Limit {
		v := runs[len(runs)-1].Started.Format(time.RFC3339Nano)
		next = &v
	}
	writeJSON(w, http.StatusOK, map[string]any{"runs": runs, "repositories": repos, "next": next})
}

// handleGetPipelineRun returns one run (?repository=&key=) with its records.
func (s *Server) handleGetPipelineRun(w http.ResponseWriter, r *http.Request) {
	repo, key := r.URL.Query().Get("repository"), r.URL.Query().Get("key")
	if !pipeline.ValidRepository(repo) || key == "" || len(key) > 300 {
		writeError(w, http.StatusBadRequest, "repository and key are required")
		return
	}
	detail, err := s.store.GetPipelineRun(r.Context(), repo, key)
	if err != nil {
		s.serverError(w, "get pipeline run", err)
		return
	}
	if detail == nil {
		writeError(w, http.StatusNotFound, "no such pipeline run")
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

// handlePipelineSteps returns each step's duration and failures over a
// repository's recent runs (?repository=).
func (s *Server) handlePipelineSteps(w http.ResponseWriter, r *http.Request) {
	repo := r.URL.Query().Get("repository")
	if !pipeline.ValidRepository(repo) {
		writeError(w, http.StatusBadRequest, "repository is required")
		return
	}
	stats, err := s.store.PipelineStepStats(r.Context(), repo, stepStatRuns)
	if err != nil {
		s.serverError(w, "pipeline step stats", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"repository": repo, "runs": stepStatRuns, "steps": stats})
}

// pipelinesCard fills the "pipelines" overview card: runs in the last 7 days.
func pipelinesCard(a db.PipelineActivity, card *Card) {
	if a.Runs == 0 {
		card.Value, card.Detail = "0", "No runs in 7 days · upload with kintsugi-audit upload-bh-report"
		return
	}
	card.Value = strconv.Itoa(a.Runs)
	card.Meter = countMeter(a.Runs, a.Failed)
	if a.Failed > 0 {
		card.Detail, card.Tone = fmt.Sprintf("%d failed", a.Failed), "fail"
	} else {
		card.Detail, card.Tone = "none failed", "ok"
	}
	if a.Slowest != "" {
		card.Subject = &Subject{"Slowest step", a.Slowest, stepDuration(a.SlowestMS)}
	}
}

// stepDuration formats a step's duration: 0.4s, 12.3s, 4m 05s, 1h 02m.
func stepDuration(ms int64) string {
	d := time.Duration(ms) * time.Millisecond
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%.1fs", d.Seconds())
	case d < time.Hour:
		return fmt.Sprintf("%dm %02ds", int(d.Minutes()), int(d.Seconds())%60)
	}
	return fmt.Sprintf("%dh %02dm", int(d.Hours()), int(d.Minutes())%60)
}
