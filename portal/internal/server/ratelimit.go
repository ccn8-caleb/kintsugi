package server

import (
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"
)

// failureLimiter locks a key (an email or client IP) after too many failed
// attempts inside a sliding window. State is in memory, so limits are per
// server instance and reset on restart.
type failureLimiter struct {
	mu          sync.Mutex
	maxFailures int
	window      time.Duration
	lockout     time.Duration
	now         func() time.Time
	entries     map[string]*failureEntry
}

type failureEntry struct {
	failures    int
	windowStart time.Time
	lockedUntil time.Time
}

func newFailureLimiter(maxFailures int, window, lockout time.Duration) *failureLimiter {
	return &failureLimiter{
		maxFailures: maxFailures,
		window:      window,
		lockout:     lockout,
		now:         time.Now,
		entries:     map[string]*failureEntry{},
	}
}

// retryAfter returns how long key is still locked (0 if not locked).
func (l *failureLimiter) retryAfter(key string) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	if e, ok := l.entries[key]; ok {
		if d := e.lockedUntil.Sub(l.now()); d > 0 {
			return d
		}
	}
	return 0
}

// fail records a failed attempt for key.
func (l *failureLimiter) fail(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	e, ok := l.entries[key]
	if !ok || now.Sub(e.windowStart) > l.window {
		e = &failureEntry{windowStart: now}
		l.entries[key] = e
	}
	e.failures++
	if e.failures >= l.maxFailures {
		e.lockedUntil = now.Add(l.lockout)
		e.failures = 0
		e.windowStart = now
	}
}

// reset clears key after a successful attempt.
func (l *failureLimiter) reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.entries, key)
}

// sweep drops entries that are neither locked nor inside an active window.
func (l *failureLimiter) sweep() {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	for k, e := range l.entries {
		if now.After(e.lockedUntil) && now.Sub(e.windowStart) > l.window {
			delete(l.entries, k)
		}
	}
}

// loginGuard combines per-account and per-client-IP limits for credential checks.
type loginGuard struct {
	byAccount *failureLimiter
	byIP      *failureLimiter
}

func newLoginGuard() *loginGuard {
	return &loginGuard{
		// 5 wrong attempts for one account in 15 min → that account is locked for 15 min.
		byAccount: newFailureLimiter(5, 15*time.Minute, 15*time.Minute),
		// 20 wrong attempts from one IP in 15 min → that IP is locked for 15 min.
		byIP: newFailureLimiter(20, 15*time.Minute, 15*time.Minute),
	}
}

func (g *loginGuard) retryAfter(account, ip string) time.Duration {
	return max(g.byAccount.retryAfter(account), g.byIP.retryAfter(ip))
}

func (g *loginGuard) fail(account, ip string) {
	g.byAccount.fail(account)
	g.byIP.fail(ip)
}

func (g *loginGuard) succeed(account string) {
	g.byAccount.reset(account)
}

func (g *loginGuard) sweep() {
	g.byAccount.sweep()
	g.byIP.sweep()
}

// clientIP returns the TCP peer address. X-Forwarded-For is deliberately
// ignored: it is client-controlled unless a trusted proxy sets it.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func writeTooManyAttempts(w http.ResponseWriter, wait time.Duration) {
	w.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
	writeError(w, http.StatusTooManyRequests, "too many failed attempts; try again later")
}
