package demo

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"

	"github.com/ccn8-caleb/kintsugi/portal/internal/audit"
	"github.com/ccn8-caleb/kintsugi/portal/internal/auth"
	"github.com/ccn8-caleb/kintsugi/portal/internal/github"
	"github.com/ccn8-caleb/kintsugi/portal/internal/server"
)

// The demo's people. Each role signs in as one of them when recording.
const (
	AdminEmail    = "avery@example.com"
	OperatorEmail = "jordan@example.com"
	ViewerEmail   = "sam@example.net"
)

// Roles are recorded in this order.
var Roles = []string{"viewer", "operator", "admin"}

// SeedInput is what Seed needs besides the running server.
type SeedInput struct {
	BaseURL  string // the in-process server
	CLIToken string
	Pool     *pgxpool.Pool
	Store    github.Store // takes the GitHub data, as the sync would save it
	Now      time.Time
	// ExampleRepo is the findings example written by WriteExampleRepo; it is
	// also the server's repository (KINTSUGI_REPO_ROOT).
	ExampleRepo string
	// InfraNexus is a copy of infra-nexus to scan, with Kintsugi's rules in
	// its .kintsugi/policies (it has none of its own).
	InfraNexus string
}

// Clients are signed-in API clients, one per role.
type Clients map[string]*Client

// Seed fills a fresh portal with the demo organisation, through the
// portal's own API wherever one exists, so the audit log and stored data are
// what real use produces. Only users and the GitHub data are inserted directly, and timestamps
// are spread back over the last weeks afterwards.
func Seed(ctx context.Context, in SeedInput) (Clients, error) {
	creds := map[string]credentials{}
	for _, u := range []struct{ email, role string }{{AdminEmail, "admin"}, {OperatorEmail, "operator"}, {ViewerEmail, "viewer"}, {"casey@example.org", "viewer"}} {
		c, err := createUser(ctx, in.Pool, u.email, u.role)
		if err != nil {
			return nil, fmt.Errorf("user %s: %w", u.email, err)
		}
		creds[u.email] = c
	}

	clients := Clients{}
	for role, email := range map[string]string{"admin": AdminEmail, "operator": OperatorEmail, "viewer": ViewerEmail} {
		c, err := login(in.BaseURL, email, creds[email])
		if err != nil {
			return nil, err
		}
		clients[role] = c
	}
	admin, operator, viewer := clients["admin"], clients["operator"], clients["viewer"]
	// confirm is the admin's step-up code. Codes are single-use per 30-second
	// step, and the seed confirms several actions within one.
	confirm := func() (string, error) {
		if err := allowCodeReuse(ctx, in.Pool, AdminEmail); err != nil {
			return "", err
		}
		return auth.TOTPCode(creds[AdminEmail].totpSecret, time.Now())
	}
	cli := &Client{base: in.BaseURL, hc: &http.Client{Timeout: time.Minute}, bearer: in.CLIToken}

	steps := []struct {
		what string
		run  func() error
	}{
		{"environments", func() error {
			envs := server.EnvironmentSettings{
				Environments: []server.Environment{
					{Slug: "development", Name: "Development", Colour: "#4f9cf0"},
					{Slug: "staging", Name: "Staging", Colour: "#e4ba6a"},
					{Slug: "production", Name: "Production", Colour: "#e0626b"},
				},
				ComposeProjects: map[string]string{"shop": "production", "monitoring": "development"},
				HostDefault:     "development",
			}
			return admin.Expect("PUT", "/api/v1/settings/environments", envs, http.StatusOK, nil)
		}},
		{"hosting cost", func() error {
			return admin.Expect("PUT", "/api/v1/settings/hosting-cost", server.HostingCost{PowerWatts: 85, PricePerKWh: 0.31, Currency: "EUR",
				FixedMonthly: 42, FixedNote: "Internet line and the spare drive"}, http.StatusOK, nil)
		}},
		{"invite", func() error {
			code, err := confirm()
			if err != nil {
				return err
			}
			return admin.Expect("POST", "/api/v1/admin/invites", map[string]any{"email": "riley@example.org", "role": "operator", "confirmCode": code}, http.StatusCreated, nil)
		}},
		{"disable a user", func() error {
			var list struct {
				Users []struct{ ID, Email string }
			}
			if err := admin.Expect("GET", "/api/v1/admin/users", nil, http.StatusOK, &list); err != nil {
				return err
			}
			for _, u := range list.Users {
				if u.Email == "casey@example.org" {
					code, err := confirm()
					if err != nil {
						return err
					}
					return admin.Expect("PATCH", "/api/v1/admin/users/"+u.ID, map[string]any{"disabled": true, "confirmCode": code}, http.StatusOK, nil)
				}
			}
			return fmt.Errorf("casey@example.org is not listed")
		}},
		{"access token", func() error {
			return viewer.Expect("POST", "/api/v1/me/tokens", map[string]any{"name": "Team wall display", "expiresInDays": 90}, http.StatusCreated, nil)
		}},
		{"policy scan of the example", func() error {
			return uploadScan(ctx, cli, in.ExampleRepo, "production", "go-cli", OperatorEmail, audit.Options{})
		}},
		{"policy scan of infra-nexus", func() error {
			if in.InfraNexus == "" {
				return nil
			}
			return uploadScan(ctx, cli, in.InfraNexus, "staging", "infra-nexus", OperatorEmail,
				audit.Options{K8sRoot: "kubernetes", TerraformRoots: []string{"modules", "environments"}})
		}},
		{"portal scan", func() error {
			return operator.Expect("POST", "/api/v1/audit/run", nil, http.StatusOK, nil)
		}},
		{"pipelines and repositories", func() error {
			runs, err := seedPipelines(cli, in.Now)
			if err != nil {
				return err
			}
			return seedRepositories(ctx, in.Store, in.Now, runs)
		}},
		{"templates", func() error { return seedTemplates(admin, operator, viewer) }},
		{"policy change", func() error {
			def := map[string]any{
				"id": "docker-watch-labels", "description": "Watched containers must declare kintsugi.watch and kintsugi.tier labels",
				"scope": "docker_label", "environment": "all", "severity": "warn", "enabled": true,
				"require": []map[string]any{{"key": "kintsugi.watch"}, {"key": "kintsugi.tier", "oneOf": []string{"app", "data", "edge", "observability"}}},
			}
			var created struct{ ID string }
			if err := operator.Expect("POST", "/api/v1/policy-changes", map[string]any{"action": "upsert", "definition": def}, http.StatusCreated, &created); err != nil {
				return err
			}
			return operator.Expect("POST", "/api/v1/policy-changes/"+created.ID+"/submit", nil, http.StatusOK, nil)
		}},
		{"dashboards", func() error {
			cards := []string{"containers", "container_cpu", "container_memory", "host_memory", "host_storage", "policy_violations",
				"compliance", "last_scan", "pipelines", "audit_events", "monthly_cost", "templates"}
			for _, c := range []*Client{admin, operator, viewer} {
				if err := c.Expect("PUT", "/api/v1/me/dashboard", map[string]any{"cards": cards}, http.StatusOK, nil); err != nil {
					return err
				}
			}
			return nil
		}},
		{"container view", func() error {
			return viewer.Expect("PUT", "/api/v1/me/container-view", map[string]any{"view": "tile"}, http.StatusOK, nil)
		}},
	}
	for _, s := range steps {
		if err := s.run(); err != nil {
			return nil, fmt.Errorf("seed %s: %w", s.what, err)
		}
	}
	if err := spreadHistory(ctx, in.Pool, in.Now); err != nil {
		return nil, fmt.Errorf("seed history: %w", err)
	}
	return clients, nil
}

// credentials sign a seeded user in. The password is random and lives only
// for the build: no one signs in to the demo.
type credentials struct{ password, totpSecret string }

// createUser inserts a user, as an admin's invitation would have.
func createUser(ctx context.Context, pool *pgxpool.Pool, email, role string) (credentials, error) {
	creds := credentials{password: auth.RandomToken(), totpSecret: auth.NewTOTPSecret()}
	hash, err := bcrypt.GenerateFromPassword([]byte(creds.password), bcrypt.MinCost)
	if err != nil {
		return creds, err
	}
	var id string
	err = pool.QueryRow(ctx, `
		INSERT INTO users (email, password_hash, role, totp_secret, totp_enabled)
		VALUES ($1, $2, $3, $4, TRUE)
		ON CONFLICT (email) DO UPDATE SET password_hash = EXCLUDED.password_hash, role = EXCLUDED.role,
			totp_secret = EXCLUDED.totp_secret, totp_enabled = TRUE
		RETURNING id`, email, string(hash), role, creds.totpSecret).Scan(&id)
	if err != nil {
		return creds, err
	}
	_, err = pool.Exec(ctx, `INSERT INTO auth_identities (user_id, provider, subject) VALUES ($1, 'local', $2) ON CONFLICT DO NOTHING`, id, email)
	return creds, err
}

// login signs in through the portal's login, with the password and a code.
func login(base, email string, creds credentials) (*Client, error) {
	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, err
	}
	c := &Client{base: base, hc: &http.Client{Jar: jar, Timeout: time.Minute}}
	code, err := auth.TOTPCode(creds.totpSecret, time.Now())
	if err != nil {
		return nil, err
	}
	if err := c.Expect("POST", "/api/v1/auth/login", map[string]string{"email": email, "password": creds.password, "totp": code}, http.StatusOK, nil); err != nil {
		return nil, fmt.Errorf("sign in as %s: %w", email, err)
	}
	return c, nil
}

func allowCodeReuse(ctx context.Context, pool *pgxpool.Pool, email string) error {
	_, err := pool.Exec(ctx, `UPDATE users SET totp_last_step = NULL WHERE email = $1`, email)
	return err
}

// uploadScan scans repo as kintsugi-audit does and uploads the report.
func uploadScan(ctx context.Context, cli *Client, repo, env, source, actor string, opts audit.Options) error {
	rules := audit.LoadPolicies(os.DirFS(repo), audit.PoliciesDir)
	if !rules.Found {
		return fmt.Errorf("%s has no %s", repo, audit.PoliciesDir)
	}
	opts.RepoRoot, opts.Environment, opts.Rules, opts.RuleProblems, opts.Source = repo, env, rules.Rules, rules.Problems, source
	report := audit.RunScan(ctx, opts)
	report.Actor = actor
	report.Command = "kintsugi-audit -env=" + env
	return cli.Expect("POST", "/api/v1/cli/report", report, http.StatusOK, nil)
}

// Client calls the portal's API, signed in or with a bearer token.
type Client struct {
	base   string
	hc     *http.Client
	bearer string
}

// Do sends a request and returns the status and body.
func (c *Client) Do(method, path string, body any) (int, []byte, error) {
	var rd io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return 0, nil, err
		}
		rd = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, c.base+path, rd)
	if err != nil {
		return 0, nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.bearer != "" {
		req.Header.Set("Authorization", "Bearer "+c.bearer)
	}
	res, err := c.hc.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	return res.StatusCode, raw, err
}

// Expect sends a request, fails unless it gets status want, and decodes the
// response into out (if not nil).
func (c *Client) Expect(method, path string, body any, want int, out any) error {
	status, raw, err := c.Do(method, path, body)
	if err != nil {
		return fmt.Errorf("%s %s: %w", method, path, err)
	}
	if status != want {
		return fmt.Errorf("%s %s: status %d, want %d: %s", method, path, status, want, bytes.TrimSpace(raw))
	}
	if out != nil {
		return json.Unmarshal(raw, out)
	}
	return nil
}
