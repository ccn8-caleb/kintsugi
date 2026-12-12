package github

import "testing"

func TestReviewState(t *testing.T) {
	r := func(user, state string) apiReview {
		v := apiReview{State: state}
		v.User = &struct {
			Login string `json:"login"`
		}{Login: user}
		return v
	}
	cases := []struct {
		name    string
		reviews []apiReview
		want    string
	}{
		{"none", nil, ""},
		{"comment only", []apiReview{r("a", "COMMENTED")}, "commented"},
		{"approved", []apiReview{r("a", "APPROVED"), r("b", "COMMENTED")}, "approved"},
		{"one asks for changes", []apiReview{r("a", "APPROVED"), r("b", "CHANGES_REQUESTED")}, "changes_requested"},
		{"changes then approved", []apiReview{r("a", "CHANGES_REQUESTED"), r("a", "APPROVED")}, "approved"},
		{"dismissed", []apiReview{r("a", "CHANGES_REQUESTED"), r("a", "DISMISSED")}, ""},
		{"pending ignored", []apiReview{r("a", "PENDING")}, ""},
	}
	for _, c := range cases {
		if got := reviewState(c.reviews); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestCIState(t *testing.T) {
	run := func(name, status, conclusion string) apiRun {
		return apiRun{Name: name, Event: "push", Status: status, Conclusion: conclusion}
	}
	cases := []struct {
		name   string
		runs   []apiRun
		status apiStatus
		want   string
	}{
		{"nothing", nil, apiStatus{State: "pending"}, ""},
		{"success", []apiRun{run("CI", "completed", "success")}, apiStatus{}, "success"},
		{"latest run per workflow counts", []apiRun{run("CI", "completed", "success"), run("CI", "completed", "failure")}, apiStatus{}, "success"},
		{"running", []apiRun{run("CI", "in_progress", ""), run("Lint", "completed", "success")}, apiStatus{}, "pending"},
		{"failure wins", []apiRun{run("CI", "in_progress", ""), run("Lint", "completed", "timed_out")}, apiStatus{}, "failure"},
		{"skipped is fine", []apiRun{run("CI", "completed", "skipped")}, apiStatus{}, "success"},
		{"commit status fails", []apiRun{run("CI", "completed", "success")}, apiStatus{State: "error", TotalCount: 1}, "failure"},
		{"commit status only", nil, apiStatus{State: "success", TotalCount: 2}, "success"},
	}
	for _, c := range cases {
		if got := ciState(c.runs, c.status); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestWebURLKeepsOnlyHTTPLinks(t *testing.T) {
	for raw, want := range map[string]string{
		"https://github.com/o/r/pull/1": "https://github.com/o/r/pull/1",
		"http://127.0.0.1:9/o/r":        "http://127.0.0.1:9/o/r",
		"javascript:alert(1)":           "",
		"data:text/html,hi":             "",
		"//github.com/o/r":              "",
		"":                              "",
	} {
		if got := webURL(raw); got != want {
			t.Errorf("webURL(%q) = %q, want %q", raw, got, want)
		}
	}
}
