package server

// Configs & Secrets: the inventory built by internal/secrets from the
// repository checkout, watched containers and the secret store (metadata only).

import (
	"context"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/ccn8-caleb/kintsugi/portal/internal/secrets"
)

const secretsCacheTTL = time.Minute

type secretsCache struct {
	mu    sync.Mutex
	at    time.Time
	inv   secrets.Inventory
	store secrets.Store
	// storeErr: the backend could not be set up (e.g. no AWS region); reported, not fatal.
	storeErr error
}

// newSecretStore builds the configured backend (nil when none is configured).
func newSecretStore(ctx context.Context, backend, prefix, ssmEndpoint, baoAddr, baoToken, baoMount, baoNamespace string) (secrets.Store, error) {
	switch backend {
	case "aws-ssm":
		return secrets.NewSSM(ctx, prefix, ssmEndpoint)
	case "openbao":
		return secrets.NewOpenBao(baoAddr, baoToken, baoMount, prefix, baoNamespace)
	}
	return nil, nil
}

// unavailableStore stands in for a backend that failed to initialise, so the
// page and Integrations show why.
type unavailableStore struct{ name string }

func (u unavailableStore) Name() string                            { return u.name }
func (u unavailableStore) Location() string                        { return "" }
func (u unavailableStore) RotateCommand(secrets.StoreEntry) string { return "" }
func (u unavailableStore) List(context.Context) ([]secrets.StoreEntry, []string, error) {
	return nil, nil, nil
}

// secretsInventory returns the inventory, rebuilt at most once a minute (or on refresh).
func (s *Server) secretsInventory(ctx context.Context, refresh bool) secrets.Inventory {
	c := &s.secretsCache
	c.mu.Lock()
	defer c.mu.Unlock()
	if !refresh && !c.at.IsZero() && time.Since(c.at) < secretsCacheTTL {
		return c.inv
	}
	in := secrets.Input{
		Declared: secrets.ScanRepository(os.DirFS(s.cfg.RepoRoot)),
		Now:      time.Now(),
		MaxAge:   time.Duration(s.cfg.SecretsMaxAgeDays) * 24 * time.Hour,
		Store:    c.store,
	}
	var warnings []string
	if containers, err := s.docker.List(ctx); err == nil {
		in.Runtime, warnings = secrets.CollectRuntime(ctx, containers, s.docker.EnvNames)
	} else {
		warnings = append(warnings, "Docker not readable, so the runtime layer is empty: "+err.Error())
	}
	switch {
	case c.storeErr != nil:
		in.StoreErr = c.storeErr
	case c.store != nil:
		listCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		entries, storeWarnings, err := c.store.List(listCtx)
		cancel()
		in.Entries, in.StoreErr = entries, err
		warnings = append(warnings, storeWarnings...)
	}
	inv := secrets.Build(in)
	inv.Warnings = append(inv.Warnings, warnings...)
	c.inv, c.at = inv, time.Now()
	return inv
}

func (s *Server) handleSecretsInventory(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.secretsInventory(r.Context(), r.URL.Query().Get("refresh") == "1"))
}
