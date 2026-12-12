package server

import (
	"context"
	"errors"
	"fmt"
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
// interval (GITHUB_SYNC_INTERVAL, or Settings → GitHub). The wait restarts
// when an admin changes the interval; 0 waits for a change.
func (s *Server) runGitHubSync(ctx context.Context) {
	if s.github == nil {
		return
	}
	s.loadGitHubInterval(ctx)
	wait, synced := time.Minute, false
	for {
		var tick <-chan time.Time
		var timer *time.Timer
		if s.githubInterval.Load() > 0 {
			timer = time.NewTimer(wait)
			tick = timer.C
		}
		select {
		case <-ctx.Done():
			if timer != nil {
				timer.Stop()
			}
			return
		case <-s.githubWake:
			if timer != nil {
				timer.Stop()
			}
			if synced { // else the first sync stays a minute after start
				wait = time.Duration(s.githubInterval.Load()) * time.Minute
			}
			continue
		case <-tick:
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
		wait, synced = time.Duration(s.githubInterval.Load())*time.Minute, true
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
		"syncIntervalMinutes": s.githubInterval.Load(), // the admin setting, or GITHUB_SYNC_INTERVAL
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

// ---- Settings → GitHub: the sync interval against the rate limit ----------------

const githubIntervalKey = "github_sync_interval"

// maxGitHubInterval is the longest interval: a day.
const maxGitHubInterval = 24 * 60

// Until GitHub has answered a sync, the estimate assumes its documented
// limit for a personal access token, and this many counted requests per
// repository per sync (a first sync of a small repository; later ones are
// mostly free 304s).
const (
	assumedRateLimit       = 5000
	assumedRequestsPerRepo = 15
)

type githubIntervalSetting struct {
	Minutes int `json:"minutes"`
}

// loadGitHubInterval applies the admin's saved interval, if any.
func (s *Server) loadGitHubInterval(ctx context.Context) {
	var v githubIntervalSetting
	found, err := s.store.Setting(ctx, githubIntervalKey, &v)
	if err != nil {
		s.logger.Error("github: reading the sync interval setting", "error", err)
		return
	}
	if found && v.Minutes >= 0 && v.Minutes <= maxGitHubInterval {
		s.githubInterval.Store(int64(v.Minutes))
	}
}

// githubBudget is one source's estimated cost per sync, which the settings
// page multiplies by syncs an hour and holds against the token's limit.
type githubBudget struct {
	Source       string `json:"source"`
	Repositories int    `json:"repositories"`
	// Measured is how many of them have syncs to average; the others are
	// assumed to cost what the measured ones do (or assumedRequestsPerRepo).
	Measured int `json:"measured"`
	// FirstSyncsOnly: some measured repositories have only had their first
	// sync, which reads everything, so the estimate is high.
	FirstSyncsOnly int `json:"firstSyncsOnly"`
	// CountedPerSync: requests GitHub counts per sync of every repository
	// (304s excluded). WorstPerSync: if every answer had changed.
	CountedPerSync float64 `json:"countedPerSync"`
	WorstPerSync   float64 `json:"worstPerSync"`
	RateLimit      int64   `json:"rateLimit"`
	RateLimitSeen  bool    `json:"rateLimitSeen"`
}

// hourly is the source's counted requests an hour at interval minutes.
func (b githubBudget) hourly(minutes int) float64 {
	if minutes <= 0 {
		return 0
	}
	return b.CountedPerSync * 60 / float64(minutes)
}

// usable is the part of the limit scheduled syncs may use: the rest is kept
// for syncs people ask for.
func (b githubBudget) usable() float64 { return float64(b.RateLimit - github.ReserveRequests) }

func (s *Server) githubBudgets(ctx context.Context) ([]githubBudget, error) {
	costs, err := s.store.GitHubSyncCosts(ctx)
	if err != nil {
		return nil, err
	}
	bySource := map[string][]db.GitHubSyncCost{}
	for _, c := range costs {
		bySource[c.Source] = append(bySource[c.Source], c)
	}
	out := []githubBudget{}
	for _, src := range s.cfg.GitHubSources {
		b := githubBudget{Source: src.Name, RateLimit: assumedRateLimit}
		listed := map[string]bool{}
		for _, r := range src.Repositories {
			listed[strings.ToLower(r)] = true
		}
		var counted, worst float64
		for _, c := range bySource[src.Name] {
			if !src.AllAccessible && !listed[strings.ToLower(c.Repository)] {
				continue // no longer in the list
			}
			if src.AllAccessible {
				b.Repositories++
			}
			if c.RateLimit > 0 {
				b.RateLimit, b.RateLimitSeen = c.RateLimit, true
			}
			if c.Syncs > 0 {
				b.Measured++
				if c.OnlyInitial {
					b.FirstSyncsOnly++
				}
				counted += c.Counted
				worst += c.Total
			}
		}
		if !src.AllAccessible {
			b.Repositories = len(src.Repositories)
		}
		perCounted, perWorst := float64(assumedRequestsPerRepo), float64(assumedRequestsPerRepo)
		if b.Measured > 0 {
			perCounted, perWorst = counted/float64(b.Measured), worst/float64(b.Measured)
		}
		unmeasured := float64(b.Repositories - b.Measured)
		b.CountedPerSync = counted + unmeasured*perCounted
		b.WorstPerSync = worst + unmeasured*perWorst
		out = append(out, b)
	}
	return out, nil
}

func (s *Server) githubSyncSettings(ctx context.Context) (map[string]any, error) {
	budgets, err := s.githubBudgets(ctx)
	if err != nil {
		return nil, err
	}
	var saved githubIntervalSetting
	fromSetting, err := s.store.Setting(ctx, githubIntervalKey, &saved)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"enabled":         s.github != nil,
		"intervalMinutes": s.githubInterval.Load(),
		"defaultMinutes":  int(s.cfg.GitHubSyncInterval / time.Minute),
		"fromSetting":     fromSetting,
		"maxMinutes":      maxGitHubInterval,
		"reserve":         github.ReserveRequests,
		"sources":         budgets,
	}, nil
}

// handleGetGitHubSyncSettings returns the sync interval and each source's
// estimated cost, for the slider.
func (s *Server) handleGetGitHubSyncSettings(w http.ResponseWriter, r *http.Request) {
	resp, err := s.githubSyncSettings(r.Context())
	if err != nil {
		s.serverError(w, "load GitHub sync settings", err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

// handleSetGitHubSyncSettings sets the interval ({"intervalMinutes": n}, 0 =
// schedule off) or returns to GITHUB_SYNC_INTERVAL ({"intervalMinutes": null}).
// An interval whose estimate goes over a token's usable limit is refused.
func (s *Server) handleSetGitHubSyncSettings(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IntervalMinutes *int `json:"intervalMinutes"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "body must be {\"intervalMinutes\": minutes} or {\"intervalMinutes\": null}")
		return
	}
	minutes := int(s.cfg.GitHubSyncInterval / time.Minute)
	if req.IntervalMinutes != nil {
		minutes = *req.IntervalMinutes
	}
	if minutes < 0 || minutes > maxGitHubInterval {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("the interval must be 0 (off) to %d minutes", maxGitHubInterval))
		return
	}
	budgets, err := s.githubBudgets(r.Context())
	if err != nil {
		s.serverError(w, "estimate GitHub requests", err)
		return
	}
	for _, b := range budgets {
		if h := b.hourly(minutes); h > b.usable() {
			writeError(w, http.StatusBadRequest, fmt.Sprintf(
				"every %d minutes, source %q would use about %.0f requests an hour, more than the %.0f its token can spare (%d an hour, %d kept for syncs people ask for)",
				minutes, b.Source, h, b.usable(), b.RateLimit, github.ReserveRequests))
			return
		}
	}
	actor := userFrom(r).Email
	before := s.githubInterval.Load()
	if req.IntervalMinutes == nil {
		err = s.store.DeleteSetting(r.Context(), githubIntervalKey)
	} else {
		err = s.store.SetSetting(r.Context(), githubIntervalKey, githubIntervalSetting{Minutes: minutes}, actor)
	}
	if err != nil {
		s.serverError(w, "save GitHub sync interval", err)
		return
	}
	s.githubInterval.Store(int64(minutes))
	select {
	case s.githubWake <- struct{}{}:
	default:
	}
	s.recordAudit(r, actor, "settings.github_sync_interval", "portal", "all",
		map[string]any{"from": before, "to": minutes, "default": req.IntervalMinutes == nil})
	resp, err := s.githubSyncSettings(r.Context())
	if err != nil {
		s.serverError(w, "load GitHub sync settings", err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

// pullRequestsCard sums up the synced repositories for the Overview.
func pullRequestsCard(repos []db.GitHubRepository, enabled bool, card *Card) {
	if len(repos) == 0 {
		card.Value = "—"
		card.Detail = "No repositories synced yet"
		if !enabled {
			card.Detail = "GitHub sync is off · set GITHUB_SOURCES_FILE"
		}
		return
	}
	open, failing, unreleased, syncErrors := 0, 0, 0, 0
	for _, r := range repos {
		open += r.OpenPullRequests
		failing += r.FailingPullRequests
		if r.UnreleasedCommits != nil && *r.UnreleasedCommits > 0 {
			unreleased++
		}
		if r.SyncError != "" {
			syncErrors++
		}
	}
	card.Value = strconv.Itoa(open)
	card.Meter = countMeter(open, failing)
	parts := []string{plural(len(repos), "repository", "repositories")}
	switch {
	case failing > 0:
		parts = append(parts, fmt.Sprintf("%d failing CI", failing))
		card.Tone = "fail"
	case open > 0:
		card.Tone = "ok"
	}
	if unreleased > 0 {
		parts = append(parts, fmt.Sprintf("%d with work to release", unreleased))
	}
	if syncErrors > 0 {
		parts = append(parts, plural(syncErrors, "sync error", "sync errors"))
		if card.Tone != "fail" {
			card.Tone = "warn"
		}
	}
	card.Detail = strings.Join(parts, " · ")
}
