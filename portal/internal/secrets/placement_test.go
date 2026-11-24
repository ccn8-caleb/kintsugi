package secrets

import (
	"strings"
	"testing"
)

func TestPlacement(t *testing.T) {
	src := func(scope, value string) Source {
		return Source{Origin: "compose-environment", Scope: scope, Value: value}
	}
	cases := []struct {
		item Item
		want string
	}{
		{Item{Name: "DB_PASSWORD", Kind: KindSecret}, PlaceStore},
		{Item{Name: "PUBLIC_URL", Kind: KindConfig, Declared: []Source{src("portal", "https://x")}}, PlaceEnvironment},
		{Item{Name: "OIDC_X_CLIENT_ID", Kind: KindConfig}, PlaceEnvironment},
		{Item{Name: "LOG_LEVEL", Kind: KindConfig, Declared: []Source{src("api/web", "info"), src("worker/jobs", "debug")}}, PlaceShared},
		{Item{Name: "GF_SERVER_ROOT_URL", Kind: KindConfig, Declared: []Source{src("mon/grafana", "${GRAFANA_ROOT_URL:-http://x}")}}, PlaceGit},
		{Item{Name: "RETENTION_DAYS", Kind: KindConfig, Declared: []Source{src("mon", "30")}}, PlaceGit},
	}
	for _, c := range cases {
		got, reason := placement(&c.item)
		if got != c.want || reason == "" {
			t.Errorf("%s: %s (%s), want %s", c.item.Name, got, reason, c.want)
		}
	}
	if _, reason := placement(&cases[3].item); !strings.Contains(reason, "api, worker") {
		t.Errorf("shared reason should name the projects: %s", reason)
	}
}
