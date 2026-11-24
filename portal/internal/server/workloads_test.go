package server

import (
	"net/http"
	"testing"
)

func TestWorkloadsAndContainerView(t *testing.T) {
	env := newTestEnv(t)
	viewer := roleClient(t, env, roleViewer)

	r := viewer.do("GET", "/api/v1/workloads", nil)
	expectStatus(t, "workloads", r, http.StatusOK)
	sources, _ := r.Body["sources"].([]any)
	if len(sources) != 1 || r.Body["view"] != "list" || r.Body["historyIntervalSeconds"] != float64(15) {
		t.Errorf("response = %s", r.Raw)
	}
	for _, key := range []string{"workloads", "peers", "networks"} {
		if _, ok := r.Body[key].([]any); !ok {
			t.Errorf("%s should be a list (even if Docker is unreachable): %s", key, r.Raw)
		}
	}

	expectStatus(t, "bad view", viewer.do("PUT", "/api/v1/me/container-view", map[string]string{"view": "grid"}), http.StatusBadRequest)
	expectStatus(t, "set view", viewer.do("PUT", "/api/v1/me/container-view", map[string]string{"view": "network"}), http.StatusOK)
	if got := viewer.do("GET", "/api/v1/workloads", nil).Body["view"]; got != "network" {
		t.Errorf("view after saving = %v", got)
	}
	// Per user: another user still gets the default.
	if got := roleClient(t, env, roleViewer).do("GET", "/api/v1/workloads", nil).Body["view"]; got != "list" {
		t.Errorf("another user's view = %v", got)
	}
}
