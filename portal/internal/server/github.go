package server

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/ccn8-caleb/kintsugi/portal/internal/db"
	"github.com/ccn8-caleb/kintsugi/portal/internal/github"
)

// GitHub sync (decision 006, docs/design/github-repositories.md §4).

const (
	// githubSyncWait is how long POST /api/v1/github/sync waits for the
	// sync before answering 202 (it carries on in the background).
	githubSyncWait = 60 * time.Second
	// githubSyncTimeout bounds one requested or scheduled sync.
	githubSyncTimeout = 10 * time.Minute
	// maxSyncRepositories caps the repositories one request names.
	maxSyncRepositories = 50
)

const githubOffMessage = "GitHub sync is off: set GITHUB_SOURCES_FILE (see portal/.env.example)"

// runGitHubSync syncs every repository a minute after start, then every
// GITHUB_SYNC_INTERVAL.
func (s *Server) runGitHubSync(ctx context.Context) {
	if s.github == nil || s.cfg.GitHubSyncInterval <= 0 {
		return
	}
	timer := time.NewTimer(time.Minute)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		syncCtx, cancel := context.WithTimeout(ctx, githubSyncTimeout)
		results, err := s.github.SyncAll(syncCtx)
		cancel()
		failed := 0
		for _, r := range results {
			if r.Error != "" {
				failed++
			}
		}
		if err != nil || failed > 0 {
			s.logger.Warn("github: scheduled sync finished with errors", "repositories", len(results), "failed", failed)
		} else {
			s.logger.Info("github: scheduled sync finished", "repositories", len(results))
		}
		timer.Reset(s.cfg.GitHubSyncInterval)
	}
}

type githubSyncRequest struct {
	Repositories []string `json:"repositories"`
}

// handleGitHubSync syncs the named repositories (all when none are named)
// now. It answers with each repository's result when the sync finishes
// within githubSyncWait, else 202 while it carries on.
func (s *Server) handleGitHubSync(w http.ResponseWriter, r *http.Request) {
	if s.github == nil {
		writeError(w, http.StatusConflict, githubOffMessage)
		return
	}
	var req githubSyncRequest
	if err := decodeJSON(w, r, &req); err != nil && !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "body must be {\"repositories\": [\"OWNER/REPO\", ...]} or empty")
		return
	}
	if len(req.Repositories) > maxSyncRepositories {
		writeError(w, http.StatusBadRequest, "at most "+strconv.Itoa(maxSyncRepositories)+" repositories per request")
		return
	}
	for _, repo := range req.Repositories {
		if !github.ValidRepo(repo) {
			writeError(w, http.StatusBadRequest, "repositories must be OWNER/REPO")
			return
		}
	}
	user := userFrom(r)
	target := strings.Join(req.Repositories, ",")
	if target == "" {
		target = "all"
	}
	s.recordAudit(r, user.Email, "github.sync_requested", target, "all", map[string]any{"repositories": req.Repositories})

	type outcome struct {
		results []github.Result
		err     error
	}
	done := make(chan outcome, 1)
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), githubSyncTimeout)
	go func() {
		defer cancel()
		results, err := s.github.Sync(ctx, req.Repositories, user.Email)
		done <- outcome{results, err}
	}()
	select {
	case o := <-done:
		switch {
		case errors.Is(o.err, github.ErrNotCovered):
			writeError(w, http.StatusBadRequest, o.err.Error())
		case o.err != nil:
			s.logger.Error("github: requested sync", "error", o.err)
			writeError(w, http.StatusBadGateway, "couldn't list the repositories to sync; see the portal log")
		default:
			writeJSON(w, http.StatusOK, map[string]any{"status": "done", "results": o.results})
		}
	case <-time.After(githubSyncWait):
		writeJSON(w, http.StatusAccepted, map[string]any{"status": "running",
			"message": "the sync is still running; its results will show on the repositories when it finishes"})
	}
}

// handleListGitHubRepositories lists the synced repositories.
func (s *Server) handleListGitHubRepositories(w http.ResponseWriter, r *http.Request) {
	repos, err := s.store.ListGitHubRepositories(r.Context())
	if err != nil {
		s.serverError(w, "list GitHub repositories", err)
		return
	}
	resp := map[string]any{
		"enabled":             s.github != nil,
		"syncIntervalMinutes": int(s.cfg.GitHubSyncInterval / time.Minute),
		"repositories":        repos,
	}
	if s.github == nil {
		resp["message"] = githubOffMessage
	}
	writeJSON(w, http.StatusOK, resp)
}

// handleGetGitHubRepository returns one repository with its branches, pull
// requests, runs and recent syncs.
func (s *Server) handleGetGitHubRepository(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("owner") + "/" + r.PathValue("repo")
	if !github.ValidRepo(name) {
		writeError(w, http.StatusBadRequest, "invalid repository")
		return
	}
	detail, err := s.store.GetGitHubRepository(r.Context(), name)
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "repository not synced")
		return
	}
	if err != nil {
		s.serverError(w, "get GitHub repository", err)
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

// handleListGitHubPullRequests lists pull requests, most recently updated
// first. Query: state (open, closed, merged), since (RFC 3339), repository,
// limit (1–500).
func (s *Server) handleListGitHubPullRequests(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	query := db.GitHubPullQuery{State: q.Get("state"), Repository: q.Get("repository")}
	switch query.State {
	case "", "open", "closed", "merged":
	default:
		writeError(w, http.StatusBadRequest, "state must be open, closed or merged")
		return
	}
	if query.Repository != "" && !github.ValidRepo(query.Repository) {
		writeError(w, http.StatusBadRequest, "invalid repository")
		return
	}
	if v := q.Get("since"); v != "" {
		t, err := time.Parse(time.RFC3339, v)
		if err != nil {
			writeError(w, http.StatusBadRequest, "since must be an RFC 3339 time")
			return
		}
		query.Since = t
	}
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 500 {
			writeError(w, http.StatusBadRequest, "limit must be 1 to 500")
			return
		}
		query.Limit = n
	}
	pulls, err := s.store.ListGitHubPullRequests(r.Context(), query)
	if err != nil {
		s.serverError(w, "list GitHub pull requests", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"pullRequests": pulls})
}
