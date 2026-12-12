package github

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/ccn8-caleb/kintsugi/portal/internal/pipeline"
)

// Text from GitHub is capped before it's stored (design §5).
const (
	maxTitle = 300
	maxRef   = 255
)

// ReserveRequests: below this many requests left, a sync stops early, leaving
// room for syncs people ask for (design §4.4).
const ReserveRequests = 200

// Store keeps the synced copy (internal/db implements it).
type Store interface {
	GitHubState(ctx context.Context, repo string) (State, error)
	SaveGitHubSync(ctx context.Context, snap Snapshot) error
}

// State is what the last sync stored, so this one asks only for what changed.
type State struct {
	DefaultHead  string // the default branch's head at the last sync
	Branches     map[string]BranchState
	ReleaseHeads string // "master-sha development-sha" the unreleased count was taken at
	Unreleased   *int
	PullsSince   time.Time
	RunUpdated   map[int64]time.Time
	// RunsChecked are the runs whose artifacts were looked at for bh reports.
	RunsChecked map[int64]bool
}

// BranchState is a stored branch.
type BranchState struct {
	HeadSHA       string
	Ahead, Behind *int
}

// Snapshot is one repository's sync, for the store to save in one go.
// Parts a failed sync didn't reach are left out (their OK flag is false),
// and the store keeps what it had for them.
type Snapshot struct {
	Repo   RepoInfo
	RepoOK bool

	Branches   []Branch
	BranchesOK bool

	Pulls      []Pull
	PullsSince time.Time
	Runs       []Run
	// Imports are bh reports read from runs' artifacts, for Pipelines.
	Imports []Import

	Result Result
}

// Import is one bh-report artifact's records (design §6.2).
type Import struct {
	RunID    int64
	Artifact string
	Records  []pipeline.Record
}

// RepoInfo is the repository row.
type RepoInfo struct {
	FullName      string
	Source        string
	HTMLURL       string
	DefaultBranch string
	Private       bool
	Archived      bool
	LatestRelease string
	LatestTag     string
	Unreleased    *int
	ReleaseHeads  string
}

// Branch is one branch now.
type Branch struct {
	Name          string
	HeadSHA       string
	Protected     bool
	Ahead, Behind *int
}

// Pull is one pull request. ReviewKnown and CIKnown are false when this sync
// didn't read its reviews or checks; the store then keeps what it had.
type Pull struct {
	Number         int
	Title          string
	Author         string
	HeadRef        string
	HeadSHA        string
	HeadRepository string
	BaseRef        string
	Draft          bool
	State          string // open, closed, merged
	HTMLURL        string
	CreatedAt      time.Time
	UpdatedAt      time.Time
	ClosedAt       *time.Time
	MergedAt       *time.Time
	ReviewState    string
	ReviewKnown    bool
	CIState        string
	CIKnown        bool
}

// Run is one GitHub Actions workflow run. Jobs is nil when this sync didn't
// read them (the run hadn't changed); the store then keeps the stored jobs.
type Run struct {
	ID         int64
	Workflow   string
	Event      string
	HeadSHA    string
	HeadBranch string
	FromFork   bool
	Status     string
	Conclusion string
	HTMLURL    string
	StartedAt  time.Time
	UpdatedAt  time.Time
	Jobs       []Job
	RunNumber  int64
	// ArtifactsChecked: its artifacts were looked at for bh reports since it
	// last changed. PipelineRunKey is the Pipelines run imported from them
	// ('' keeps the stored one).
	ArtifactsChecked bool
	PipelineRunKey   string
}

// Job is one job of a run.
type Job struct {
	Name        string     `json:"name"`
	Status      string     `json:"status"`
	Conclusion  string     `json:"conclusion"`
	StartedAt   *time.Time `json:"startedAt,omitempty"`
	CompletedAt *time.Time `json:"completedAt,omitempty"`
}

// Result is how one repository's sync went.
type Result struct {
	Repository    string    `json:"repository"`
	StartedAt     time.Time `json:"startedAt"`
	Trigger       string    `json:"trigger"` // schedule or request
	Initial       bool      `json:"initial"` // nothing stored yet: this sync reads everything
	RequestedBy   string    `json:"-"`
	DurationMS    int64     `json:"durationMs"`
	Requests      int64     `json:"requests"`
	NotModified   int64     `json:"notModified"`   // of Requests, answered 304: free
	RateRemaining int64     `json:"rateRemaining"` // -1 when GitHub didn't say
	RateLimit     int64     `json:"rateLimit"`     // requests an hour; -1 when GitHub didn't say
	Pulls         int       `json:"pullRequests"`  // pull requests updated in the copy
	Runs          int       `json:"runs"`          // runs updated in the copy
	Error         string    `json:"error,omitempty"`
}

// Target is a repository and the source whose token reads it.
type Target struct {
	Repo   string
	Source string
}

// Syncer syncs the repositories its sources cover.
type Syncer struct {
	sources   []Source
	clients   map[string]*Client
	store     Store
	logger    *slog.Logger
	retention time.Duration
	now       func() time.Time

	locksMu sync.Mutex
	locks   map[string]*sync.Mutex
}

// NewSyncer makes a syncer with one client per source. hc may be nil.
func NewSyncer(sources []Source, apiURL string, hc *http.Client, store Store, logger *slog.Logger, retention time.Duration) (*Syncer, error) {
	s := &Syncer{sources: sources, clients: map[string]*Client{}, store: store, logger: logger,
		retention: retention, now: time.Now, locks: map[string]*sync.Mutex{}}
	for _, src := range sources {
		c, err := NewClient(apiURL, src.Token, hc)
		if err != nil {
			return nil, err
		}
		s.clients[src.Name] = c
	}
	return s, nil
}

// Targets lists the repositories to sync: each source's list, or every
// repository its token can read (minus exclude and archived ones). A
// repository two sources cover is read with the first one's token.
func (s *Syncer) Targets(ctx context.Context) ([]Target, error) {
	seen := map[string]bool{}
	var out []Target
	add := func(repo, source string) {
		key := strings.ToLower(repo)
		if !seen[key] {
			seen[key] = true
			out = append(out, Target{Repo: repo, Source: source})
		}
	}
	var errs []error
	for _, src := range s.sources {
		if !src.AllAccessible {
			for _, r := range src.Repositories {
				add(r, src.Name)
			}
			continue
		}
		repos, err := s.clients[src.Name].accessibleRepos(ctx)
		if err != nil {
			errs = append(errs, fmt.Errorf("source %s: %w", src.Name, err))
			continue
		}
		excluded := map[string]bool{}
		for _, e := range src.Exclude {
			excluded[strings.ToLower(e)] = true
		}
		for _, r := range repos {
			if !r.Archived && !excluded[strings.ToLower(r.FullName)] {
				add(r.FullName, src.Name)
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].Repo) < strings.ToLower(out[j].Repo) })
	return out, errors.Join(errs...)
}

// SyncAll syncs every target, one repository after another.
func (s *Syncer) SyncAll(ctx context.Context) ([]Result, error) {
	targets, err := s.Targets(ctx)
	if err != nil {
		s.logger.Error("github: listing repositories", "error", err)
	}
	var results []Result
	for _, t := range targets {
		if ctx.Err() != nil {
			break
		}
		results = append(results, s.syncRepo(ctx, t, "schedule", ""))
	}
	return results, err
}

// ErrNotCovered is returned for a repository no source covers.
var ErrNotCovered = errors.New("no GitHub source covers this repository")

// Sync syncs the named repositories now, for a person who asked (by).
func (s *Syncer) Sync(ctx context.Context, repos []string, by string) ([]Result, error) {
	targets, err := s.Targets(ctx)
	if err != nil && len(targets) == 0 {
		return nil, err
	}
	byName := map[string]Target{}
	for _, t := range targets {
		byName[strings.ToLower(t.Repo)] = t
	}
	var picked []Target
	if len(repos) == 0 {
		picked = targets
	}
	for _, r := range repos {
		t, ok := byName[strings.ToLower(r)]
		if !ok {
			return nil, fmt.Errorf("%w: %s", ErrNotCovered, r)
		}
		picked = append(picked, t)
	}
	results := make([]Result, 0, len(picked))
	for _, t := range picked {
		results = append(results, s.syncRepo(ctx, t, "request", by))
	}
	return results, nil
}

func (s *Syncer) lock(repo string) *sync.Mutex {
	s.locksMu.Lock()
	defer s.locksMu.Unlock()
	key := strings.ToLower(repo)
	if s.locks[key] == nil {
		s.locks[key] = &sync.Mutex{}
	}
	return s.locks[key]
}

// syncRepo syncs one repository and stores what it got, even when a step
// failed part way (design §4.3). One sync per repository at a time: a second
// caller waits for the first.
func (s *Syncer) syncRepo(ctx context.Context, t Target, trigger, by string) Result {
	mu := s.lock(t.Repo)
	mu.Lock()
	defer mu.Unlock()

	c := s.clients[t.Source]
	start := s.now()
	ctx, counts := WithCounts(ctx)
	snap := Snapshot{Repo: RepoInfo{FullName: t.Repo, Source: t.Source}}
	prev, err := s.store.GitHubState(ctx, t.Repo)
	if err == nil {
		err = s.collect(ctx, c, t.Repo, prev, &snap)
	}
	snap.Result = Result{
		Repository: t.Repo, StartedAt: start, Trigger: trigger, RequestedBy: by,
		DurationMS: s.now().Sub(start).Milliseconds(), Requests: counts.Requests(),
		NotModified: counts.NotModified(), RateRemaining: c.RateRemaining(), RateLimit: c.RateLimit(), Pulls: len(snap.Pulls), Runs: len(snap.Runs),
	}
	if err != nil {
		snap.Result.Error = err.Error()
	}
	snap.Result.Initial = prev.PullsSince.IsZero() && len(prev.Branches) == 0
	if serr := s.store.SaveGitHubSync(ctx, snap); serr != nil {
		s.logger.Error("github: saving sync", "repository", t.Repo, "error", serr)
		if snap.Result.Error == "" {
			snap.Result.Error = "the sync ran but couldn't be saved"
		}
	}
	if snap.Result.Error != "" {
		s.logger.Warn("github: sync failed", "repository", t.Repo, "error", snap.Result.Error)
	}
	return snap.Result
}

// collect fills snap step by step, stopping at the first error (design §4.3).
func (s *Syncer) collect(ctx context.Context, c *Client, repo string, prev State, snap *Snapshot) error {
	if err := s.checkRate(c); err != nil {
		return err
	}
	r, err := c.repo(ctx, repo)
	if err != nil {
		return err
	}
	info := &snap.Repo
	info.HTMLURL, info.DefaultBranch, info.Private, info.Archived = webURL(r.HTMLURL), r.DefaultBranch, r.Private, r.Archived
	info.Unreleased, info.ReleaseHeads = prev.Unreleased, prev.ReleaseHeads
	if info.LatestRelease, err = c.latestRelease(ctx, repo); err != nil {
		return err
	}
	if info.LatestTag, err = c.latestTag(ctx, repo); err != nil {
		return err
	}
	snap.RepoOK = true

	// Branches, with ahead/behind against the default branch for those
	// whose head (or the default branch's) moved.
	branches, err := c.branches(ctx, repo)
	if err != nil {
		return err
	}
	heads := map[string]string{}
	for _, b := range branches {
		heads[b.Name] = b.Commit.SHA
	}
	defaultMoved := heads[r.DefaultBranch] != prev.DefaultHead
	for _, b := range branches {
		br := Branch{Name: truncate(b.Name, maxRef), HeadSHA: b.Commit.SHA, Protected: b.Protected}
		old, had := prev.Branches[b.Name]
		switch {
		case b.Name == r.DefaultBranch:
			zero := 0
			br.Ahead, br.Behind = &zero, &zero
		case had && old.HeadSHA == b.Commit.SHA && !defaultMoved && old.Ahead != nil:
			br.Ahead, br.Behind = old.Ahead, old.Behind
		default:
			if err := s.checkRate(c); err != nil {
				return err
			}
			cmp, err := c.compare(ctx, repo, r.DefaultBranch, b.Name)
			if err != nil && !IsNotFound(err) { // 404: no common history
				return err
			}
			if err == nil {
				br.Ahead, br.Behind = &cmp.AheadBy, &cmp.BehindBy
			}
		}
		snap.Branches = append(snap.Branches, br)
	}
	snap.BranchesOK = true

	// What's waiting to be released: development ahead of master.
	if m, d := heads["master"], heads["development"]; m != "" && d != "" {
		if h := m + " " + d; h != prev.ReleaseHeads || prev.Unreleased == nil {
			cmp, err := c.compare(ctx, repo, "master", "development")
			if err != nil {
				return err
			}
			n := cmp.AheadBy
			info.Unreleased, info.ReleaseHeads = &n, h
		}
	} else {
		info.Unreleased, info.ReleaseHeads = nil, ""
	}

	// Pull requests updated since the last sync, plus every open one (its CI
	// moves without the pull request changing).
	since := prev.PullsSince
	if since.IsZero() {
		since = s.now().Add(-s.retention)
	}
	changed, err := c.pullsSince(ctx, repo, since, 10)
	if err != nil {
		return err
	}
	open, err := c.openPulls(ctx, repo)
	if err != nil {
		return err
	}
	newest := prev.PullsSince
	byNumber := map[int]apiPull{}
	isChanged := map[int]bool{}
	for _, p := range changed {
		byNumber[p.Number], isChanged[p.Number] = p, true
		if p.UpdatedAt.After(newest) {
			newest = p.UpdatedAt
		}
	}
	for _, p := range open {
		if _, ok := byNumber[p.Number]; !ok {
			byNumber[p.Number] = p
		}
	}
	numbers := make([]int, 0, len(byNumber))
	for n := range byNumber {
		numbers = append(numbers, n)
	}
	sort.Ints(numbers)
	runsSeen := map[int64]bool{}
	addRuns := func(runs []apiRun) error {
		for _, run := range runs {
			if runsSeen[run.ID] {
				continue
			}
			runsSeen[run.ID] = true
			rn, err := s.runFrom(ctx, c, repo, run, prev)
			if err != nil {
				return err
			}
			snap.Runs = append(snap.Runs, rn)
		}
		return nil
	}
	// Runs on the default and release branches' heads (pushes and merges).
	for _, name := range []string{r.DefaultBranch, "development", "master"} {
		sha := heads[name]
		if sha == "" {
			continue
		}
		runs, err := c.runsFor(ctx, repo, sha)
		if err != nil {
			return err
		}
		if err := addRuns(runs); err != nil {
			return err
		}
	}
	// Reviews and checks only for pull requests still in play: open, or
	// closed in the last week. Older ones (a first sync goes back a year)
	// are stored without them, to spare the rate limit.
	recent := s.now().Add(-7 * 24 * time.Hour)
	for _, n := range numbers {
		if err := s.checkRate(c); err != nil {
			return err
		}
		p := byNumber[n]
		pr := pullFrom(p)
		active := pr.State == "open" || (pr.ClosedAt != nil && pr.ClosedAt.After(recent))
		if isChanged[n] && active {
			reviews, err := c.reviews(ctx, repo, n)
			if err != nil {
				return err
			}
			pr.ReviewState, pr.ReviewKnown = reviewState(reviews), true
		}
		if pr.HeadSHA != "" && active {
			runs, err := c.runsFor(ctx, repo, pr.HeadSHA)
			if err != nil {
				return err
			}
			status, err := c.combinedStatus(ctx, repo, pr.HeadSHA)
			if err != nil && !IsNotFound(err) {
				return err
			}
			pr.CIState, pr.CIKnown = ciState(runs, status), true
			if err := addRuns(runs); err != nil {
				return err
			}
		}
		snap.Pulls = append(snap.Pulls, pr)
	}
	// Only now: a sync that stopped part way picks up from the old mark.
	snap.PullsSince = newest
	s.importReports(ctx, c, repo, snap)
	return nil
}

// Artifact import limits (design §6.2): a public repository's artifacts
// are untrusted.
const (
	maxArtifactZip     = 1 << 20 // compressed, as GitHub reports it and as downloaded
	maxArtifactJSON    = 2 << 20 // the report, uncompressed
	maxRunsCheckedSync = 20      // runs whose artifacts one sync looks at
	bhReportArtifact   = "bh-report"
)

// isReportArtifact: "bh-report", or "bh-report-<job>".
func isReportArtifact(name string) bool {
	return name == bhReportArtifact || strings.HasPrefix(name, bhReportArtifact+"-")
}

// importReports reads the bh reports in finished runs' artifacts, newest
// runs first, each run once. Runs from forks are skipped: anyone can make a
// pull request's workflow upload anything. A problem with one run is
// logged and doesn't fail the sync; a run whose artifacts couldn't be
// listed is tried again next time.
func (s *Syncer) importReports(ctx context.Context, c *Client, repo string, snap *Snapshot) {
	order := make([]int, 0, len(snap.Runs))
	for i, r := range snap.Runs {
		if !r.ArtifactsChecked && r.Status == "completed" && !r.FromFork {
			order = append(order, i)
		}
	}
	sort.SliceStable(order, func(a, b int) bool { return snap.Runs[order[a]].UpdatedAt.After(snap.Runs[order[b]].UpdatedAt) })
	if len(order) > maxRunsCheckedSync {
		order = order[:maxRunsCheckedSync]
	}
	for _, i := range order {
		if s.checkRate(c) != nil {
			return
		}
		run := &snap.Runs[i]
		arts, err := c.artifacts(ctx, repo, run.ID)
		if err != nil {
			s.logger.Warn("github: listing a run's artifacts", "repository", repo, "run", run.ID, "error", err)
			continue
		}
		run.ArtifactsChecked = true
		for _, a := range arts {
			if !isReportArtifact(a.Name) || a.Expired {
				continue
			}
			records, err := s.readReport(ctx, c, repo, a)
			if err != nil {
				s.logger.Warn("github: bh report not imported", "repository", repo, "run", run.ID, "artifact", a.Name, "error", err)
				continue
			}
			snap.Imports = append(snap.Imports, Import{RunID: run.ID, Artifact: a.Name, Records: records})
			if len(records) > 0 && run.PipelineRunKey == "" {
				run.PipelineRunKey = records[0].RunKey()
			}
		}
	}
}

// readReport downloads one bh-report artifact and checks it as uploads are
// checked: a zip holding exactly one .json file, within the size limits.
func (s *Syncer) readReport(ctx context.Context, c *Client, repo string, a apiArtifact) ([]pipeline.Record, error) {
	if a.Size > maxArtifactZip {
		return nil, fmt.Errorf("%d bytes compressed, more than %d", a.Size, maxArtifactZip)
	}
	zipped, err := c.artifactZip(ctx, repo, a.ID, maxArtifactZip)
	if err != nil {
		return nil, err
	}
	zr, err := zip.NewReader(bytes.NewReader(zipped), int64(len(zipped)))
	if err != nil {
		return nil, fmt.Errorf("not a zip: %w", err)
	}
	if len(zr.File) != 1 || !strings.HasSuffix(zr.File[0].Name, ".json") || zr.File[0].FileInfo().IsDir() {
		return nil, errors.New("the zip must hold exactly one .json file")
	}
	f := zr.File[0]
	if f.UncompressedSize64 > maxArtifactJSON {
		return nil, fmt.Errorf("%d bytes uncompressed, more than %d", f.UncompressedSize64, maxArtifactJSON)
	}
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	data, err := io.ReadAll(io.LimitReader(rc, maxArtifactJSON+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxArtifactJSON {
		return nil, fmt.Errorf("more than %d bytes uncompressed", maxArtifactJSON)
	}
	return pipeline.Parse(data, s.now())
}

func (s *Syncer) checkRate(c *Client) error {
	if left := c.RateRemaining(); left >= 0 && left < ReserveRequests {
		return fmt.Errorf("stopped early: %d GitHub requests left this hour, kept for syncs people ask for", left)
	}
	return nil
}

func (s *Syncer) runFrom(ctx context.Context, c *Client, repo string, r apiRun, prev State) (Run, error) {
	rn := Run{
		ID: r.ID, Workflow: truncate(r.Name, maxRef), Event: r.Event, HeadSHA: r.HeadSHA,
		HeadBranch: truncate(r.HeadBranch, maxRef), Status: r.Status, Conclusion: r.Conclusion,
		HTMLURL: webURL(r.HTMLURL), StartedAt: r.RunStartedAt, UpdatedAt: r.UpdatedAt, RunNumber: r.RunNumber,
		FromFork: r.HeadRepository != nil && !strings.EqualFold(r.HeadRepository.FullName, repo),
	}
	if rn.StartedAt.IsZero() {
		rn.StartedAt = r.CreatedAt
	}
	old, ok := prev.RunUpdated[r.ID]
	unchanged := ok && old.Equal(r.UpdatedAt)
	// A re-run keeps its ID but changes, and may upload new reports.
	rn.ArtifactsChecked = unchanged && prev.RunsChecked[r.ID]
	if unchanged {
		return rn, nil // unchanged: keep the stored jobs
	}
	jobs, err := c.jobs(ctx, repo, r.ID)
	if err != nil {
		return rn, err
	}
	rn.Jobs = []Job{}
	for _, j := range jobs.Jobs {
		rn.Jobs = append(rn.Jobs, Job{Name: truncate(j.Name, maxRef), Status: j.Status, Conclusion: j.Conclusion, StartedAt: j.StartedAt, CompletedAt: j.CompletedAt})
	}
	return rn, nil
}

// webURL keeps a link GitHub gave only if it's an absolute http(s) URL: the
// page renders it as a link, so nothing else (javascript:, data:) is kept.
func webURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || len(raw) > 2048 {
		return ""
	}
	return raw
}

func pullFrom(p apiPull) Pull {
	pr := Pull{
		Number: p.Number, Title: truncate(p.Title, maxTitle), Author: truncate(p.User.Login, 100),
		HeadRef: truncate(p.Head.Ref, maxRef), HeadSHA: p.Head.SHA, BaseRef: truncate(p.Base.Ref, maxRef),
		Draft: p.Draft, State: p.State, HTMLURL: webURL(p.HTMLURL),
		CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt, ClosedAt: p.ClosedAt, MergedAt: p.MergedAt,
	}
	if p.Head.Repo != nil {
		pr.HeadRepository = p.Head.Repo.FullName
	}
	if p.MergedAt != nil {
		pr.State = "merged"
	} else if pr.State != "open" {
		pr.State = "closed"
	}
	return pr
}

// reviewState is the pull request's review outcome: each reviewer's latest
// approval or change request counts, and a dismissal clears theirs.
func reviewState(reviews []apiReview) string {
	latest := map[string]string{}
	commented := false
	for _, r := range reviews {
		who := ""
		if r.User != nil {
			who = r.User.Login
		}
		switch r.State {
		case "APPROVED", "CHANGES_REQUESTED":
			latest[who] = r.State
		case "DISMISSED":
			delete(latest, who)
		case "COMMENTED":
			commented = true
		}
	}
	approved := false
	for _, st := range latest {
		if st == "CHANGES_REQUESTED" {
			return "changes_requested"
		}
		approved = true
	}
	switch {
	case approved:
		return "approved"
	case commented:
		return "commented"
	}
	return ""
}

// ciState sums up a commit's checks: the latest run of each workflow (runs
// come newest first), and commit statuses from CI outside Actions. Any
// failure wins, then anything still running, then success.
func ciState(runs []apiRun, status apiStatus) string {
	seen := map[string]bool{}
	failed, pending, passed := false, false, false
	for _, r := range runs {
		key := r.Name + "\x00" + r.Event
		if seen[key] {
			continue
		}
		seen[key] = true
		switch {
		case r.Status != "completed":
			pending = true
		case r.Conclusion == "success" || r.Conclusion == "neutral" || r.Conclusion == "skipped":
			passed = true
		default: // failure, cancelled, timed_out, action_required, startup_failure, stale
			failed = true
		}
	}
	if status.TotalCount > 0 {
		switch status.State {
		case "success":
			passed = true
		case "pending":
			pending = true
		default:
			failed = true
		}
	}
	switch {
	case failed:
		return "failure"
	case pending:
		return "pending"
	case passed:
		return "success"
	}
	return ""
}
