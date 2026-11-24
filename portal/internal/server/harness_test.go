package server

// Integration test harness. Tests run against a real PostgreSQL database named
// by KINTSUGI_TEST_DATABASE_URL and are skipped when it is unset. The database
// schema is DROPPED and recreated, so the database name must contain "test".
//
//   docker exec kintsugi-postgres createdb -U kintsugi kintsugi_test
//   set -a; . ./.env; set +a   # POSTGRES_PASSWORD
//   KINTSUGI_TEST_DATABASE_URL="postgres://kintsugi:$POSTGRES_PASSWORD@localhost:5432/kintsugi_test?sslmode=disable" go test ./...

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"

	"github.com/ccn8-caleb/kintsugi/portal/internal/auth"
	"github.com/ccn8-caleb/kintsugi/portal/internal/config"
	"github.com/ccn8-caleb/kintsugi/portal/internal/db"
)

const (
	testAdminEmail    = "admin@test.local"
	testPassword      = "correct horse battery staple"
	testTOTPSecret    = "JBSWY3DPEHPK3PXP"
	testCLIToken      = "test-cli-token"
	testOtherSecret   = "KRSXG5CTMVRXEZLUKN2XAZLSKNSWG4TF"
	testSessionIdle   = time.Hour
	testServerTimeout = 5 * time.Second
)

var (
	dbOnce   sync.Once
	dbStore  *db.Store
	dbPool   *pgxpool.Pool
	dbSetErr error
)

// testDB returns a migrated store on a freshly reset schema (shared by all tests in the package).
func testDB(t *testing.T) (*db.Store, *pgxpool.Pool) {
	t.Helper()
	dsn := os.Getenv("KINTSUGI_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("KINTSUGI_TEST_DATABASE_URL not set; skipping integration test")
	}
	dbOnce.Do(func() {
		u, err := url.Parse(dsn)
		if err != nil || !strings.Contains(strings.TrimPrefix(u.Path, "/"), "test") {
			dbSetErr = errRefuse
			return
		}
		ctx := context.Background()
		dbPool, dbSetErr = pgxpool.New(ctx, dsn)
		if dbSetErr != nil {
			return
		}
		if _, dbSetErr = dbPool.Exec(ctx, `DROP SCHEMA public CASCADE; CREATE SCHEMA public;`); dbSetErr != nil {
			return
		}
		dbStore, dbSetErr = db.NewStore(ctx, dsn)
		if dbSetErr != nil {
			return
		}
		if dbSetErr = dbStore.EnsureBootstrapAdmin(ctx, testAdminEmail, testPassword, testTOTPSecret); dbSetErr != nil {
			return
		}
		dbSetErr = SeedStarterBlocks(ctx, dbStore, slog.New(slog.NewTextHandler(io.Discard, nil)))
	})
	if dbSetErr != nil {
		t.Fatalf("test database setup: %v", dbSetErr)
	}
	return dbStore, dbPool
}

var errRefuse = &refuseError{}

type refuseError struct{}

func (*refuseError) Error() string {
	return "KINTSUGI_TEST_DATABASE_URL must name a database containing \"test\" (its schema is dropped)"
}

type testEnv struct {
	t      *testing.T
	srv    *Server
	http   *httptest.Server
	store  *db.Store
	pool   *pgxpool.Pool
	cfg    config.Config
	logger *slog.Logger
}

// newTestEnv starts a portal server on a random port. mutate may adjust the config.
func newTestEnv(t *testing.T, mutate ...func(*config.Config)) *testEnv {
	t.Helper()
	store, pool := testDB(t)

	// Start the listener first so PUBLIC_URL (used for invite links and the
	// OIDC redirect URL) can point at it; the handler is attached below.
	var handler http.Handler
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(hs.Close)

	cfg := config.Config{
		PublicURL:          hs.URL,
		Port:               "0",
		AdminEmail:         testAdminEmail,
		CLIToken:           testCLIToken,
		GrafanaURL:         "http://grafana.test",
		RepoRoot:           testRepoWithPolicies(t),
		CookieSecure:       false, // httptest serves plain HTTP
		SessionIdleTimeout: testSessionIdle,
	}
	for _, m := range mutate {
		m(&cfg)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	ui := fstest.MapFS{
		"index.html":           {Data: []byte("<html>index</html>")},
		"login.html":           {Data: []byte("<html>login</html>")},
		"settings.html":        {Data: []byte("<html>settings</html>")},
		"favicon.ico":          {Data: []byte("ico")},
		"favicon.svg":          {Data: []byte("<svg/>")},
		"apple-touch-icon.png": {Data: []byte("png")},
		"invite.html":          {Data: []byte("<html>invite</html>")},
	}
	srv, err := New(context.Background(), cfg, store, logger, ui)
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	handler = srv.Handler()
	return &testEnv{t: t, srv: srv, http: hs, store: store, pool: pool, cfg: cfg, logger: logger}
}

// createUser inserts a local user directly (bypassing the admin API) and returns its email.
func (e *testEnv) createUser(role, totpSecret string) string {
	e.t.Helper()
	email := strings.ToLower(strings.ReplaceAll(e.t.Name(), "/", "-")) + "-" + role + "-" + auth.RandomToken()[:6] + "@test.local"
	hash, err := bcrypt.GenerateFromPassword([]byte(testPassword), bcrypt.MinCost)
	if err != nil {
		e.t.Fatal(err)
	}
	var id string
	err = e.pool.QueryRow(context.Background(), `
		INSERT INTO users (email, password_hash, role, totp_secret, totp_enabled)
		VALUES ($1, $2, $3, $4, TRUE) RETURNING id`, email, string(hash), role, totpSecret).Scan(&id)
	if err != nil {
		e.t.Fatalf("create user: %v", err)
	}
	if _, err := e.pool.Exec(context.Background(),
		`INSERT INTO auth_identities (user_id, provider, subject) VALUES ($1, 'local', $2)`, id, email); err != nil {
		e.t.Fatalf("create identity: %v", err)
	}
	return email
}

// client is a browser-like HTTP client with its own cookie jar.
type client struct {
	t    *testing.T
	base string
	hc   *http.Client
}

func (e *testEnv) client() *client {
	jar, _ := cookiejar.New(nil)
	return &client{t: e.t, base: e.http.URL, hc: &http.Client{
		Jar:     jar,
		Timeout: testServerTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}}
}

type response struct {
	Status int
	Header http.Header
	Body   map[string]any
	Raw    string
}

// do sends a request; body (if non-nil) is JSON-encoded. Extra headers are key/value pairs.
func (c *client) do(method, path string, body any, headers ...string) response {
	c.t.Helper()
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			c.t.Fatal(err)
		}
		rd = strings.NewReader(string(b))
	}
	req, err := http.NewRequest(method, c.base+path, rd)
	if err != nil {
		c.t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	out := response{Status: resp.StatusCode, Header: resp.Header, Raw: string(raw)}
	_ = json.Unmarshal(raw, &out.Body)
	return out
}

// allowCodeReuse forgets which authenticator codes were used for totpSecret.
// Codes are single-use (migration 010), and tests sign in and confirm actions
// many times within one 30-second step; TestTOTPCodesAreSingleUse covers the
// replay protection itself.
func allowCodeReuse(t *testing.T, totpSecret string) {
	t.Helper()
	if _, err := dbPool.Exec(context.Background(),
		`UPDATE users SET totp_last_step = NULL WHERE totp_secret = $1`, totpSecret); err != nil {
		t.Fatal(err)
	}
}

func (c *client) login(email, totpSecret string) response {
	c.t.Helper()
	allowCodeReuse(c.t, totpSecret)
	code, err := auth.TOTPCode(totpSecret, time.Now())
	if err != nil {
		c.t.Fatal(err)
	}
	return c.do("POST", "/api/v1/auth/login", map[string]string{
		"email": email, "password": testPassword, "totp": code,
	})
}

// mustLogin logs in and fails the test on anything but 200.
func (c *client) mustLogin(email, totpSecret string) {
	c.t.Helper()
	if r := c.login(email, totpSecret); r.Status != http.StatusOK {
		c.t.Fatalf("login %s: status %d: %s", email, r.Status, r.Raw)
	}
}

func expectStatus(t *testing.T, what string, r response, want int) {
	t.Helper()
	if r.Status != want {
		t.Errorf("%s: status %d, want %d (body: %s)", what, r.Status, want, strings.TrimSpace(r.Raw))
	}
}
