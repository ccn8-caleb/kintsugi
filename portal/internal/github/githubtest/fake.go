// Package githubtest is a fake of the parts of GitHub's REST API the sync
// reads, for tests. Its answers follow GitHub's documented shapes.
package githubtest

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// Repo is one fake repository.
type Repo struct {
	DefaultBranch string
	Private       bool
	Branches      map[string]string // name → head SHA
	// Compare answers "base...head" → [ahead, behind]; missing pairs are 404.
	Compare  map[string][2]int
	Pulls    []Pull
	Reviews  map[int][]Review
	Runs     []Run
	Jobs     map[int64][]Job
	Statuses map[string]string // SHA → combined state
	Tags     []string          // newest first
	Releases []string          // tag names, newest first
	// Artifacts are each run's artifacts (run ID →).
	Artifacts map[int64][]Artifact
}

// Artifact is one run artifact. Its zip is served from Storage, as GitHub
// redirects downloads to its storage.
type Artifact struct {
	ID      int64
	Name    string
	Zip     []byte
	Size    int64 // reported size; 0 = len(Zip)
	Expired bool
}

type Pull struct {
	Number    int
	Title     string
	Author    string
	HeadRef   string
	HeadSHA   string
	HeadRepo  string // "" for a deleted fork
	BaseRef   string
	State     string // open or closed
	Draft     bool
	CreatedAt time.Time
	UpdatedAt time.Time
	ClosedAt  *time.Time
	MergedAt  *time.Time
}

type Review struct {
	User  string
	State string
}

type Run struct {
	ID         int64
	Name       string
	Event      string
	HeadSHA    string
	HeadBranch string
	HeadRepo   string
	Status     string
	Conclusion string
	StartedAt  time.Time
	UpdatedAt  time.Time
}

type Job struct {
	Name       string
	Status     string
	Conclusion string
}

// Server is a fake GitHub. Change Repos under Mu between syncs.
type Server struct {
	*httptest.Server
	Token string

	Mu    sync.Mutex
	Repos map[string]*Repo // OWNER/REPO →
	// Accessible lists /user/repos ("OWNER/REPO" and archived flag).
	Accessible map[string]bool
	// RateRemaining is sent as X-RateLimit-Remaining.
	RateRemaining int
	// Requests counts calls per path (without the query), and NotModified the 304s.
	Requests    map[string]int
	NotModified int
	// Fail answers paths with this prefix with the given status.
	FailPrefix string
	FailStatus int
	// Storage serves artifact zips at a different host name (localhost, where
	// the API is 127.0.0.1); StorageAuth is every Authorization header it got.
	Storage     *httptest.Server
	StorageAuth []string
	// Hook, when set, is called with each request before it's answered
	// (outside Mu), so a test can hold one request while others run.
	Hook func(r *http.Request)
}

// New starts a fake that accepts token as a bearer token.
func New(t *testing.T, token string) *Server {
	f := &Server{Token: token, Repos: map[string]*Repo{}, Accessible: map[string]bool{}, RateRemaining: 4999, Requests: map[string]int{}}
	f.Server = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.Close)
	f.Storage = httptest.NewServer(http.HandlerFunc(f.serveStorage))
	t.Cleanup(f.Storage.Close)
	return f
}

func (f *Server) serve(w http.ResponseWriter, r *http.Request) {
	f.Mu.Lock()
	hook := f.Hook
	f.Mu.Unlock()
	if hook != nil {
		hook(r)
	}
	f.Mu.Lock()
	defer f.Mu.Unlock()
	f.Requests[r.URL.Path]++
	w.Header().Set("X-RateLimit-Remaining", strconv.Itoa(f.RateRemaining))
	if r.Header.Get("Authorization") != "Bearer "+f.Token {
		http.Error(w, `{"message":"Bad credentials"}`, http.StatusUnauthorized)
		return
	}
	if f.FailPrefix != "" && strings.HasPrefix(r.URL.Path, f.FailPrefix) {
		http.Error(w, `{"message":"failing on purpose"}`, f.FailStatus)
		return
	}
	if m := artifactZipRe.FindStringSubmatch(r.URL.Path); m != nil {
		storage := strings.Replace(f.Storage.URL, "127.0.0.1", "localhost", 1)
		http.Redirect(w, r, storage+"/blob/"+m[2], http.StatusFound)
		return
	}
	body, next, status := f.answer(r)
	if status != http.StatusOK {
		http.Error(w, `{"message":"Not Found"}`, status)
		return
	}
	b, _ := json.Marshal(body)
	sum := sha256.Sum256(b)
	etag := `"` + hex.EncodeToString(sum[:8]) + `"`
	w.Header().Set("ETag", etag)
	if next != "" {
		w.Header().Set("Link", fmt.Sprintf(`<%s%s>; rel="next"`, f.URL, next))
	}
	if r.Header.Get("If-None-Match") == etag {
		f.NotModified++
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(b)
}

var artifactZipRe = regexp.MustCompile(`^/repos/([^/]+/[^/]+)/actions/artifacts/(\d+)/zip$`)

func (f *Server) serveStorage(w http.ResponseWriter, r *http.Request) {
	f.Mu.Lock()
	defer f.Mu.Unlock()
	if a := r.Header.Get("Authorization"); a != "" {
		f.StorageAuth = append(f.StorageAuth, a)
	}
	id, _ := strconv.ParseInt(strings.TrimPrefix(r.URL.Path, "/blob/"), 10, 64)
	for _, repo := range f.Repos {
		for _, arts := range repo.Artifacts {
			for _, a := range arts {
				if a.ID == id {
					w.Header().Set("Content-Type", "application/zip")
					_, _ = w.Write(a.Zip)
					return
				}
			}
		}
	}
	http.NotFound(w, r)
}

func (f *Server) answer(r *http.Request) (any, string, int) {
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	q := r.URL.Query()
	if r.URL.Path == "/user/repos" {
		var out []map[string]any
		names := make([]string, 0, len(f.Accessible))
		for n := range f.Accessible {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			out = append(out, map[string]any{"full_name": n, "archived": f.Accessible[n]})
		}
		return out, "", http.StatusOK
	}
	if len(parts) < 3 || parts[0] != "repos" {
		return nil, "", http.StatusNotFound
	}
	name := parts[1] + "/" + parts[2]
	repo, ok := f.Repos[name]
	if !ok {
		return nil, "", http.StatusNotFound
	}
	rest := parts[3:]
	switch {
	case len(rest) == 0:
		return map[string]any{"full_name": name, "html_url": "https://github.com/" + name,
			"default_branch": repo.DefaultBranch, "private": repo.Private, "archived": false}, "", http.StatusOK
	case rest[0] == "branches":
		out := []map[string]any{}
		for _, b := range sortedKeys(repo.Branches) {
			out = append(out, map[string]any{"name": b, "commit": map[string]any{"sha": repo.Branches[b]}, "protected": b == repo.DefaultBranch})
		}
		return out, "", http.StatusOK
	case rest[0] == "compare" && len(rest) >= 2:
		c, ok := repo.Compare[strings.Join(rest[1:], "/")]
		if !ok {
			return nil, "", http.StatusNotFound
		}
		return map[string]any{"ahead_by": c[0], "behind_by": c[1]}, "", http.StatusOK
	case rest[0] == "pulls" && len(rest) == 1:
		pulls := append([]Pull(nil), repo.Pulls...)
		sort.Slice(pulls, func(i, j int) bool { return pulls[i].UpdatedAt.After(pulls[j].UpdatedAt) })
		out := []map[string]any{}
		for _, p := range pulls {
			if q.Get("state") == "open" && p.State != "open" {
				continue
			}
			out = append(out, pullJSON(name, p))
		}
		return paginate(r, out)
	case rest[0] == "pulls" && len(rest) == 3 && rest[2] == "reviews":
		n, _ := strconv.Atoi(rest[1])
		out := []map[string]any{}
		for _, rv := range repo.Reviews[n] {
			out = append(out, map[string]any{"state": rv.State, "user": map[string]any{"login": rv.User}})
		}
		return out, "", http.StatusOK
	case rest[0] == "actions" && len(rest) == 2 && rest[1] == "runs":
		sha := q.Get("head_sha")
		runs := []map[string]any{}
		sorted := append([]Run(nil), repo.Runs...)
		sort.Slice(sorted, func(i, j int) bool { return sorted[i].StartedAt.After(sorted[j].StartedAt) })
		for _, run := range sorted {
			if run.HeadSHA != sha {
				continue
			}
			headRepo := run.HeadRepo
			if headRepo == "" {
				headRepo = name
			}
			var conclusion any
			if run.Conclusion != "" {
				conclusion = run.Conclusion
			}
			runs = append(runs, map[string]any{"id": run.ID, "run_number": run.ID % 1000, "name": run.Name, "event": run.Event, "head_sha": run.HeadSHA,
				"head_branch": run.HeadBranch, "status": run.Status, "conclusion": conclusion,
				"html_url":   fmt.Sprintf("https://github.com/%s/actions/runs/%d", name, run.ID),
				"created_at": run.StartedAt, "run_started_at": run.StartedAt, "updated_at": run.UpdatedAt,
				"head_repository": map[string]any{"full_name": headRepo}})
		}
		return map[string]any{"total_count": len(runs), "workflow_runs": runs}, "", http.StatusOK
	case rest[0] == "actions" && len(rest) == 4 && rest[1] == "runs" && rest[3] == "artifacts":
		id, _ := strconv.ParseInt(rest[2], 10, 64)
		arts := []map[string]any{}
		for _, a := range repo.Artifacts[id] {
			size := a.Size
			if size == 0 {
				size = int64(len(a.Zip))
			}
			arts = append(arts, map[string]any{"id": a.ID, "name": a.Name, "size_in_bytes": size, "expired": a.Expired})
		}
		return map[string]any{"total_count": len(arts), "artifacts": arts}, "", http.StatusOK
	case rest[0] == "actions" && len(rest) == 4 && rest[3] == "jobs":
		id, _ := strconv.ParseInt(rest[2], 10, 64)
		jobs := []map[string]any{}
		for _, j := range repo.Jobs[id] {
			jobs = append(jobs, map[string]any{"name": j.Name, "status": j.Status, "conclusion": j.Conclusion})
		}
		return map[string]any{"total_count": len(jobs), "jobs": jobs}, "", http.StatusOK
	case rest[0] == "commits" && len(rest) == 3 && rest[2] == "status":
		st, ok := repo.Statuses[rest[1]]
		if !ok {
			return map[string]any{"state": "pending", "total_count": 0}, "", http.StatusOK
		}
		return map[string]any{"state": st, "total_count": 1}, "", http.StatusOK
	case rest[0] == "tags":
		out := []map[string]any{}
		for _, t := range repo.Tags {
			out = append(out, map[string]any{"name": t})
		}
		return limit(out, q), "", http.StatusOK
	case rest[0] == "releases":
		out := []map[string]any{}
		for _, t := range repo.Releases {
			out = append(out, map[string]any{"tag_name": t})
		}
		return limit(out, q), "", http.StatusOK
	}
	return nil, "", http.StatusNotFound
}

func pullJSON(repo string, p Pull) map[string]any {
	var head any
	if p.HeadRepo != "" {
		head = map[string]any{"full_name": p.HeadRepo}
	}
	return map[string]any{"number": p.Number, "title": p.Title, "state": p.State, "draft": p.Draft,
		"user":       map[string]any{"login": p.Author},
		"head":       map[string]any{"ref": p.HeadRef, "sha": p.HeadSHA, "repo": head},
		"base":       map[string]any{"ref": p.BaseRef},
		"html_url":   fmt.Sprintf("https://github.com/%s/pull/%d", repo, p.Number),
		"created_at": p.CreatedAt, "updated_at": p.UpdatedAt, "closed_at": p.ClosedAt, "merged_at": p.MergedAt}
}

// paginate serves per_page items from page (GitHub's page numbers).
func paginate(r *http.Request, items []map[string]any) (any, string, int) {
	q := r.URL.Query()
	per, _ := strconv.Atoi(q.Get("per_page"))
	if per <= 0 {
		per = 30
	}
	page, _ := strconv.Atoi(q.Get("page"))
	if page <= 0 {
		page = 1
	}
	start := (page - 1) * per
	if start >= len(items) {
		return []map[string]any{}, "", http.StatusOK
	}
	end := min(start+per, len(items))
	next := ""
	if end < len(items) {
		q.Set("page", strconv.Itoa(page+1))
		next = r.URL.Path + "?" + q.Encode()
	}
	return items[start:end], next, http.StatusOK
}

func limit(items []map[string]any, q map[string][]string) []map[string]any {
	if v := q["per_page"]; len(v) == 1 {
		if n, _ := strconv.Atoi(v[0]); n > 0 && n < len(items) {
			return items[:n]
		}
	}
	return items
}

func sortedKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
