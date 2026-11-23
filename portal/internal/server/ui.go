package server

import (
	"net/http"
	"strings"
)

// Extensionless page routes → built HTML files (e.g. /audits → audits.html).
var pageRoutes = map[string]string{
	"/clusters":   "clusters.html",
	"/containers": "containers.html",
	"/audits":     "audits.html",
	"/secrets":    "secrets.html",
	"/templates":  "templates.html",
}

// uiHandler serves the embedded Astro site. Assets and the login page are
// public; every other page requires a session.
func (s *Server) uiHandler() http.Handler {
	fileServer := http.FileServer(http.FS(s.ui))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path

		if strings.HasPrefix(path, "/_astro/") || path == "/favicon.ico" {
			fileServer.ServeHTTP(w, r)
			return
		}
		if path == "/login" || path == "/login.html" {
			http.ServeFileFS(w, r, s.ui, "login.html")
			return
		}

		if s.sessionUser(r) == nil {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}

		if htmlFile, ok := pageRoutes[strings.TrimSuffix(path, "/")]; ok {
			http.ServeFileFS(w, r, s.ui, htmlFile)
			return
		}
		// "/" falls through so FileServer serves index.html without a redirect loop.
		fileServer.ServeHTTP(w, r)
	})
}
