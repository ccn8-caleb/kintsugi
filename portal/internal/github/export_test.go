package github

import "time"

// SetClock sets the syncer's clock, for tests.
func SetClock(s *Syncer, now func() time.Time) { s.now = now }
