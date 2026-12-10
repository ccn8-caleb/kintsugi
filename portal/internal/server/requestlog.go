package server

import (
	"log/slog"
	"net/http"
	"sync/atomic"
	"time"
)

// logRequests logs each request twice, when it starts and when it finishes
// (LOG_REQUESTS=true), with an id that pairs the two lines. A request that
// never finishes shows up as a start without an end, and one that never reached
// the server doesn't show up at all.
//
// Only the method and path are logged. Query strings can carry codes and
// tokens (the OIDC callback's ?code=), and headers and bodies are never logged.
func logRequests(logger *slog.Logger, next http.Handler) http.Handler {
	var seq atomic.Uint64
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := seq.Add(1)
		start := time.Now()
		logger.Info("request started", "id", id, "method", r.Method, "path", r.URL.Path)
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		defer func() {
			logger.Info("request finished", "id", id, "method", r.Method, "path", r.URL.Path,
				"status", rec.status, "duration_ms", time.Since(start).Milliseconds(),
				"client_gone", r.Context().Err() != nil)
		}()
		next.ServeHTTP(rec, r)
	})
}

// statusRecorder remembers the status code a handler sent.
type statusRecorder struct {
	http.ResponseWriter
	status int
	wrote  bool
}

func (r *statusRecorder) WriteHeader(code int) {
	if !r.wrote {
		r.status, r.wrote = code, true
	}
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Write(b []byte) (int, error) {
	r.wrote = true
	return r.ResponseWriter.Write(b)
}

// Unwrap lets http.ResponseController reach the underlying writer.
func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }
