package portal

import "embed"

//go:embed all:ui/dist
var EmbeddedUI embed.FS

//go:embed internal/db/migrations/*.sql
var EmbeddedMigrations embed.FS
