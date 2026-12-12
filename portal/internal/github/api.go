package github

import (
	"context"
	"fmt"
	"net/url"
	"time"
)

// The parts of GitHub's answers the sync reads. Everything else is ignored.

type apiRepo struct {
	FullName      string `json:"full_name"`
	HTMLURL       string `json:"html_url"`
	DefaultBranch string `json:"default_branch"`
	Private       bool   `json:"private"`
	Archived      bool   `json:"archived"`
}

type apiBranch struct {
	Name   string `json:"name"`
	Commit struct {
		SHA string `json:"sha"`
	} `json:"commit"`
	Protected bool `json:"protected"`
}

type apiCompare struct {
	AheadBy  int `json:"ahead_by"`
	BehindBy int `json:"behind_by"`
}

type apiPull struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	State  string `json:"state"`
	Draft  bool   `json:"draft"`
	User   struct {
		Login string `json:"login"`
	} `json:"user"`
	Head struct {
		Ref  string `json:"ref"`
		SHA  string `json:"sha"`
		Repo *struct {
			FullName string `json:"full_name"`
		} `json:"repo"` // null when the fork was deleted
	} `json:"head"`
	Base struct {
		Ref string `json:"ref"`
	} `json:"base"`
	HTMLURL   string     `json:"html_url"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
	ClosedAt  *time.Time `json:"closed_at"`
	MergedAt  *time.Time `json:"merged_at"`
}

type apiReview struct {
	State string `json:"state"`
	User  *struct {
		Login string `json:"login"`
	} `json:"user"`
}

type apiRuns struct {
	WorkflowRuns []apiRun `json:"workflow_runs"`
}

type apiRun struct {
	ID             int64     `json:"id"`
	RunNumber      int64     `json:"run_number"`
	Name           string    `json:"name"`
	Event          string    `json:"event"`
	HeadSHA        string    `json:"head_sha"`
	HeadBranch     string    `json:"head_branch"`
	Status         string    `json:"status"`
	Conclusion     string    `json:"conclusion"`
	HTMLURL        string    `json:"html_url"`
	CreatedAt      time.Time `json:"created_at"`
	RunStartedAt   time.Time `json:"run_started_at"`
	UpdatedAt      time.Time `json:"updated_at"`
	HeadRepository *struct {
		FullName string `json:"full_name"`
	} `json:"head_repository"`
}

type apiJobs struct {
	Jobs []struct {
		Name        string     `json:"name"`
		Status      string     `json:"status"`
		Conclusion  string     `json:"conclusion"`
		StartedAt   *time.Time `json:"started_at"`
		CompletedAt *time.Time `json:"completed_at"`
	} `json:"jobs"`
}

type apiStatus struct {
	State      string `json:"state"` // success, pending, failure, error
	TotalCount int    `json:"total_count"`
}

type apiTag struct {
	Name string `json:"name"`
}

type apiRelease struct {
	TagName string `json:"tag_name"`
}

type apiUserRepo struct {
	FullName string `json:"full_name"`
	Archived bool   `json:"archived"`
}

func repoPath(repo string) string { return "/repos/" + repo }

func (c *Client) repo(ctx context.Context, repo string) (apiRepo, error) {
	var r apiRepo
	_, err := c.get(ctx, repoPath(repo), &r)
	return r, err
}

func (c *Client) branches(ctx context.Context, repo string) ([]apiBranch, error) {
	var all []apiBranch
	err := getAll(ctx, c, repoPath(repo)+"/branches?per_page=100", 10, func(page []apiBranch) bool {
		all = append(all, page...)
		return true
	})
	return all, err
}

// compare counts how far head is ahead of and behind base.
func (c *Client) compare(ctx context.Context, repo, base, head string) (apiCompare, error) {
	var cmp apiCompare
	_, err := c.get(ctx, fmt.Sprintf("%s/compare/%s...%s?per_page=1", repoPath(repo), escapeRef(base), escapeRef(head)), &cmp)
	return cmp, err
}

// pullsSince lists pull requests updated after since, newest update first,
// stopping at the first older one (at most maxPages pages of 50).
func (c *Client) pullsSince(ctx context.Context, repo string, since time.Time, maxPages int) ([]apiPull, error) {
	var out []apiPull
	err := getAll(ctx, c, repoPath(repo)+"/pulls?state=all&sort=updated&direction=desc&per_page=50", maxPages, func(page []apiPull) bool {
		for _, p := range page {
			if !p.UpdatedAt.After(since) {
				return false
			}
			out = append(out, p)
		}
		return len(page) > 0
	})
	return out, err
}

func (c *Client) openPulls(ctx context.Context, repo string) ([]apiPull, error) {
	var out []apiPull
	err := getAll(ctx, c, repoPath(repo)+"/pulls?state=open&per_page=100", 5, func(page []apiPull) bool {
		out = append(out, page...)
		return true
	})
	return out, err
}

func (c *Client) reviews(ctx context.Context, repo string, number int) ([]apiReview, error) {
	var out []apiReview
	err := getAll(ctx, c, fmt.Sprintf("%s/pulls/%d/reviews?per_page=100", repoPath(repo), number), 3, func(page []apiReview) bool {
		out = append(out, page...)
		return true
	})
	return out, err
}

// runsFor lists the Actions runs for one commit (newest first, at most 50).
func (c *Client) runsFor(ctx context.Context, repo, sha string) ([]apiRun, error) {
	var r apiRuns
	_, err := c.get(ctx, fmt.Sprintf("%s/actions/runs?head_sha=%s&per_page=50", repoPath(repo), url.QueryEscape(sha)), &r)
	return r.WorkflowRuns, err
}

func (c *Client) jobs(ctx context.Context, repo string, runID int64) (apiJobs, error) {
	var j apiJobs
	_, err := c.get(ctx, fmt.Sprintf("%s/actions/runs/%d/jobs?per_page=100", repoPath(repo), runID), &j)
	return j, err
}

func (c *Client) combinedStatus(ctx context.Context, repo, sha string) (apiStatus, error) {
	var s apiStatus
	_, err := c.get(ctx, fmt.Sprintf("%s/commits/%s/status", repoPath(repo), url.PathEscape(sha)), &s)
	return s, err
}

func (c *Client) latestTag(ctx context.Context, repo string) (string, error) {
	var tags []apiTag
	if _, err := c.get(ctx, repoPath(repo)+"/tags?per_page=1", &tags); err != nil || len(tags) == 0 {
		return "", err
	}
	return tags[0].Name, nil
}

func (c *Client) latestRelease(ctx context.Context, repo string) (string, error) {
	var rels []apiRelease
	if _, err := c.get(ctx, repoPath(repo)+"/releases?per_page=1", &rels); err != nil || len(rels) == 0 {
		return "", err
	}
	return rels[0].TagName, nil
}

// accessibleRepos lists the repositories the token can read
// (`all_accessible` sources).
func (c *Client) accessibleRepos(ctx context.Context) ([]apiUserRepo, error) {
	var out []apiUserRepo
	err := getAll(ctx, c, "/user/repos?per_page=100&sort=full_name", 10, func(page []apiUserRepo) bool {
		out = append(out, page...)
		return true
	})
	return out, err
}

type apiArtifact struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Size    int64  `json:"size_in_bytes"`
	Expired bool   `json:"expired"`
}

// artifacts lists a run's artifacts (at most 100: a run with more is unusual).
func (c *Client) artifacts(ctx context.Context, repo string, runID int64) ([]apiArtifact, error) {
	var a struct {
		Artifacts []apiArtifact `json:"artifacts"`
	}
	_, err := c.get(ctx, fmt.Sprintf("%s/actions/runs/%d/artifacts?per_page=100", repoPath(repo), runID), &a)
	return a.Artifacts, err
}

// artifactZip downloads an artifact's zip, at most limit bytes.
func (c *Client) artifactZip(ctx context.Context, repo string, id, limit int64) ([]byte, error) {
	return c.download(ctx, fmt.Sprintf("%s/actions/artifacts/%d/zip", repoPath(repo), id), limit)
}
