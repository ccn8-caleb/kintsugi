package dashboards

import (
	"github.com/grafana/grafana-foundation-sdk/go/cog"
	"github.com/grafana/grafana-foundation-sdk/go/common"
	"github.com/grafana/grafana-foundation-sdk/go/dashboard"
	"github.com/grafana/grafana-foundation-sdk/go/stat"
	"github.com/grafana/grafana-foundation-sdk/go/table"
)

// ContainersUID is linked to by Kintsugi: /d/kintsugi-containers?var-container=<name>.
const ContainersUID = "kintsugi-containers"

// sel limits cAdvisor series to the selected Compose projects and containers.
const sel = `name=~"$container", container_label_com_docker_compose_project=~"$project"`

const (
	containerCPU    = `sum by (name) (rate(container_cpu_usage_seconds_total{` + sel + `}[$__rate_interval])) * 100`
	containerMemory = `sum by (name) (container_memory_working_set_bytes{` + sel + `})`
)

// Containers shows per-container resources from cAdvisor.
func Containers() *dashboard.DashboardBuilder {
	ids := &panelIDs{}
	d := base(ContainersUID, "Docker containers",
		"Per-container CPU, memory, network and disk I/O from cAdvisor. Kintsugi links here with ?var-container=<name>.",
		"docker").
		WithVariable(allVariable("project", "Compose project",
			`label_values(container_last_seen, container_label_com_docker_compose_project)`)).
		WithVariable(allVariable("container", "Container",
			`label_values(container_last_seen{container_label_com_docker_compose_project=~"$project"}, name)`))

	// Summary tiles. Counting by name keeps a replaced container from being
	// counted twice while its old series is still in the lookback window.
	d.WithPanel(tile(ids, "Running containers", "Containers cAdvisor currently sees running (in the selected projects).", "", 4,
		`count(count by (name) (container_last_seen{`+sel+`}))`))
	d.WithPanel(tile(ids, "CPU (all selected)", "100% = one full CPU core, like docker stats.", "percent", 5,
		`sum(`+containerCPU+`)`))
	d.WithPanel(tile(ids, "Memory (all selected)", "Working set: usage minus reclaimable page cache, like docker stats.", "bytes", 5,
		`sum(`+containerMemory+`)`))
	d.WithPanel(tile(ids, "Unhealthy", "Containers whose Docker health check is failing.", "", 5,
		`count(max by (name) (container_health_state{`+sel+`}) == 0) or vector(0)`).
		Thresholds(alertSteps()))
	d.WithPanel(tile(ids, "OOM kills (range)", "Out-of-memory kills in the selected time range.", "", 5,
		`sum(increase(container_oom_events_total{`+sel+`}[$__range])) or vector(0)`).
		Thresholds(alertSteps()).Decimals(0))

	d.WithPanel(graph(ids, "CPU by container", "100% = one full CPU core.", "percent", 24, 9).
		WithTarget(rangeQuery("A", containerCPU, "{{name}}")))
	d.WithPanel(graph(ids, "Memory by container", "Working set (without reclaimable page cache).", "bytes", 24, 9).
		WithTarget(rangeQuery("A", containerMemory, "{{name}}")))
	d.WithPanel(mirrored(graph(ids, "Network (↑ receive / ↓ transmit)", "", "Bps", 12, 9).
		WithTarget(rangeQuery("A", `sum by (name) (rate(container_network_receive_bytes_total{`+sel+`}[$__rate_interval]))`, "{{name}} rx")).
		WithTarget(rangeQuery("B", `sum by (name) (rate(container_network_transmit_bytes_total{`+sel+`}[$__rate_interval]))`, "{{name}} tx")),
		".* tx$"))
	d.WithPanel(mirrored(graph(ids, "Disk I/O (↑ read / ↓ write)", "", "Bps", 12, 9).
		WithTarget(rangeQuery("A", `sum by (name) (rate(container_fs_reads_bytes_total{`+sel+`}[$__rate_interval]))`, "{{name}} read")).
		WithTarget(rangeQuery("B", `sum by (name) (rate(container_fs_writes_bytes_total{`+sel+`}[$__rate_interval]))`, "{{name}} write")),
		".* write$"))

	d.WithPanel(containersTable(ids))
	return d
}

// tile is a single-number stat panel with a background color and sparkline.
func tile(ids *panelIDs, title, description, unit string, w uint32, expr string) *stat.PanelBuilder {
	p := stat.NewPanelBuilder().
		Id(ids.next()).
		Title(title).
		Description(description).
		Datasource(promDS).
		Span(w).Height(4).
		WithTarget(instantQuery("A", expr, "")).
		Thresholds(steps("green")).
		ColorScheme(thresholdColors()).
		ColorMode(common.BigValueColorModeBackground).
		GraphMode(common.BigValueGraphModeArea).
		TextMode(common.BigValueTextModeValue).
		Orientation(common.VizOrientationAuto). // the SDK default "" stacks values vertically
		ReduceOptions(lastValue())
	if unit != "" {
		p.Unit(unit)
	}
	return p
}

// containersTable joins one instant query per column on the container name.
func containersTable(ids *panelIDs) *table.PanelBuilder {
	props := func(v ...dashboard.DynamicConfigValue) []dashboard.DynamicConfigValue { return v }
	unit := func(u string) dashboard.DynamicConfigValue { return dashboard.DynamicConfigValue{Id: "unit", Value: u} }
	decimals := func(n int) dashboard.DynamicConfigValue {
		return dashboard.DynamicConfigValue{Id: "decimals", Value: n}
	}
	mappings := func(m ...dashboard.ValueMapping) dashboard.DynamicConfigValue {
		return dashboard.DynamicConfigValue{Id: "mappings", Value: m}
	}

	return table.NewPanelBuilder().
		Id(ids.next()).
		Title("Containers now").
		Datasource(promDS).
		Span(24).Height(10).
		Thresholds(steps("green")).
		WithTarget(tableQuery("A", `sum by (name, container_label_com_docker_compose_project, image) (rate(container_cpu_usage_seconds_total{`+sel+`}[5m])) * 100`)).
		WithTarget(tableQuery("B", `sum by (name) (container_memory_working_set_bytes{`+sel+`})`)).
		WithTarget(tableQuery("C", `max by (name) (container_spec_memory_limit_bytes{`+sel+`})`)).
		WithTarget(tableQuery("D", `max by (name) (time() - container_start_time_seconds{`+sel+`})`)).
		WithTarget(tableQuery("E", `max by (name) (container_health_state{`+sel+`})`)).
		WithTransformation(dashboard.DataTransformerConfig{Id: "joinByField", Options: map[string]any{"byField": "name", "mode": "outer"}}).
		WithTransformation(dashboard.DataTransformerConfig{Id: "organize", Options: map[string]any{
			"excludeByName": map[string]bool{"Time": true, "Time 1": true, "Time 2": true, "Time 3": true, "Time 4": true, "Time 5": true},
			"renameByName": map[string]string{
				"name": "Container", "container_label_com_docker_compose_project": "Project", "image": "Image",
				"Value #A": "CPU (5m)", "Value #B": "Memory", "Value #C": "Memory limit", "Value #D": "Up for", "Value #E": "Health",
			},
			"indexByName": map[string]int{
				"name": 0, "container_label_com_docker_compose_project": 1, "image": 2, "Value #E": 3,
				"Value #A": 4, "Value #B": 5, "Value #C": 6, "Value #D": 7,
			},
		}}).
		ShowHeader(true).
		SortBy([]cog.Builder[common.TableSortByFieldState]{
			common.NewTableSortByFieldStateBuilder().DisplayName("CPU (5m)").Desc(true),
		}).
		OverrideByName("CPU (5m)", props(unit("percent"), decimals(1))).
		OverrideByName("Memory", props(unit("bytes"))).
		OverrideByName("Memory limit", props(unit("bytes"),
			mappings(valueText(map[string]dashboard.ValueMappingResult{"0": mapped("none", "")})))).
		OverrideByName("Up for", props(unit("s"), decimals(0))).
		OverrideByName("Health", props(
			mappings(valueText(map[string]dashboard.ValueMappingResult{
				"1":  mapped("healthy", "green"),
				"0":  mapped("unhealthy", "red"),
				"-1": mapped("no check", "text"),
			})),
			dashboard.DynamicConfigValue{Id: "custom.cellOptions", Value: map[string]string{"type": "color-text"}}))
}
