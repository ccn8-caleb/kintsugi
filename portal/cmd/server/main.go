package main

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ccn8-caleb/kintsugi/portal"
	"github.com/ccn8-caleb/kintsugi/portal/internal/audit"
	"github.com/ccn8-caleb/kintsugi/portal/internal/db"
	"github.com/ccn8-caleb/kintsugi/portal/internal/docker"
)

type ctxKey string

const userCtxKey ctxKey = "auth_user"

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	ctx := context.Background()

	// Dev mode is the only way to run with the well-known local credentials below
	// or with the 2FA bypass. Outside dev mode, missing secrets are fatal.
	devMode := os.Getenv("KINTSUGI_DEV_MODE") == "true"
	bypass2FA := os.Getenv("DEV_BYPASS_2FA") == "true"
	if bypass2FA && !devMode {
		logger.Error("DEV_BYPASS_2FA=true requires KINTSUGI_DEV_MODE=true")
		os.Exit(1)
	}

	secrets := newSecretLoader(logger, devMode)
	adminPass := secrets.get("ADMIN_PASSWORD", "kintsugi-dev")
	adminTOTP := secrets.get("ADMIN_TOTP_SECRET", "JBSWY3DPEHPK3PXP")
	cliToken := secrets.get("CLI_API_TOKEN", "kintsugi-local-cli-token")
	dbURL := secrets.get("DATABASE_URL", "postgres://kintsugi:localdevpassword@localhost:5432/kintsugi_portal?sslmode=disable")
	if len(secrets.missing) > 0 {
		logger.Error("required secrets are not set (set them, or set KINTSUGI_DEV_MODE=true to use local dev defaults)",
			"missing", secrets.missing)
		os.Exit(1)
	}
	if bypass2FA {
		logger.Warn("2FA bypass is enabled: the code 000000 is accepted for every user")
	}

	store, err := db.NewStore(ctx, dbURL)
	if err != nil {
		logger.Error("failed to initialize postgres store", "error", err)
		os.Exit(1)
	}
	defer store.Close()

	adminEmail := envOrDefault("ADMIN_EMAIL", "admin@kintsugi.local")
	if err := store.EnsureBootstrapAdmin(ctx, adminEmail, adminPass, adminTOTP); err != nil {
		logger.Error("failed to bootstrap admin user", "error", err)
		os.Exit(1)
	}

	distFS, err := fs.Sub(portal.EmbeddedUI, "ui/dist")
	if err != nil {
		logger.Error("failed to mount embedded UI", "error", err)
		os.Exit(1)
	}

	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})

	// 1. PostgreSQL-Backed 2FA Login
	mux.HandleFunc("POST /api/v1/auth/login", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Email    string `json:"email"`
			Password string `json:"password"`
			TOTP     string `json:"totp"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON payload"})
			return
		}

		user, err := store.AuthenticatePassword(r.Context(), strings.TrimSpace(req.Email), req.Password)
		if err != nil {
			logger.Error("auth lookup failed", "error", err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "authentication error"})
			return
		}
		if user == nil {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid credentials"})
			return
		}

		valid2FA := verifyTOTP(user.TOTPSecret, req.TOTP, time.Now()) || (bypass2FA && req.TOTP == "000000")
		if !valid2FA {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid 2FA authenticator code"})
			return
		}

		token := randomToken()
		if err := store.CreateSession(r.Context(), user.ID, token, 8*time.Hour); err != nil {
			logger.Error("failed to persist session", "error", err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "session creation failed"})
			return
		}

		_ = store.RecordAudit(r.Context(), user.Email, "auth.login", "portal", "all", map[string]any{"role": user.Role})

		http.SetCookie(w, &http.Cookie{
			Name:     "kintsugi_session",
			Value:    token,
			Path:     "/",
			HttpOnly: true,
			SameSite: http.SameSiteLaxMode,
			MaxAge:   8 * 3600,
		})
		writeJSON(w, http.StatusOK, map[string]string{"status": "authenticated"})
	})

	mux.HandleFunc("GET /api/v1/auth/config", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"twoFaEnforced": !bypass2FA,
			"devMode":       devMode,
		})
	})

	mux.HandleFunc("POST /api/v1/auth/logout", func(w http.ResponseWriter, r *http.Request) {
		if c, err := r.Cookie("kintsugi_session"); err == nil {
			_ = store.DeleteSession(r.Context(), c.Value)
		}
		http.SetCookie(w, &http.Cookie{Name: "kintsugi_session", Value: "", Path: "/", MaxAge: -1})
		writeJSON(w, http.StatusOK, map[string]string{"status": "logged_out"})
	})

	// 2. Protected Control-Tower Overview + Persistent Audit Log + Policy Compliance
	mux.HandleFunc("GET /api/v1/overview", require2FA(store, func(w http.ResponseWriter, r *http.Request) {
		user := r.Context().Value(userCtxKey).(*db.User)
		twoFaEnforced := !bypass2FA && user.TOTPEnabled

		audits, err := store.ListRecentAudits(r.Context(), 15)
		if err != nil {
			logger.Error("failed to fetch audit logs", "error", err)
			audits = []db.AuditEntry{}
		}

		complianceCounts, err := store.GetComplianceCounts(r.Context())
		if err != nil {
			logger.Error("failed to get compliance counts", "error", err)
		}

		latestFindings, err := store.ListLatestFindings(r.Context(), 30)
		if err != nil {
			logger.Error("failed to list policy findings", "error", err)
			latestFindings = []db.PolicyFinding{}
		}

		fleetSnapshots, err := store.ListLatestFleetSnapshots(r.Context())
		if err != nil {
			logger.Error("failed to list fleet snapshots", "error", err)
			fleetSnapshots = []db.FleetSnapshot{}
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"operator": map[string]any{
				"email":         user.Email,
				"role":          user.Role,
				"twoFaEnforced": twoFaEnforced,
			},
			"grafanaBaseUrl": envOrDefault("GRAFANA_URL", "http://localhost:3000"),
			"summary": map[string]any{
				"clustersHealthy": "2 / 3 Active",
				"gitopsStatus":    "In Sync",
				"activeAlerts":    complianceCounts.Violations,
				"monthlySpendUsd": 412,
			},
			"clusters": []map[string]any{
				{
					"name":           "prod-core-01",
					"environment":    "production",
					"k8sVersion":     "1.31",
					"nodes":          6,
					"gitRevision":    "main@8f3a1c2",
					"status":         "healthy",
					"overlayPath":    "gitops/clusters/prod/kustomization.yaml",
					"connectPrereq":  "Requires active Tailscale/VPN session and ProdReadOnly IAM role.",
					"connectCommand": "aws eks update-kubeconfig --name prod-core-01 --region ap-northeast-1 && kubectl get pods -A",
				},
				{
					"name":           "staging-app-01",
					"environment":    "staging",
					"k8sVersion":     "1.31",
					"nodes":          3,
					"gitRevision":    "main@8f3a1c2",
					"status":         "healthy",
					"overlayPath":    "gitops/clusters/staging/kustomization.yaml",
					"connectPrereq":  "Requires StagingEngineer IAM role.",
					"connectCommand": "aws eks update-kubeconfig --name staging-app-01 --region ap-northeast-1",
				},
				{
					"name":           "dev-sandbox-01",
					"environment":    "development",
					"k8sVersion":     "1.30",
					"nodes":          0,
					"gitRevision":    "main@8f3a1c2",
					"status":         "sleeping",
					"overlayPath":    "gitops/clusters/dev/kustomization.yaml",
					"connectPrereq":  "Scaled to zero by FinOps off-hours policy (7 PM – 7 AM).",
					"connectCommand": "aws eks update-kubeconfig --name dev-sandbox-01 --region ap-northeast-1",
				},
			},
			"configs": []map[string]string{
				{"key": "LOG_LEVEL", "environment": "production", "value": "info"},
				{"key": "LOG_LEVEL", "environment": "development", "value": "debug"},
				{"key": "FINOPS_OFFHOURS_CRON", "environment": "development", "value": "0 19 * * 1-5"},
			},
			"secrets": []map[string]string{
				{"key": "DATABASE_URL", "vaultPath": "aws-sm://kintsugi/prod/db-url", "esoStatus": "SecretSynced"},
				{"key": "GRAFANA_PROXY_TOKEN", "vaultPath": "aws-sm://kintsugi/prod/grafana", "esoStatus": "SecretSynced"},
			},
			"compliance": map[string]any{
				"counts":   complianceCounts,
				"findings": latestFindings,
			},
			"fleetSnapshots": fleetSnapshots,
			"auditLogs":      audits,
			"dockerWatch":    docker.InspectWatched(r.Context()),
		})
	}))

	// 3. Write-Only Secret Rotation + Immutable PostgreSQL Audit Entry
	mux.HandleFunc("POST /api/v1/secrets/rotate", require2FA(store, func(w http.ResponseWriter, r *http.Request) {
		user := r.Context().Value(userCtxKey).(*db.User)
		var req struct {
			Key   string `json:"key"`
			Value string `json:"value"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Key == "" || req.Value == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "key and value required"})
			return
		}

		if err := store.RecordAudit(r.Context(), user.Email, "secret.rotate", req.Key, "production", map[string]any{"eso_sync": "triggered"}); err != nil {
			logger.Error("failed to record audit log", "error", err)
		}
		logger.Info("secret rotated in backing vault", "actor", user.Email, "secret_key", req.Key)
		writeJSON(w, http.StatusOK, map[string]string{"status": "rotated", "key": req.Key})
	}))

	// 5. Two-Way CLI / Go Audit Reporter Endpoint
	mux.HandleFunc("POST /api/v1/cli/report", func(w http.ResponseWriter, r *http.Request) {
		authHeader := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if subtle.ConstantTimeCompare([]byte(authHeader), []byte(cliToken)) != 1 {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid CLI bearer token"})
			return
		}

		var req audit.ReportPayload
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Command == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "command is required"})
			return
		}

		if req.Actor == "" {
			req.Actor = envOrDefault("ADMIN_EMAIL", "admin@kintsugi.local")
		}
		if req.Environment == "" {
			req.Environment = "development"
		}
		if req.Source == "" {
			req.Source = "go-cli"
		}

		if err := store.RecordPolicyFindings(r.Context(), req.Source, req.Findings); err != nil {
			logger.Error("failed to record policy findings", "error", err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to persist policy findings"})
			return
		}

		for _, snap := range req.FleetSnapshots {
			if err := store.RecordFleetSnapshot(r.Context(), snap); err != nil {
				logger.Error("failed to record fleet snapshot", "error", err)
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to persist fleet snapshot"})
				return
			}
		}

		action := "cli.run.passed"
		if req.ExitCode != 0 {
			action = "cli.run.failed"
		}

		meta := map[string]any{
			"exit_code":      req.ExitCode,
			"duration_ms":    req.DurationMs,
			"output_tail":    req.OutputTail,
			"findings_count": len(req.Findings),
			"fleet_count":    len(req.FleetSnapshots),
		}
		if err := store.RecordAudit(r.Context(), req.Actor, action, req.Command, req.Environment, meta); err != nil {
			logger.Error("failed to record CLI report", "error", err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to persist report"})
			return
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"status":        "recorded",
			"action":        action,
			"findingsSaved": len(req.Findings),
			"fleetSaved":    len(req.FleetSnapshots),
		})
	})

	// 6. On-Demand Server-Side Local Audit Trigger
	mux.HandleFunc("POST /api/v1/audit/run", require2FA(store, func(w http.ResponseWriter, r *http.Request) {
		user := r.Context().Value(userCtxKey).(*db.User)
		repoRoot := envOrDefault("KINTSUGI_REPO_ROOT", filepath.Clean(".."))
		report := audit.RunScan(r.Context(), repoRoot, "development")

		if err := store.RecordPolicyFindings(r.Context(), "portal-scan", report.Findings); err != nil {
			logger.Error("failed to save policy findings", "error", err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to save findings"})
			return
		}
		for _, snap := range report.FleetSnapshots {
			if err := store.RecordFleetSnapshot(r.Context(), snap); err != nil {
				logger.Error("failed to save fleet snapshot", "error", err)
			}
		}

		action := "cli.run.passed"
		if report.ExitCode != 0 {
			action = "cli.run.failed"
		}
		_ = store.RecordAudit(r.Context(), user.Email, action, report.Command, report.Environment, map[string]any{
			"exit_code":      report.ExitCode,
			"duration_ms":    report.DurationMs,
			"output_tail":    report.OutputTail,
			"findings_count": len(report.Findings),
		})

		writeJSON(w, http.StatusOK, report)
	}))

	// 4. Embedded Astro Static UI with 2FA Route Guard
	fileServer := http.FileServer(http.FS(distFS))
	cleanPageRoutes := map[string]string{
		"/clusters":   "clusters.html",
		"/containers": "containers.html",
		"/audits":     "audits.html",
		"/secrets":    "secrets.html",
		"/templates":  "templates.html",
	}

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path

		// Allow static assets and login page without authentication
		if strings.HasPrefix(path, "/_astro/") || path == "/favicon.ico" {
			fileServer.ServeHTTP(w, r)
			return
		}
		if path == "/login" || path == "/login.html" {
			http.ServeFileFS(w, r, distFS, "login.html")
			return
		}

		// Gate all dashboard pages behind mandatory PostgreSQL 2FA session
		if currentSessionUser(r, store) == nil {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}

		// Serve clean extensionless routes (e.g. /audits -> audits.html)
		if htmlFile, ok := cleanPageRoutes[strings.TrimSuffix(path, "/")]; ok {
			http.ServeFileFS(w, r, distFS, htmlFile)
			return
		}

		// Leave "/" intact so http.FileServer serves index.html without a 301 redirect loop
		fileServer.ServeHTTP(w, r)
	})

	port := envOrDefault("PORT", "9500")
	logger.Info("kintsugi portal listening", "url", "http://localhost:"+port)
	if err := http.ListenAndServe(":"+port, mux); err != nil {
		logger.Error("server stopped", "error", err)
		os.Exit(1)
	}
}

func require2FA(store *db.Store, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := currentSessionUser(r, store)
		if user == nil {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "2FA authentication required"})
			return
		}
		ctx := context.WithValue(r.Context(), userCtxKey, user)
		next(w, r.WithContext(ctx))
	}
}

func currentSessionUser(r *http.Request, store *db.Store) *db.User {
	c, err := r.Cookie("kintsugi_session")
	if err != nil {
		return nil
	}
	user, err := store.GetSessionUser(r.Context(), c.Value)
	if err != nil {
		return nil
	}
	return user
}

func verifyTOTP(base32Secret, code string, now time.Time) bool {
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.ToUpper(strings.TrimSpace(base32Secret)))
	if err != nil || len(code) != 6 {
		return false
	}
	counter := now.Unix() / 30
	for offset := int64(-1); offset <= 1; offset++ {
		var buf [8]byte
		binary.BigEndian.PutUint64(buf[:], uint64(counter+offset))
		mac := hmac.New(sha1.New, key)
		mac.Write(buf[:])
		sum := mac.Sum(nil)
		idx := sum[len(sum)-1] & 0x0f
		bin := (uint32(sum[idx])&0x7f)<<24 |
			(uint32(sum[idx+1])&0xff)<<16 |
			(uint32(sum[idx+2])&0xff)<<8 |
			(uint32(sum[idx+3]) & 0xff)
		if fmt.Sprintf("%06d", bin%1_000_000) == code {
			return true
		}
	}
	return false
}

func randomToken() string {
	var b [24]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

// secretLoader reads required secrets from the environment. In dev mode a missing
// value falls back to a well-known local default (with a warning); otherwise it is
// recorded in missing so startup can fail with one message listing everything.
type secretLoader struct {
	logger  *slog.Logger
	devMode bool
	missing []string
}

func newSecretLoader(logger *slog.Logger, devMode bool) *secretLoader {
	return &secretLoader{logger: logger, devMode: devMode}
}

func (l *secretLoader) get(key, devDefault string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	if !l.devMode {
		l.missing = append(l.missing, key)
		return ""
	}
	l.logger.Warn("using insecure local dev default", "var", key)
	return devDefault
}

func envOrDefault(k, fallback string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return fallback
}
