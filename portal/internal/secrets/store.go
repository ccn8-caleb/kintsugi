package secrets

import (
	"context"
	"strings"
)

// maxStoreEntries bounds one listing; more is reported as a warning.
const maxStoreEntries = 2000

// Store lists secret store metadata. Implementations never read values.
type Store interface {
	// Name is the backend: aws-ssm | openbao.
	Name() string
	// Location describes where it reads (region or address, and prefix), for people.
	Location() string
	// List returns metadata for every entry under the configured prefix.
	List(ctx context.Context) ([]StoreEntry, []string, error)
	// RotateCommand is a CLI command that sets a new value, read from the
	// terminal (never part of the command), for the given entry.
	RotateCommand(e StoreEntry) string
}

// shellQuote single-quotes s for POSIX shells.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
