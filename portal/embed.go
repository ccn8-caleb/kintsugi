// Package portal embeds the built Astro UI into the server binary.
package portal

import "embed"

// EmbeddedUI is the static site from ui/dist. Build it first
// (npm --prefix ui run build); go build fails while ui/dist is missing.
//
//go:embed all:ui/dist
var EmbeddedUI embed.FS
