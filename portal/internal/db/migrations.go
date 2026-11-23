package db

import "embed"

// migrationsFS holds the SQL migrations applied by Store.migrate, in filename order.
//
//go:embed migrations/*.sql
var migrationsFS embed.FS
