package dashboards

import (
	"github.com/grafana/grafana-foundation-sdk/go/bargauge"
	"github.com/grafana/grafana-foundation-sdk/go/common"
	"github.com/grafana/grafana-foundation-sdk/go/dashboard"
	"github.com/grafana/grafana-foundation-sdk/go/gauge"
	"github.com/grafana/grafana-foundation-sdk/go/stat"
)

const HostUID = "kintsugi-host"

const (
	// realFS skips pseudo and container filesystems.
	realFS = `fstype!~"tmpfs|overlay|squashfs|nsfs|fuse.*|ramfs|devtmpfs", mountpoint!~"/(run|boot/efi)($|/).*"`
	// physicalNICs skips loopback and Docker's virtual interfaces.
	physicalNICs = `device!~"lo|veth.*|docker.*|br-.*|virbr.*|vxlan.*"`
	// physicalDisks skips LVM/device-mapper volumes, which would double-count
	// the I/O of the disks underneath them.
	physicalDisks = `device!~"loop.*|ram.*|dm-.*|sr.*"`

	cpuCount      = `count(node_cpu_seconds_total{mode="idle"})`
	diskUsedRatio = `100 * (1 - node_filesystem_avail_bytes{` + realFS + `} / node_filesystem_size_bytes{` + realFS + `})`
)

// Host shows the Docker host from node-exporter.
func Host() *dashboard.DashboardBuilder {
	ids := &panelIDs{}
	d := base(HostUID, "Docker host", "Host CPU, memory, disks, network and load from node-exporter.", "host")

	d.WithPanel(dial(ids, "CPU", "", `100 * (1 - avg(rate(node_cpu_seconds_total{mode="idle"}[$__rate_interval])))`, cpuSteps()))
	d.WithPanel(dial(ids, "Memory", "Used memory excluding reclaimable cache (MemAvailable). Kintsugi uses the same thresholds.",
		`100 * (1 - node_memory_MemAvailable_bytes / node_memory_MemTotal_bytes)`, memorySteps()))
	d.WithPanel(dial(ids, "Fullest disk", "", `max(`+diskUsedRatio+`)`, storageSteps()))
	d.WithPanel(tile(ids, "Load (5 min) per CPU", "Above 1, processes wait for CPU.", "", 4,
		`node_load5 / scalar(`+cpuCount+`)`).
		Height(5).Decimals(2).Thresholds(loadSteps()))
	d.WithPanel(info(ids, "CPUs / memory", "").
		WithTarget(instantQuery("A", cpuCount, "CPUs")).
		WithTarget(instantQuery("B", `node_memory_MemTotal_bytes`, "Memory")).
		TextMode(common.BigValueTextModeValueAndName).
		OverrideByName("Memory", []dashboard.DynamicConfigValue{{Id: "unit", Value: "bytes"}}))
	d.WithPanel(info(ids, "Uptime", "s").
		WithTarget(instantQuery("A", `time() - node_boot_time_seconds`, "")))

	d.WithPanel(graph(ids, "CPU by mode", "", "percent", 12, 9).
		WithTarget(rangeQuery("A", `100 * sum by (mode) (rate(node_cpu_seconds_total{mode!="idle"}[$__rate_interval])) / scalar(`+cpuCount+`)`, "{{mode}}")).
		FillOpacity(30).
		Stacking(common.NewStackingConfigBuilder().Mode(common.StackingModeNormal)).
		Max(100))
	d.WithPanel(graph(ids, "Memory", "", "bytes", 12, 9).
		WithTarget(rangeQuery("A", `node_memory_MemTotal_bytes - node_memory_MemAvailable_bytes`, "used")).
		WithTarget(rangeQuery("B", `node_memory_MemAvailable_bytes - node_memory_MemFree_bytes`, "cache (reclaimable)")).
		WithTarget(rangeQuery("C", `node_memory_MemFree_bytes`, "free")).
		WithTarget(rangeQuery("D", `node_memory_SwapTotal_bytes - node_memory_SwapFree_bytes`, "swap used")))

	d.WithPanel(bargauge.NewPanelBuilder().
		Id(ids.next()).
		Title("Disk usage").
		Datasource(promDS).
		Unit("percent").Min(0).Max(100).
		Span(8).Height(9).
		WithTarget(instantQuery("A", diskUsedRatio, "{{mountpoint}}")).
		Thresholds(storageSteps()).
		ColorScheme(thresholdColors()).
		DisplayMode(common.BarGaugeDisplayModeLcd).
		Orientation(common.VizOrientationHorizontal).
		ShowUnfilled(true).
		ReduceOptions(lastValue()))
	d.WithPanel(mirrored(graph(ids, "Disk I/O (↑ read / ↓ write)", "", "Bps", 8, 9).
		WithTarget(rangeQuery("A", `sum by (device) (rate(node_disk_read_bytes_total{`+physicalDisks+`}[$__rate_interval]))`, "{{device}} read")).
		WithTarget(rangeQuery("B", `sum by (device) (rate(node_disk_written_bytes_total{`+physicalDisks+`}[$__rate_interval]))`, "{{device}} write")),
		".* write$"))
	d.WithPanel(mirrored(graph(ids, "Network (↑ receive / ↓ transmit)", "", "Bps", 8, 9).
		WithTarget(rangeQuery("A", `rate(node_network_receive_bytes_total{`+physicalNICs+`}[$__rate_interval])`, "{{device}} rx")).
		WithTarget(rangeQuery("B", `rate(node_network_transmit_bytes_total{`+physicalNICs+`}[$__rate_interval])`, "{{device}} tx")),
		".* tx$"))

	d.WithPanel(graph(ids, "Load average", "The dashed red line is the number of CPUs.", "", 12, 8).
		WithTarget(rangeQuery("A", `node_load1`, "1m")).
		WithTarget(rangeQuery("B", `node_load5`, "5m")).
		WithTarget(rangeQuery("C", `node_load15`, "15m")).
		WithTarget(rangeQuery("D", cpuCount, "CPUs")).
		OverrideByName("CPUs", []dashboard.DynamicConfigValue{
			{Id: "custom.lineStyle", Value: map[string]any{"fill": "dash", "dash": []int{10, 10}}},
			{Id: "color", Value: map[string]string{"mode": "fixed", "fixedColor": "red"}},
		}))
	d.WithPanel(graph(ids, "Disk space free", "", "bytes", 12, 8).
		WithTarget(rangeQuery("A", `node_filesystem_avail_bytes{`+realFS+`}`, "{{mountpoint}}")))
	return d
}

// dial is a 0–100% gauge in the top row.
func dial(ids *panelIDs, title, description, expr string, thresholds *dashboard.ThresholdsConfigBuilder) *gauge.PanelBuilder {
	return gauge.NewPanelBuilder().
		Id(ids.next()).
		Title(title).
		Description(description).
		Datasource(promDS).
		Unit("percent").Min(0).Max(100).
		Span(4).Height(5).
		WithTarget(instantQuery("A", expr, "")).
		Thresholds(thresholds).
		ColorScheme(thresholdColors()).
		ShowThresholdMarkers(true).
		Orientation(common.VizOrientationAuto). // the SDK default "" stacks values vertically
		ReduceOptions(lastValue())
}

// info is an uncolored stat for facts rather than health (CPU count, uptime).
func info(ids *panelIDs, title, unit string) *stat.PanelBuilder {
	p := stat.NewPanelBuilder().
		Id(ids.next()).
		Title(title).
		Datasource(promDS).
		Span(4).Height(5).
		Thresholds(steps("green")).
		ColorMode(common.BigValueColorModeNone).
		GraphMode(common.BigValueGraphModeNone).
		Orientation(common.VizOrientationAuto). // the SDK default "" stacks values vertically
		ReduceOptions(lastValue())
	if unit != "" {
		p.Unit(unit)
	}
	return p
}
