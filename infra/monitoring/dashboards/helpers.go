// Package dashboards defines Kintsugi's Grafana dashboards with the Grafana
// Foundation SDK. cmd/dashgen writes them to grafana/dashboards as JSON, which
// Grafana provisions from disk.
package dashboards

import (
	"github.com/grafana/grafana-foundation-sdk/go/cog"
	"github.com/grafana/grafana-foundation-sdk/go/common"
	"github.com/grafana/grafana-foundation-sdk/go/dashboard"
	"github.com/grafana/grafana-foundation-sdk/go/prometheus"
	"github.com/grafana/grafana-foundation-sdk/go/timeseries"
)

// DatasourceUID is the uid of the provisioned Prometheus datasource
// (grafana/provisioning/datasources/prometheus.yml).
const DatasourceUID = "prometheus"

var promDS = common.DataSourceRef{Type: cog.ToPtr("prometheus"), Uid: cog.ToPtr(DatasourceUID)}

// Thresholds match Kintsugi's summary cards (portal/internal/server/dashboard_resources.go),
// so Grafana and the portal agree. Builders are mutable, so each call returns a new one.

func cpuSteps() *dashboard.ThresholdsConfigBuilder {
	return steps("green", level{80, "orange"}, level{95, "red"})
}

func memorySteps() *dashboard.ThresholdsConfigBuilder {
	return steps("green", level{85, "orange"}, level{95, "red"})
}

func storageSteps() *dashboard.ThresholdsConfigBuilder {
	return steps("green", level{80, "orange"}, level{90, "red"})
}

// loadSteps applies to the 5-minute load average divided by the CPU count.
func loadSteps() *dashboard.ThresholdsConfigBuilder {
	return steps("green", level{1, "orange"}, level{2, "red"})
}

// alertSteps turns any non-zero count red.
func alertSteps() *dashboard.ThresholdsConfigBuilder {
	return steps("green", level{1, "red"})
}

func base(uid, title, description string, tags ...string) *dashboard.DashboardBuilder {
	return dashboard.NewDashboardBuilder(title).
		Uid(uid).
		Description(description).
		Tags(append([]string{"kintsugi"}, tags...)).
		Timezone(common.TimeZoneBrowser).
		Tooltip(dashboard.DashboardCursorSyncCrosshair).
		Readonly(). // provisioned from git; edits in the UI could not be saved anyway
		Refresh("30s").
		Time("now-6h", "now")
}

// panelIDs hands out stable panel ids in declaration order (needed for
// ?viewPanel= links).
type panelIDs struct{ n uint32 }

func (p *panelIDs) next() uint32 {
	p.n++
	return p.n
}

// level is a threshold: from At upwards, values are shown in Color.
type level struct {
	At    float64
	Color string
}

// steps builds absolute thresholds: a base color, then increasing levels.
func steps(baseColor string, levels ...level) *dashboard.ThresholdsConfigBuilder {
	list := []dashboard.Threshold{{Color: baseColor}}
	for _, l := range levels {
		list = append(list, dashboard.Threshold{Value: cog.ToPtr(l.At), Color: l.Color})
	}
	return dashboard.NewThresholdsConfigBuilder().Mode(dashboard.ThresholdsModeAbsolute).Steps(list)
}

func thresholdColors() *dashboard.FieldColorBuilder {
	return dashboard.NewFieldColorBuilder().Mode(dashboard.FieldColorModeIdThresholds)
}

// rangeQuery is a time-series query; legend uses Prometheus label templates.
func rangeQuery(ref, expr, legend string) *prometheus.DataqueryBuilder {
	return prometheus.NewDataqueryBuilder().Datasource(promDS).RefId(ref).Expr(expr).LegendFormat(legend).Range()
}

// instantQuery returns only the latest value (stat, gauge and bar panels).
func instantQuery(ref, expr, legend string) *prometheus.DataqueryBuilder {
	return prometheus.NewDataqueryBuilder().Datasource(promDS).RefId(ref).Expr(expr).LegendFormat(legend).Instant()
}

// tableQuery is an instant query in table format, joined by a table panel.
func tableQuery(ref, expr string) *prometheus.DataqueryBuilder {
	return instantQuery(ref, expr, "").Format(prometheus.PromQueryFormatTable)
}

// lastValue reduces a series to its latest non-null value.
func lastValue() *common.ReduceDataOptionsBuilder {
	return common.NewReduceDataOptionsBuilder().Calcs([]string{"lastNotNull"})
}

// graph is the house style for time series: thin lines, a table legend on the
// right with mean/max/last, and a shared tooltip sorted by value.
func graph(ids *panelIDs, title, description, unit string, w, h uint32) *timeseries.PanelBuilder {
	p := timeseries.NewPanelBuilder().
		Id(ids.next()).
		Title(title).
		Description(description).
		Datasource(promDS).
		Span(w).Height(h).
		Thresholds(steps("green")).
		FillOpacity(10).
		LineWidth(1).
		ShowPoints(common.VisibilityModeNever).
		SpanNulls(common.BoolOrFloat64{Bool: cog.ToPtr(false)}).
		Legend(common.NewVizLegendOptionsBuilder().
			DisplayMode(common.LegendDisplayModeTable).
			Placement(common.LegendPlacementRight).
			ShowLegend(true).
			Calcs([]string{"mean", "max", "lastNotNull"}).
			SortBy("Max").
			SortDesc(true)).
		Tooltip(common.NewVizTooltipOptionsBuilder().
			Mode(common.TooltipDisplayModeMulti).
			Sort(common.SortOrderDescending))
	if unit != "" {
		p.Unit(unit)
	}
	return p
}

// mirrored draws series whose legend matches pattern below the axis, for
// receive/transmit and read/write pairs.
func mirrored(p *timeseries.PanelBuilder, pattern string) *timeseries.PanelBuilder {
	return p.OverrideByRegexp(pattern, []dashboard.DynamicConfigValue{{Id: "custom.transform", Value: "negative-Y"}})
}

// allVariable is a multi-select query variable that defaults to All and
// matches everything (including series without the label) when All is chosen.
func allVariable(name, label, query string) *dashboard.QueryVariableBuilder {
	return dashboard.NewQueryVariableBuilder(name).
		Label(label).
		Datasource(promDS).
		Query(dashboard.StringOrMap{Map: map[string]any{"query": query, "refId": name}}).
		Definition(query).
		Refresh(dashboard.VariableRefreshOnTimeRangeChanged).
		Sort(dashboard.VariableSortAlphabeticalAsc).
		Multi(true).
		IncludeAll(true).
		AllValue(".*").
		Current(dashboard.VariableOption{
			Selected: cog.ToPtr(true),
			Text:     dashboard.StringOrArrayOfString{ArrayOfString: []string{"All"}},
			Value:    dashboard.StringOrArrayOfString{ArrayOfString: []string{"$__all"}},
		})
}

func valueText(options map[string]dashboard.ValueMappingResult) dashboard.ValueMapping {
	return dashboard.ValueMapping{ValueMap: &dashboard.ValueMap{Type: dashboard.MappingTypeValueToText, Options: options}}
}

func mapped(text, color string) dashboard.ValueMappingResult {
	r := dashboard.ValueMappingResult{Text: &text}
	if color != "" {
		r.Color = &color
	}
	return r
}
