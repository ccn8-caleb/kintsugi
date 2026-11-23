package dashboards

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// The committed JSON is what Grafana loads; it must match the Go definitions.
func TestCommittedJSONIsUpToDate(t *testing.T) {
	files, err := Render()
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range files {
		got, err := os.ReadFile(filepath.Join("..", "grafana", "dashboards", name))
		if err != nil {
			t.Fatalf("%s: %v (run: go run ./cmd/dashgen)", name, err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("grafana/dashboards/%s is out of date: run `go run ./cmd/dashgen` in infra/monitoring", name)
		}
	}
}

type gridPos struct{ X, Y, W, H int }

type panel struct {
	ID         int    `json:"id"`
	Type       string `json:"type"`
	Title      string `json:"title"`
	GridPos    gridPos
	Datasource struct {
		UID string `json:"uid"`
	} `json:"datasource"`
	Targets []struct {
		RefID string `json:"refId"`
		Expr  string `json:"expr"`
	} `json:"targets"`
}

func TestDashboardsAreWellFormed(t *testing.T) {
	files, err := Render()
	if err != nil {
		t.Fatal(err)
	}
	wantUIDs := map[string]string{"containers.json": ContainersUID, "host.json": HostUID}

	for name, raw := range files {
		var d struct {
			UID    string  `json:"uid"`
			Panels []panel `json:"panels"`
		}
		if err := json.Unmarshal(raw, &d); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if d.UID != wantUIDs[name] {
			t.Errorf("%s: uid %q, want %q (Kintsugi links depend on it)", name, d.UID, wantUIDs[name])
		}
		if len(d.Panels) == 0 {
			t.Errorf("%s: no panels", name)
		}

		ids := map[int]bool{}
		for i, p := range d.Panels {
			where := name + " / " + p.Title
			if p.ID == 0 || ids[p.ID] {
				t.Errorf("%s: panel id %d missing or duplicated", where, p.ID)
			}
			ids[p.ID] = true
			if p.Datasource.UID != DatasourceUID {
				t.Errorf("%s: datasource %q, want %q", where, p.Datasource.UID, DatasourceUID)
			}
			if len(p.Targets) == 0 {
				t.Errorf("%s: no queries", where)
			}
			refs := map[string]bool{}
			for _, q := range p.Targets {
				if q.Expr == "" || q.RefID == "" || refs[q.RefID] {
					t.Errorf("%s: query %q has an empty expression or a missing/duplicate refId", where, q.RefID)
				}
				refs[q.RefID] = true
			}

			g := p.GridPos
			if g.W <= 0 || g.H <= 0 || g.X < 0 || g.X+g.W > 24 {
				t.Errorf("%s: gridPos %+v does not fit the 24-column grid", where, g)
			}
			for _, other := range d.Panels[:i] {
				o := other.GridPos
				if g.X < o.X+o.W && o.X < g.X+g.W && g.Y < o.Y+o.H && o.Y < g.Y+g.H {
					t.Errorf("%s overlaps %q", where, other.Title)
				}
			}
		}
	}
}
