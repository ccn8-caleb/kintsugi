package server

import (
	"net/http"
	"strings"
)

// Extensionless page routes → built HTML files and the minimum role to view them.
var pageRoutes = map[string]struct {
	file    string
	minRole string
}{
	"/clusters":              {"clusters.html", roleViewer},
	"/containers":            {"containers.html", roleViewer},
	"/audits":                {"audits.html", roleViewer},
	"/repositories":          {"repositories.html", roleViewer},
	"/pipelines":             {"pipelines.html", roleViewer},
	"/secrets":               {"secrets.html", roleViewer},
	"/templates":             {"templates.html", roleViewer},
	"/templates/use":         {"templates/use.html", roleViewer},
	"/templates/edit":        {"templates/edit.html", roleOperator},
	"/templates/blocks/edit": {"templates/blocks/edit.html", roleOperator},
	"/settings":              {"settings.html", roleViewer},
}

// Old page URLs that moved into /settings.
var movedPages = map[string]string{
	"/admin":      "/settings#users",
	"/admin.html": "/settings#users",
}

// Icons the browser fetches on every page, the sign-in page included.
var publicAssets = map[string]bool{"/favicon.ico": true, "/favicon.svg": true, "/apple-touch-icon.png": true}

// Pages anyone can load: signing in and accepting an invitation.
var publicPages = map[string]string{
	"/login":       "login.html",
	"/login.html":  "login.html",
	"/invite":      "invite.html",
	"/invite.html": "invite.html",
}

// uiHandler serves the embedded Astro site. Assets and public pages are open;
// every other page requires a session (and a role, for restricted pages).
func (s *Server) uiHandler() http.Handler {
	fileServer := http.FileServer(http.FS(s.ui))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path

		if strings.HasPrefix(path, "/_astro/") {
			// Build assets have content hashes in their names: cache them for good.
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			gzipIfAccepted(fileServer).ServeHTTP(w, r)
			return
		}
		if publicAssets[path] {
			w.Header().Set("Cache-Control", "public, max-age=86400")
			fileServer.ServeHTTP(w, r)
			return
		}
		if file, ok := publicPages[path]; ok {
			http.ServeFileFS(w, r, s.ui, file)
			return
		}

		user := s.sessionUser(r)
		if user == nil {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}

		if to, ok := movedPages[strings.TrimSuffix(path, "/")]; ok {
			http.Redirect(w, r, to, http.StatusMovedPermanently)
			return
		}

		route := strings.TrimSuffix(path, "/")
		if strings.HasSuffix(route, ".html") {
			// Don't let /templates/edit.html bypass the role check on /templates/edit.
			route = strings.TrimSuffix(route, ".html")
		}
		if page, ok := pageRoutes[route]; ok {
			if roleRank[user.Role] < roleRank[page.minRole] {
				http.Redirect(w, r, "/", http.StatusSeeOther)
				return
			}
			http.ServeFileFS(w, r, s.ui, page.file)
			return
		}
		// "/" falls through so FileServer serves index.html without a redirect loop.
		fileServer.ServeHTTP(w, r)
	})
}
