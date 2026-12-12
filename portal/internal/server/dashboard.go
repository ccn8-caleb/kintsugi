package server

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/ccn8-caleb/kintsugi/portal/internal/db"
	"github.com/ccn8-caleb/kintsugi/portal/internal/docker"
)

// ---- Card catalog -------------------------------------------------------------

// cardDef describes a summary card users can put on the overview.
type cardDef struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Group       string `json:"group"` // its heading in the grouped view
	Description string `json:"description"`
}

// Headings of the grouped view.
const (
	groupHost     = "Containers and host"
	groupPolicy   = "Policy"
	groupDelivery = "Delivery"
	groupPortal   = "Portal"
)

// Views: how the summary cards are drawn. The UI describes each one (lib/dashboard.ts).
const (
	viewQuiet   = "quiet"   // colour only on cards that need attention
	viewMeters  = "meters"  // quiet, plus a small bar on cards with a limit
	viewGrouped = "grouped" // what needs attention first, then the figures by group
)

var dashboardViews = []string{viewQuiet, viewMeters, viewGrouped}

const defaultView = viewMeters

var cardCatalog = []cardDef{
	{"containers", "Containers running", groupHost, "Watched containers (kintsugi.watch=true) that are running, and how many fail their health check."},
	{"host_capacity", "Host capacity", groupHost, "CPUs and memory of the Docker host, and all containers running on it."},
	{"docker_disk", "Docker disk usage", groupHost, "Space used by images, container layers, volumes and build cache."},
	{"policy_violations", "Policy violations", groupPolicy, "Resources failing a blocking policy rule in the latest audit scans."},
	{"compliance", "Policy compliance", groupPolicy, "Share of checked resources that pass every policy rule."},
	{"last_scan", "Last audit scan", groupPolicy, "When the most recent audit scan ran, and its result."},
	{"pipelines", "Pipeline runs (7d)", groupDelivery, "Pipeline runs reported by bh in the last 7 days, how many failed, and the slowest step."},
	{"pull_requests", "Open pull requests", groupDelivery, "Open pull requests in the synced GitHub repositories, how many fail CI, and the repositories with work waiting to be released."},
	{"audit_events", "Audit events (24h)", groupPortal, "Entries written to the audit log in the last 24 hours."},
	{"sign_ins", "Sign-ins (24h)", groupPortal, "Successful sign-ins in the last 24 hours."},
	{"users", "Users", groupPortal, "Active portal users, and pending invitations."},
	{"templates", "Templates", groupDelivery, "Published templates, and blocks or templates waiting for review."},
	{"monthly_cost", "Est. monthly cost", groupPortal, "Estimated hosting cost from power draw, electricity price and fixed costs (set by an admin)."},
	{"uptime", "Portal uptime", groupPortal, "Time since the portal server last started."},
	{"container_cpu", "Container CPU", groupHost, "CPU used by watched containers (100% = one core), and the busiest one."},
	{"container_memory", "Container memory", groupHost, "Memory used by watched containers (without page cache), and the largest one."},
	{"container_network", "Container network", groupHost, "Network traffic of watched containers, received and sent per second."},
	{"container_disk_io", "Container disk I/O", groupHost, "Disk reads and writes of watched containers per second."},
	{"host_storage", "Host storage", groupHost, "Used space on the host's disks (the fullest of METRICS_DISK_PATHS)."},
	{"host_memory", "Host memory", groupHost, "Memory in use on the host, excluding reclaimable cache."},
	{"host_load", "Host load", groupHost, "Average number of processes running or waiting for CPU, compared with the number of CPUs."},
}

var defaultCards = []string{"containers", "policy_violations", "last_scan", "monthly_cost"}

const maxCards = 12

func knownCard(id string) bool {
	for _, c := range cardCatalog {
		if c.ID == id {
			return true
		}
	}
	return false
}

// Card is a computed summary card.
type Card struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Value  string `json:"value"`
	Detail string `json:"detail"`
	Tone   string `json:"tone"` // ok | warn | fail | neutral
	Group  string `json:"group"`
	// Subject is the one thing behind the value, such as the busiest container.
	// It's apart from Detail so the UI can set the name off from the words.
	Subject *Subject `json:"subject,omitempty"`
	Meter   *Meter   `json:"meter,omitempty"` // only for values with a limit
}

// Subject names something and its own figure: Busiest, shop-api-1, 24%.
type Subject struct {
	Label string `json:"label"`
	Name  string `json:"name"`
	Value string `json:"value"`
}

// Meter is the small bar under a card's value: how full something is
// (Percent), or how many of Count items are in trouble (Bad).
type Meter struct {
	Percent float64 `json:"percent"`
	Count   int     `json:"count,omitempty"`
	Bad     int     `json:"bad,omitempty"`
}

func percentMeter(pct float64) *Meter { return &Meter{Percent: min(max(pct, 0), 100)} }

// countMeter is nil without items: there's nothing to draw.
func countMeter(count, bad int) *Meter {
	if count <= 0 {
		return nil
	}
	return &Meter{Percent: float64(count-bad) / float64(count) * 100, Count: count, Bad: bad}
}

// ---- Hosting cost ------------------------------------------------------------------

const hostingCostKey = "hosting_cost"

// HostingCost is an estimate for self-hosted infrastructure:
// power draw × electricity price × hours in a month, plus fixed costs.
type HostingCost struct {
	PowerWatts   float64 `json:"powerWatts"`   // average draw of all hosts combined
	PricePerKWh  float64 `json:"pricePerKwh"`  // electricity price
	Currency     string  `json:"currency"`     // ISO 4217 code, e.g. USD
	FixedMonthly float64 `json:"fixedMonthly"` // internet, hardware financing, colo fees…
	FixedNote    string  `json:"fixedNote"`    // what the fixed amount covers
}

// hoursPerMonth is the average month length (8760 h / 12).
const hoursPerMonth = 730

func (c HostingCost) energyKWh() float64 { return c.PowerWatts / 1000 * hoursPerMonth }
func (c HostingCost) monthly() float64   { return c.energyKWh()*c.PricePerKWh + c.FixedMonthly }

var currencyPattern = regexp.MustCompile(`^[A-Z]{3}$`)

func (c HostingCost) problems() []string {
	var p []string
	check := func(name string, v, max float64) {
		if math.IsNaN(v) || v < 0 || v > max {
			p = append(p, fmt.Sprintf("%s must be between 0 and %g", name, max))
		}
	}
	check("powerWatts", c.PowerWatts, 1_000_000)
	check("pricePerKwh", c.PricePerKWh, 100)
	check("fixedMonthly", c.FixedMonthly, 10_000_000)
	if !currencyPattern.MatchString(c.Currency) {
		p = append(p, "currency must be a 3-letter code such as USD, EUR or JPY")
	}
	if len(c.FixedNote) > 200 {
		p = append(p, "fixedNote must be at most 200 characters")
	}
	return p
}

func (s *Server) hostingCost(ctx context.Context) (HostingCost, bool, error) {
	var c HostingCost
	found, err := s.store.Setting(ctx, hostingCostKey, &c)
	return c, found, err
}

func (s *Server) handleGetHostingCost(w http.ResponseWriter, r *http.Request) {
	c, found, err := s.hostingCost(r.Context())
	if err != nil {
		s.serverError(w, "load hosting cost", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"configured": found, "cost": c, "monthly": c.monthly(), "energyKwh": c.energyKWh()})
}

func (s *Server) handleSetHostingCost(w http.ResponseWriter, r *http.Request) {
	var c HostingCost
	if err := decodeJSON(w, r, &c); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	c.Currency = strings.ToUpper(strings.TrimSpace(c.Currency))
	c.FixedNote = strings.TrimSpace(c.FixedNote)
	if p := c.problems(); len(p) > 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "the cost settings are not valid", "problems": p})
		return
	}
	if err := s.store.SetSetting(r.Context(), hostingCostKey, c, userFrom(r).Email); err != nil {
		s.serverError(w, "save hosting cost", err)
		return
	}
	s.recordAudit(r, userFrom(r).Email, "settings.hosting_cost", "portal", "all",
		map[string]any{"powerWatts": c.PowerWatts, "pricePerKwh": c.PricePerKWh, "currency": c.Currency, "fixedMonthly": c.FixedMonthly})
	writeJSON(w, http.StatusOK, map[string]any{"configured": true, "cost": c, "monthly": c.monthly(), "energyKwh": c.energyKWh()})
}

// ---- Layout preference ----------------------------------------------------------------

// handleSetDashboardCards saves the user's cards, their order and the view.
// Cards or view can be left out to keep what's saved; reset restores both defaults.
func (s *Server) handleSetDashboardCards(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Cards *[]string `json:"cards"`
		View  string    `json:"view"`
		Reset bool      `json:"reset"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	if req.View != "" && !slices.Contains(dashboardViews, req.View) {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("unknown view %q", req.View))
		return
	}
	if req.Cards == nil && req.View == "" && !req.Reset {
		writeError(w, http.StatusBadRequest, "send cards, view or reset")
		return
	}
	var cards []string
	if !req.Reset && req.Cards != nil {
		cards = []string{}
		seen := map[string]bool{}
		for _, id := range *req.Cards {
			if !knownCard(id) {
				writeError(w, http.StatusBadRequest, fmt.Sprintf("unknown card %q", id))
				return
			}
			if !seen[id] {
				seen[id] = true
				cards = append(cards, id)
			}
		}
		if len(cards) > maxCards {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("choose at most %d cards", maxCards))
			return
		}
	}
	if req.Reset || req.Cards != nil {
		if err := s.store.SetDashboardCards(r.Context(), userFrom(r).ID, cards); err != nil {
			s.serverError(w, "save dashboard layout", err)
			return
		}
	}
	if req.Reset || req.View != "" {
		if err := s.store.SetDashboardView(r.Context(), userFrom(r).ID, req.View); err != nil {
			s.serverError(w, "save dashboard view", err)
			return
		}
	}
	s.handleDashboard(w, r)
}

// ---- Computing cards -------------------------------------------------------------------

// handleDashboard returns the user's summary cards (computed), their layout and the catalog.
func (s *Server) handleDashboard(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	layout, err := s.store.DashboardCards(ctx, userFrom(r).ID)
	if err != nil {
		s.serverError(w, "load dashboard layout", err)
		return
	}
	isDefault := layout == nil
	if isDefault {
		layout = defaultCards
	}
	view, err := s.store.DashboardView(ctx, userFrom(r).ID)
	if err != nil {
		s.serverError(w, "load dashboard view", err)
		return
	}
	if !slices.Contains(dashboardViews, view) {
		view = defaultView
	}
	src := &cardSources{s: s, ctx: ctx}
	cards := make([]Card, 0, len(layout))
	for _, id := range layout {
		if knownCard(id) { // ignore cards removed from the catalog since they were chosen
			cards = append(cards, src.card(id))
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"cards": cards, "layout": layout, "isDefault": isDefault, "view": view, "catalog": cardCatalog, "maxCards": maxCards,
	})
}

// cardSources loads each data source at most once per request, and only if a card needs it.
type cardSources struct {
	s   *Server
	ctx context.Context

	counts     *db.PortalCounts
	countsErr  error
	compliance *db.ComplianceCounts
	compErr    error
	watch      *docker.WatchReport
}

func (c *cardSources) portalCounts() (db.PortalCounts, error) {
	if c.counts == nil && c.countsErr == nil {
		counts, err := c.s.store.PortalCounts(c.ctx)
		c.counts, c.countsErr = &counts, err
	}
	return *c.counts, c.countsErr
}

func (c *cardSources) complianceCounts() (db.ComplianceCounts, error) {
	if c.compliance == nil && c.compErr == nil {
		counts, err := c.s.store.GetComplianceCounts(c.ctx)
		c.compliance, c.compErr = &counts, err
	}
	return *c.compliance, c.compErr
}

func (c *cardSources) containers() docker.WatchReport {
	if c.watch == nil {
		w := c.s.watch(c.ctx)
		c.watch = &w
	}
	return *c.watch
}

func (c *cardSources) card(id string) Card {
	card := Card{ID: id, Tone: "neutral"}
	for _, d := range cardCatalog {
		if d.ID == id {
			card.Title, card.Group = d.Title, d.Group
		}
	}
	unavailable := func(err error) Card {
		c.s.logger.Error("summary card failed", "card", id, "error", err)
		card.Value, card.Detail, card.Tone = "—", "Unavailable", "warn"
		return card
	}
	dockerDown := func(st docker.DaemonStatus) Card {
		card.Value, card.Detail, card.Tone = "—", "Docker "+st.State, "warn"
		return card
	}
	if c.resourceCard(id, &card) { // container and host resource cards (dashboard_resources.go)
		return card
	}

	switch id {
	case "containers":
		w := c.containers()
		if w.Daemon.State != docker.DaemonConnected {
			return dockerDown(w.Daemon)
		}
		running, unhealthy, bad := 0, 0, 0
		for _, ct := range w.Containers {
			if ct.State == "running" {
				running++
			}
			if ct.Health == "unhealthy" {
				unhealthy++
			}
			if ct.State != "running" || ct.Health == "unhealthy" {
				bad++
			}
		}
		card.Value = fmt.Sprintf("%d / %d", running, len(w.Containers))
		card.Meter = countMeter(len(w.Containers), bad)
		switch {
		case len(w.Containers) == 0:
			card.Detail = "No containers labelled kintsugi.watch=true"
		case unhealthy > 0:
			card.Detail, card.Tone = plural(unhealthy, "unhealthy container", "unhealthy containers"), "fail"
		case running < len(w.Containers):
			card.Detail, card.Tone = plural(len(w.Containers)-running, "container stopped", "containers stopped"), "warn"
		default:
			card.Detail, card.Tone = "All running and healthy", "ok"
		}

	case "host_capacity":
		info, err := c.s.docker.Info(c.ctx)
		if err != nil {
			return dockerDown(docker.Status(nil, err))
		}
		card.Value = fmt.Sprintf("%d CPU · %s", info.CPUs, humanBytes(info.MemoryBytes))
		card.Detail = fmt.Sprintf("%d of %d containers running · Docker %s", info.ContainersRunning, info.Containers, info.ServerVersion)

	case "docker_disk":
		df, err := c.s.docker.DiskUsage(c.ctx)
		if err != nil {
			return dockerDown(docker.Status(nil, err))
		}
		card.Value = humanBytes(df.Total())
		card.Detail = fmt.Sprintf("images %s · volumes %s · cache %s", humanBytes(df.Images), humanBytes(df.Volumes), humanBytes(df.BuildCache))

	case "policy_violations":
		counts, err := c.complianceCounts()
		if err != nil {
			return unavailable(err)
		}
		card.Value = fmt.Sprint(counts.Violations)
		card.Detail = plural(counts.Drifted, "resource drifted", "resources drifted")
		switch {
		case counts.Violations > 0:
			card.Tone = "fail"
		case counts.Drifted > 0:
			card.Tone = "warn"
		case counts.Passing > 0:
			card.Tone = "ok"
		}
		if counts.Violations+counts.Drifted+counts.Passing == 0 {
			card.Detail = "No scan results yet"
		}

	case "compliance":
		counts, err := c.complianceCounts()
		if err != nil {
			return unavailable(err)
		}
		total := counts.Passing + counts.Drifted + counts.Violations
		if total == 0 {
			card.Value, card.Detail = "—", "No scan results yet"
			break
		}
		pct := float64(counts.Passing) / float64(total) * 100
		card.Value = fmt.Sprintf("%.0f%%", math.Floor(pct))
		card.Detail = fmt.Sprintf("%d of %d resources pass", counts.Passing, total)
		card.Meter = percentMeter(pct)
		card.Tone = map[bool]string{true: "ok", false: "warn"}[pct >= 95]

	case "pipelines":
		a, err := c.s.store.PipelineActivity(c.ctx, time.Now().Add(-7*24*time.Hour))
		if err != nil {
			return unavailable(err)
		}
		pipelinesCard(a, &card)
	case "pull_requests":
		repos, err := c.s.store.ListGitHubRepositories(c.ctx)
		if err != nil {
			return unavailable(err)
		}
		pullRequestsCard(repos, c.s.github != nil, &card)
	case "last_scan":
		counts, err := c.portalCounts()
		if err != nil {
			return unavailable(err)
		}
		if counts.LastRun == nil {
			card.Value, card.Detail, card.Tone = "Never", "Run a scan on Audits & Policy", "warn"
			break
		}
		age := time.Since(counts.LastRun.CreatedAt)
		card.Value = humanAge(age)
		result := "passed"
		if counts.LastRun.ExitCode != 0 {
			result, card.Tone = "found violations", "fail"
		} else {
			card.Tone = "ok"
		}
		card.Detail = fmt.Sprintf("%s · %s", counts.LastRun.Source, result)
		if counts.LastRun.Warnings > 0 {
			card.Detail += " · " + plural(counts.LastRun.Warnings, "warning", "warnings")
		}
		if age > 7*24*time.Hour && card.Tone == "ok" {
			card.Tone = "warn"
		}

	case "audit_events":
		counts, err := c.portalCounts()
		if err != nil {
			return unavailable(err)
		}
		card.Value = fmt.Sprint(counts.AuditEvents24h)
		card.Detail = "in the last 24 hours"

	case "sign_ins":
		counts, err := c.portalCounts()
		if err != nil {
			return unavailable(err)
		}
		card.Value = fmt.Sprint(counts.SignIns24h)
		card.Detail = "in the last 24 hours"

	case "users":
		counts, err := c.portalCounts()
		if err != nil {
			return unavailable(err)
		}
		card.Value = fmt.Sprint(counts.ActiveUsers)
		card.Detail = plural(counts.PendingInvites, "pending invitation", "pending invitations")
		if counts.DisabledUsers > 0 {
			card.Detail += fmt.Sprintf(" · %d disabled", counts.DisabledUsers)
		}

	case "templates":
		counts, err := c.portalCounts()
		if err != nil {
			return unavailable(err)
		}
		card.Value = fmt.Sprint(counts.PublishedTemplates)
		card.Detail = fmt.Sprintf("%d waiting for review", counts.InReview)
		if counts.InReview > 0 {
			card.Tone = "warn"
		}

	case "monthly_cost":
		cost, found, err := c.s.hostingCost(c.ctx)
		if err != nil {
			return unavailable(err)
		}
		if !found {
			card.Value, card.Detail = "Not set", "An admin can enter power and costs under Customize"
			break
		}
		card.Value = fmt.Sprintf("%s %s", formatMoney(cost.monthly()), cost.Currency)
		card.Detail = fmt.Sprintf("%.0f kWh × %s + %s fixed", cost.energyKWh(), formatMoney(cost.PricePerKWh), formatMoney(cost.FixedMonthly))

	case "uptime":
		card.Value = humanDuration(time.Since(c.s.started))
		card.Detail = "since " + c.s.started.Format("2006-01-02 15:04 MST")
		card.Tone = "ok"
	}
	return card
}

// ---- Formatting -------------------------------------------------------------------------------

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

func humanBytes(b int64) string {
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := int64(unit), 0
	for n := b / unit; n >= unit && exp < 4; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(b)/float64(div), "KMGTP"[exp])
}

func humanAge(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	}
	return fmt.Sprintf("%dd ago", int(d.Hours()/24))
}

func humanDuration(d time.Duration) string {
	switch {
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh %dm", int(d.Hours()), int(d.Minutes())%60)
	}
	return fmt.Sprintf("%dd %dh", int(d.Hours()/24), int(d.Hours())%24)
}

// formatMoney formats with two decimals and thousands separators (e.g. 1,234.50).
func formatMoney(v float64) string {
	s := fmt.Sprintf("%.2f", v)
	whole, frac, _ := strings.Cut(s, ".")
	var b strings.Builder
	for i, ch := range whole {
		if i > 0 && (len(whole)-i)%3 == 0 && whole[i-1] != '-' {
			b.WriteByte(',')
		}
		b.WriteRune(ch)
	}
	return b.String() + "." + frac
}
