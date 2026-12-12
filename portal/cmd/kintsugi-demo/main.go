// Command kintsugi-demo builds the public demo's data: it seeds a portal in
// a database it creates for the purpose, scans the findings example and
// infra-nexus with the real scanner, and records every API response the
// demo's pages read, for each role. See docs/design/delivery-data-and-public-demo.md §5.
//
//	DEMO_BUILD_DATABASE_URL=postgres://… go run ./cmd/kintsugi-demo -infra-nexus ../../infra-nexus -out ui/dist-demo/demo-api
//	go run ./cmd/kintsugi-demo -check ui/dist-demo
//
// DEMO_BUILD_DATABASE_URL is a Postgres server it may create databases on;
// the database it names is used only to create and drop
// kintsugi_demo_build_<random>, which holds everything.
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ccn8-caleb/kintsugi/portal/internal/auth"
	"github.com/ccn8-caleb/kintsugi/portal/internal/config"
	"github.com/ccn8-caleb/kintsugi/portal/internal/db"
	"github.com/ccn8-caleb/kintsugi/portal/internal/demo"
	"github.com/ccn8-caleb/kintsugi/portal/internal/server"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "kintsugi-demo:", err)
		os.Exit(1)
	}
}

func run() error {
	out := flag.String("out", "ui/dist-demo/demo-api", "where to write the recordings (inside the demo UI build)")
	infraNexus := flag.String("infra-nexus", "", "a checkout of infra-nexus to scan (required)")
	infraNexusRef := flag.String("infra-nexus-ref", "", "what the checkout is, e.g. v0.1.3 (default: git describe)")
	kintsugiRoot := flag.String("kintsugi-root", "..", "this repository's root, for its policy rules and VERSION")
	check := flag.String("check", "", "only check a built demo site (the UI build with the recordings) for anything that looks real, and exit")
	flag.Parse()

	if *check != "" {
		problems, err := demo.CheckSite(*check)
		if err != nil {
			return err
		}
		if len(problems) > 0 {
			return fmt.Errorf("%s has %d thing(s) that look real:\n  %s", *check, len(problems), strings.Join(problems, "\n  "))
		}
		fmt.Printf("%s: no real-looking emails, addresses or hosts\n", *check)
		return nil
	}

	adminURL := os.Getenv("DEMO_BUILD_DATABASE_URL")
	if adminURL == "" {
		return errors.New("set DEMO_BUILD_DATABASE_URL to a Postgres server it may create a database on")
	}
	if *infraNexus == "" {
		return errors.New("-infra-nexus is required: the demo shows its scan")
	}
	ref := *infraNexusRef
	commit, err := git(*infraNexus, "rev-parse", "HEAD")
	if err != nil {
		return fmt.Errorf("-infra-nexus %s: %w", *infraNexus, err)
	}
	if ref == "" {
		if ref, err = git(*infraNexus, "describe", "--tags", "--always"); err != nil {
			return err
		}
	}

	// The build talks to its own in-process server and its database only.
	// Anything else the portal would call (Grafana, a secret store, an
	// identity provider) is refused before a name is even looked up, and
	// fails the build: a recording must not depend on, or reveal, where it
	// was built.
	attempts := refuseOutgoing()

	ctx := context.Background()
	dsn, drop, err := createDatabase(ctx, adminURL)
	if err != nil {
		return err
	}
	defer drop()

	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	store, err := db.NewStore(ctx, dsn) // runs the migrations
	if err != nil {
		return err
	}
	defer store.Close()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := server.SeedStarterBlocks(ctx, store, logger); err != nil {
		return err
	}

	repo, err := os.MkdirTemp("", "kintsugi-demo-repo-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(repo)
	if err := demo.WriteExampleRepo(repo, filepath.Join(*kintsugiRoot, ".kintsugi", "policies")); err != nil {
		return err
	}
	// infra-nexus has no rules of its own; it's scanned with Kintsugi's, from a copy.
	nexus, err := os.MkdirTemp("", "kintsugi-demo-infra-nexus-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(nexus)
	if err := os.CopyFS(nexus, os.DirFS(*infraNexus)); err != nil {
		return fmt.Errorf("copying infra-nexus: %w", err)
	}
	if err := os.CopyFS(filepath.Join(nexus, ".kintsugi", "policies"), os.DirFS(filepath.Join(repo, ".kintsugi", "policies"))); err != nil {
		return err
	}

	now := time.Now().UTC().Truncate(time.Second)
	cfg := config.Config{
		Port: "0", PublicURL: "https://kintsugi-demo.concatn8.com", RepoRoot: repo,
		AdminEmail: demo.AdminEmail, CLIToken: auth.RandomToken(),
		SessionIdleTimeout: time.Hour, AuditRetention: 400 * 24 * time.Hour, PipelineRetention: 400 * 24 * time.Hour,
		// No Grafana: the portal would probe it, and the demo shows its links disabled.
		SecretsMaxAgeDays: 90,
		// The pages show the sync as on. Nothing runs one: its data is seeded.
		GitHubSources: demo.GitHubSources(), GitHubSyncInterval: 15 * time.Minute, GitHubRetention: 400 * 24 * time.Hour,
	}
	srv, err := server.New(ctx, cfg, store, logger, fstest.MapFS{})
	if err != nil {
		return err
	}
	sources, err := demo.Sources(now)
	if err != nil {
		return err
	}
	srv.UseSources(sources)
	hs := httptest.NewServer(srv.Handler())
	defer hs.Close()

	clients, err := demo.Seed(ctx, demo.SeedInput{
		BaseURL: hs.URL, CLIToken: cfg.CLIToken, Pool: pool, Store: store, Now: now,
		ExampleRepo: repo, InfraNexus: nexus,
	})
	if err != nil {
		return err
	}
	if err := os.RemoveAll(*out); err != nil {
		return err
	}
	version, err := os.ReadFile(filepath.Join(*kintsugiRoot, "VERSION"))
	if err != nil {
		return err
	}
	manifest, err := demo.Record(clients, srv.DemoRoutes(), *out, demo.Manifest{
		Built: now, Version: strings.TrimSpace(string(version)),
		InfraNexus: &demo.InfraNexusInfo{Ref: ref, Commit: commit},
	})
	if err != nil {
		return err
	}
	if err := demo.RecordComputed(clients["admin"], *out); err != nil {
		return err
	}
	if tried := attempts(); len(tried) > 0 {
		return fmt.Errorf("the portal tried to reach %s during the build; give it a seeded source instead", strings.Join(tried, ", "))
	}
	fmt.Printf("recorded the demo into %s (infra-nexus %s): %d viewer, %d operator, %d admin responses\n",
		*out, ref, manifest.Counts["viewer"], manifest.Counts["operator"], manifest.Counts["admin"])
	return nil
}

// createDatabase creates kintsugi_demo_build_<random> and returns its URL
// and a function that drops it. It refuses to go on if the database already
// holds tables: the build must never record a database it didn't make.
func createDatabase(ctx context.Context, adminURL string) (string, func(), error) {
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		return "", nil, err
	}
	name := "kintsugi_demo_build_" + hex.EncodeToString(b)
	admin, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		return "", nil, fmt.Errorf("DEMO_BUILD_DATABASE_URL: %w", err)
	}
	// name is ours: lowercase letters, digits and underscores only.
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		admin.Close(ctx)
		return "", nil, fmt.Errorf("creating %s: %w", name, err)
	}
	drop := func() {
		dctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if _, err := admin.Exec(dctx, "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)"); err != nil {
			fmt.Fprintf(os.Stderr, "kintsugi-demo: could not drop %s: %v\n", name, err)
		}
		admin.Close(dctx)
	}
	u, err := url.Parse(adminURL)
	if err != nil {
		drop()
		return "", nil, err
	}
	u.Path = "/" + name
	dsn := u.String()

	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		drop()
		return "", nil, err
	}
	defer conn.Close(ctx)
	var tables int
	if err := conn.QueryRow(ctx, `SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = 'public'`).Scan(&tables); err != nil || tables > 0 {
		drop()
		return "", nil, fmt.Errorf("%s is not empty (%d tables, %v): refusing to record it", name, tables, err)
	}
	return dsn, drop, nil
}

// refuseOutgoing makes HTTP clients that use the default transport refuse
// every address but loopback, and returns what was refused.
func refuseOutgoing() func() []string {
	var mu sync.Mutex
	var tried []string
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	http.DefaultTransport = &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, _, err := net.SplitHostPort(addr)
			if ip := net.ParseIP(host); err == nil && ip != nil && ip.IsLoopback() {
				return dialer.DialContext(ctx, network, addr)
			}
			mu.Lock()
			tried = append(tried, addr)
			mu.Unlock()
			return nil, fmt.Errorf("kintsugi-demo: no outgoing connections during the build (%s)", addr)
		},
	}
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(tried)
	}
}

func git(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Stderr = io.Discard
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}
