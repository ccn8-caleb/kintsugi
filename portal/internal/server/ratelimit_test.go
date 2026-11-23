package server

import (
	"testing"
	"time"
)

func TestFailureLimiter(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	l := newFailureLimiter(3, time.Minute, 5*time.Minute)
	l.now = func() time.Time { return now }

	l.fail("a")
	l.fail("a")
	if l.retryAfter("a") != 0 {
		t.Fatal("locked before reaching the limit")
	}
	l.fail("a")
	if got := l.retryAfter("a"); got != 5*time.Minute {
		t.Fatalf("expected 5m lockout, got %v", got)
	}
	if l.retryAfter("b") != 0 {
		t.Fatal("unrelated key locked")
	}

	now = now.Add(5*time.Minute + time.Second)
	if l.retryAfter("a") != 0 {
		t.Fatal("lockout did not expire")
	}
}

func TestFailureLimiterWindowExpiry(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	l := newFailureLimiter(3, time.Minute, time.Minute)
	l.now = func() time.Time { return now }

	l.fail("a")
	l.fail("a")
	now = now.Add(2 * time.Minute) // window expires; count starts over
	l.fail("a")
	if l.retryAfter("a") != 0 {
		t.Fatal("failures from an expired window should not count")
	}
}

func TestFailureLimiterResetAndSweep(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	l := newFailureLimiter(2, time.Minute, time.Minute)
	l.now = func() time.Time { return now }

	l.fail("a")
	l.reset("a")
	l.fail("a")
	if l.retryAfter("a") != 0 {
		t.Fatal("reset should clear earlier failures")
	}

	now = now.Add(2 * time.Minute)
	l.sweep()
	if len(l.entries) != 0 {
		t.Fatalf("sweep left %d stale entries", len(l.entries))
	}
}
