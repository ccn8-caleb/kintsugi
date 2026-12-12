package server

import (
	"net/http"
	"strings"
)

// access is who may call a route. The router applies it (wrap), so a route
// can't be added without choosing one.
type access int

const (
	accessUnset access = iota
	// accessPublic: no session. Sign-in, and endpoints whose one-time token
	// in the request is the credential (invitations, the VSCode extension).
	accessPublic
	accessSession  // any signed-in user, or a personal access token
	accessViewer   // role viewer or higher
	accessOperator // role operator or higher
	accessAdmin    // role admin
	accessCLI      // the kintsugi-audit CLI token (CLI_API_TOKEN)
)

var accessRole = map[access]string{accessViewer: roleViewer, accessOperator: roleOperator, accessAdmin: roleAdmin}

// demoMode is what the public demo (docs/design/delivery-data-and-public-demo.md §5)
// does with a route. The demo has no server: the build records responses,
// and the browser answers from them.
type demoMode int

const (
	demoUnset demoMode = iota
	// demoRecord: a GET recorded for each role (public ones too: every
	// page reads the branding from /api/v1/auth/config).
	demoRecord
	// demoKeep: a write the demo keeps in the visitor's tab (sessionStorage).
	demoKeep
	// demoComputed: a POST that computes from its input (a preview, a
	// dry-run). Recorded for the inputs the demo offers; other input gets
	// "runs on the server in a full install".
	demoComputed
	// demoRefuse: refused with "Not available in the demo".
	demoRefuse
	// demoAbsent: no page in the demo calls it: sign-in, the CLI, and what
	// only the VSCode extension uses (generations, block render, policy check).
	demoAbsent
)

// DemoModes names the demo modes, as the demo build and the browser use them.
var DemoModes = map[demoMode]string{demoRecord: "record", demoKeep: "keep", demoComputed: "computed", demoRefuse: "refuse", demoAbsent: "absent"}

// DemoRoute is an API route as the demo build sees it.
type DemoRoute struct {
	Pattern string `json:"pattern"` // "METHOD /path", path parameters in braces
	Method  string `json:"method"`
	Path    string `json:"path"`
	Mode    string `json:"mode"` // a DemoModes value
	// Access is who may call it: public, session, viewer, operator, admin
	// or cli. The demo refuses a kept write the visitor's role may not make.
	Access string `json:"access"`
}

// accessNames names the access rules, as routes.txt and the demo show them.
var accessNames = map[access]string{accessPublic: "public", accessSession: "session", accessViewer: "viewer", accessOperator: "operator", accessAdmin: "admin", accessCLI: "cli"}

// DemoRoutes lists every API route with its demo mode.
func (s *Server) DemoRoutes() []DemoRoute {
	var out []DemoRoute
	for _, r := range s.routes() {
		out = append(out, DemoRoute{Pattern: r.pattern, Method: r.method(), Path: r.path(), Mode: DemoModes[r.demo], Access: accessNames[r.access]})
	}
	return out
}

// route is one API endpoint.
type route struct {
	pattern string // "METHOD /path", as http.ServeMux reads it
	access  access
	// sessionOnly refuses personal access tokens (managing users and tokens
	// needs the portal in a browser).
	sessionOnly bool
	handler     http.HandlerFunc
	demo        demoMode
}

func (r route) method() string {
	m, _, _ := strings.Cut(r.pattern, " ")
	return m
}

func (r route) path() string {
	_, p, _ := strings.Cut(r.pattern, " ")
	return p
}

// wrap applies the route's access check to its handler.
func (s *Server) wrap(r route) http.HandlerFunc {
	h := r.handler
	if r.sessionOnly {
		h = sessionOnly(h)
	}
	switch r.access {
	case accessPublic:
		return h
	case accessSession:
		return s.requireSession(h)
	case accessViewer, accessOperator, accessAdmin:
		return s.requireRole(accessRole[r.access], h)
	case accessCLI:
		return s.requireCLIToken(h)
	}
	panic("route " + r.pattern + " has no access rule")
}

// routes lists every API endpoint. Handler registers them, and tests check
// each one's access rule and demo mode.
func (s *Server) routes() []route {
	rs := []route{
		{pattern: "GET /healthz", access: accessPublic, demo: demoAbsent, handler: func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte("ok"))
		}},

		// Authentication
		{pattern: "POST /api/v1/auth/login", access: accessPublic, demo: demoAbsent, handler: s.handleLogin},
		{pattern: "POST /api/v1/auth/logout", access: accessPublic, demo: demoAbsent, handler: s.handleLogout},
		{pattern: "GET /api/v1/auth/config", access: accessPublic, demo: demoRecord, handler: s.handleAuthConfig},
		{pattern: "POST /api/v1/auth/oidc/{provider}/start", access: accessPublic, demo: demoAbsent, handler: s.handleOIDCStart},
		{pattern: "GET /api/v1/auth/oidc/{provider}/callback", access: accessPublic, demo: demoAbsent, handler: s.handleOIDCCallback},

		// The signed-in user
		{pattern: "GET /api/v1/me", access: accessSession, demo: demoRecord, handler: s.handleMe},
		{pattern: "GET /api/v1/me/tokens", access: accessSession, sessionOnly: true, demo: demoRecord, handler: s.handleListTokens},
		{pattern: "POST /api/v1/me/tokens", access: accessSession, sessionOnly: true, demo: demoRefuse, handler: s.handleCreateToken},
		{pattern: "DELETE /api/v1/me/tokens/{id}", access: accessSession, sessionOnly: true, demo: demoRefuse, handler: s.handleRevokeToken},
		{pattern: "PUT /api/v1/me/container-view", access: accessViewer, demo: demoKeep, handler: s.handleSetContainerView},
		{pattern: "PUT /api/v1/me/dashboard", access: accessViewer, demo: demoKeep, handler: s.handleSetDashboardCards},

		// Dashboard data and settings
		{pattern: "GET /api/v1/overview", access: accessViewer, demo: demoRecord, handler: s.handleOverview},
		{pattern: "GET /api/v1/secrets", access: accessViewer, demo: demoRecord, handler: s.handleSecretsInventory},
		{pattern: "GET /api/v1/workloads", access: accessViewer, demo: demoRecord, handler: s.handleWorkloads},
		{pattern: "GET /api/v1/dashboard", access: accessViewer, demo: demoRecord, handler: s.handleDashboard},
		{pattern: "PUT /api/v1/settings/branding", access: accessAdmin, demo: demoRefuse, handler: s.handleSetBranding},
		{pattern: "GET /api/v1/settings/integrations", access: accessOperator, demo: demoRecord, handler: s.handleIntegrations},
		{pattern: "GET /api/v1/environments", access: accessViewer, demo: demoRecord, handler: s.handleGetEnvironments},
		{pattern: "PUT /api/v1/settings/environments", access: accessAdmin, demo: demoRefuse, handler: s.handleSetEnvironments},
		{pattern: "GET /api/v1/settings/hosting-cost", access: accessViewer, demo: demoRecord, handler: s.handleGetHostingCost},
		{pattern: "PUT /api/v1/settings/hosting-cost", access: accessAdmin, demo: demoRefuse, handler: s.handleSetHostingCost},
		{pattern: "GET /api/v1/settings/github-sync", access: accessViewer, demo: demoRecord, handler: s.handleGetGitHubSyncSettings},
		{pattern: "PUT /api/v1/settings/github-sync", access: accessAdmin, demo: demoRefuse, handler: s.handleSetGitHubSyncSettings},

		// Uploads from the kintsugi-audit CLI
		{pattern: "GET /api/v1/cli/policy-rules", access: accessCLI, demo: demoAbsent, handler: s.handleCLIPolicyRules},
		{pattern: "POST /api/v1/cli/report", access: accessCLI, demo: demoAbsent, handler: s.handleCLIReport},
		{pattern: "POST /api/v1/cli/pipeline-report", access: accessCLI, demo: demoAbsent, handler: s.handleCLIPipelineReport},

		// GitHub repositories, pull requests and CI runs (decision 006).
		{pattern: "POST /api/v1/github/sync", access: accessOperator, demo: demoRefuse, handler: s.handleGitHubSync},
		{pattern: "GET /api/v1/github/repositories", access: accessViewer, demo: demoRecord, handler: s.handleListGitHubRepositories},
		{pattern: "GET /api/v1/github/repositories/{owner}/{repo}", access: accessViewer, demo: demoRecord, handler: s.handleGetGitHubRepository},
		{pattern: "GET /api/v1/github/pull-requests", access: accessViewer, demo: demoRecord, handler: s.handleListGitHubPullRequests},

		// Pipelines (bh run reports)
		{pattern: "GET /api/v1/pipelines", access: accessViewer, demo: demoRecord, handler: s.handleListPipelines},
		{pattern: "GET /api/v1/pipelines/run", access: accessViewer, demo: demoRecord, handler: s.handleGetPipelineRun},
		{pattern: "GET /api/v1/pipelines/steps", access: accessViewer, demo: demoRecord, handler: s.handlePipelineSteps},

		// Audits and policies
		{pattern: "POST /api/v1/audit/run", access: accessOperator, demo: demoRefuse, handler: s.handleRunAudit},
		{pattern: "GET /api/v1/audit/findings", access: accessViewer, demo: demoRecord, handler: s.handleAuditFindings},
		{pattern: "GET /api/v1/audit/log", access: accessViewer, demo: demoRecord, handler: s.handleAuditLog},
		{pattern: "GET /api/v1/policies", access: accessViewer, demo: demoRecord, handler: s.handleListPolicies},
		{pattern: "POST /api/v1/policies/dry-run", access: accessViewer, demo: demoComputed, handler: s.handlePolicyDryRun},
		{pattern: "POST /api/v1/policies/check", access: accessViewer, demo: demoAbsent, handler: s.handlePolicyCheck},
		{pattern: "POST /api/v1/policy-changes", access: accessOperator, demo: demoRefuse, handler: s.handleCreatePolicyChange},
		{pattern: "PUT /api/v1/policy-changes/{id}", access: accessOperator, demo: demoRefuse, handler: s.handleUpdatePolicyChange},
		{pattern: "POST /api/v1/policy-changes/{id}/submit", access: accessOperator, demo: demoRefuse, handler: s.policyTransition("submit")},
		{pattern: "POST /api/v1/policy-changes/{id}/withdraw", access: accessOperator, demo: demoRefuse, handler: s.policyTransition("withdraw")},
		{pattern: "POST /api/v1/policy-changes/{id}/approve", access: accessAdmin, demo: demoRefuse, handler: s.policyTransition("approve")},
		{pattern: "POST /api/v1/policy-changes/{id}/request-changes", access: accessAdmin, demo: demoRefuse, handler: s.policyTransition("request-changes")},
		{pattern: "POST /api/v1/policy-changes/{id}/land", access: accessOperator, demo: demoRefuse, handler: s.handlePolicyChangeLand},

		// User administration (mutations also need step-up confirmation)
		{pattern: "GET /api/v1/admin/users", access: accessAdmin, sessionOnly: true, demo: demoRecord, handler: s.handleListUsers},
		{pattern: "PATCH /api/v1/admin/users/{id}", access: accessAdmin, sessionOnly: true, demo: demoRefuse, handler: s.handleUpdateUser},
		{pattern: "POST /api/v1/admin/users/{id}/reset", access: accessAdmin, sessionOnly: true, demo: demoRefuse, handler: s.handleResetUser},
		{pattern: "DELETE /api/v1/admin/users/{id}", access: accessAdmin, sessionOnly: true, demo: demoRefuse, handler: s.handleDeleteUser},
		{pattern: "POST /api/v1/admin/invites", access: accessAdmin, sessionOnly: true, demo: demoRefuse, handler: s.handleCreateInvite},
		{pattern: "DELETE /api/v1/admin/invites/{id}", access: accessAdmin, sessionOnly: true, demo: demoRefuse, handler: s.handleRevokeInvite},

		// Template builder. Viewers see published versions and can preview
		// them; operators create and edit drafts; admins publish.
		{pattern: "GET /api/v1/template-blocks", access: accessViewer, demo: demoRecord, handler: s.handleListBlocks},
		{pattern: "GET /api/v1/template-blocks/{id}", access: accessViewer, demo: demoRecord, handler: s.handleGetBlock},
		{pattern: "POST /api/v1/template-blocks/{id}/render", access: accessViewer, demo: demoAbsent, handler: s.handleRenderBlock},
		{pattern: "POST /api/v1/template-blocks", access: accessOperator, demo: demoKeep, handler: s.handleCreateBlock},
		{pattern: "PUT /api/v1/template-blocks/{id}", access: accessOperator, demo: demoKeep, handler: s.handleUpdateBlock},
		{pattern: "POST /api/v1/template-blocks/{id}/new-version", access: accessOperator, demo: demoKeep, handler: s.handleNewBlockVersion},
		{pattern: "GET /api/v1/templates", access: accessViewer, demo: demoRecord, handler: s.handleListTemplates},
		{pattern: "GET /api/v1/templates/{id}", access: accessViewer, demo: demoRecord, handler: s.handleGetTemplate},
		{pattern: "POST /api/v1/templates", access: accessOperator, demo: demoKeep, handler: s.handleCreateTemplate},
		{pattern: "PUT /api/v1/templates/{id}", access: accessOperator, demo: demoKeep, handler: s.handleUpdateTemplate},
		{pattern: "POST /api/v1/templates/{id}/new-version", access: accessOperator, demo: demoKeep, handler: s.handleNewTemplateVersion},
		{pattern: "POST /api/v1/templates/preview", access: accessViewer, demo: demoComputed, handler: s.handlePreview},
		{pattern: "POST /api/v1/templates/add-block", access: accessOperator, demo: demoComputed, handler: s.handleAddBlock},
		{pattern: "POST /api/v1/templates/{id}/generate", access: accessViewer, demo: demoAbsent, handler: s.handleGenerate},
		{pattern: "GET /api/v1/generations", access: accessViewer, demo: demoAbsent, handler: s.handleListGenerations},
		{pattern: "GET /api/v1/generations/{id}", access: accessViewer, demo: demoAbsent, handler: s.handleGetGeneration},
		{pattern: "GET /api/v1/generations/{id}/zip", access: accessViewer, demo: demoAbsent, handler: s.handleGenerationZip},
		{pattern: "POST /api/v1/generations/{id}/regenerate", access: accessViewer, demo: demoAbsent, handler: s.handleRegenerate},

		// VSCode extension: the generation's one-time token is the credential.
		{pattern: "GET /api/v1/generations/{id}/files", access: accessPublic, demo: demoAbsent, handler: s.handleFetchGenerationFiles},
		{pattern: "POST /api/v1/generations/{id}/applied", access: accessPublic, demo: demoAbsent, handler: s.handleGenerationApplied},

		// Invitation acceptance: the one-time token is the credential.
		{pattern: "POST /api/v1/invites/open", access: accessPublic, demo: demoAbsent, handler: s.handleOpenInvite},
		{pattern: "POST /api/v1/invites/accept", access: accessPublic, demo: demoAbsent, handler: s.handleAcceptInvite},
	}

	// Review steps, the same for blocks and templates.
	for _, kind := range []struct{ name, path string }{{"block", "/api/v1/template-blocks"}, {"template", "/api/v1/templates"}} {
		rs = append(rs,
			route{pattern: "POST " + kind.path + "/{id}/submit", access: accessOperator, demo: demoKeep, handler: s.transition(kind.name, "submit")},
			route{pattern: "POST " + kind.path + "/{id}/publish", access: accessAdmin, demo: demoKeep, handler: s.transition(kind.name, "publish")},
			route{pattern: "POST " + kind.path + "/{id}/request-changes", access: accessAdmin, demo: demoKeep, handler: s.transition(kind.name, "request-changes")},
			route{pattern: "POST " + kind.path + "/{id}/deprecate", access: accessAdmin, demo: demoKeep, handler: s.transition(kind.name, "deprecate")},
			route{pattern: "DELETE " + kind.path + "/{id}", access: accessOperator, demo: demoKeep, handler: s.handleCatalogDelete(kind.name)},
			route{pattern: "POST " + kind.path + "/{id}/hide", access: accessAdmin, demo: demoKeep, handler: s.handleCatalogHide(kind.name, true)},
			route{pattern: "POST " + kind.path + "/{id}/unhide", access: accessAdmin, demo: demoKeep, handler: s.handleCatalogHide(kind.name, false)},
		)
	}
	return rs
}
