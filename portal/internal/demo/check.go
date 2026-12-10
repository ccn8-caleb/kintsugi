package demo

import (
	"fmt"
	"io/fs"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// The public demo must not ship anything that looks like a real person,
// host or address. CheckSite searches the built site for patterns rather
// than for a list of real values, which would itself publish them
// (docs/design/delivery-data-and-public-demo.md §5.6).
var (
	emailPattern = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)*\.[A-Za-z]{2,}`)
	ipv4Pattern  = regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}\b`)
	ipv6Pattern  = regexp.MustCompile(`(?i)(?:^|[^0-9a-z:_.-])((?:[0-9a-f]{0,4}:){2,7}[0-9a-f]{0,4})`)
	urlPattern   = regexp.MustCompile(`(?i)\b[a-z][a-z0-9+.-]*://([^/\s"'<>?#\\:]+)`)
)

// exampleDomains are the domains reserved for documentation (RFC 2606).
var exampleDomains = []string{"example.com", "example.net", "example.org"}

// allowedHosts may appear in a URL: the reserved example domains, the demo
// itself, and the public services the real UI and infra-nexus's public
// files link to.
var allowedHosts = append([]string{
	"kintsugi-demo.concatn8.com",
	"github.com", "raw.githubusercontent.com", "ghcr.io",
	"opensource.org", "fonts.googleapis.com", "fonts.gstatic.com",
}, exampleDomains...)

// allowedPrefixes are the addresses that name no real host: documentation
// ranges (RFC 5737, RFC 3849), loopback, unspecified, and private ranges
// (RFC 1918, RFC 4193), which the infra-nexus network code uses for VPCs.
var allowedPrefixes = func() []netip.Prefix {
	var out []netip.Prefix
	for _, p := range []string{
		"192.0.2.0/24", "198.51.100.0/24", "203.0.113.0/24", "2001:db8::/32",
		"127.0.0.0/8", "::1/128", "0.0.0.0/32", "::/128",
		"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "fc00::/7",
	} {
		out = append(out, netip.MustParsePrefix(p))
	}
	return out
}()

// CheckSite searches a built demo site and returns what looks real: emails
// outside the example domains, IP addresses outside the allowed ranges, and
// URLs to hosts not on the list. Each problem names the file.
//
// It reads what the build put there from data: every file under demo-api/
// (the recordings) and the HTML pages. The scripts and styles under _astro/
// are this repository's public source and its libraries, the same in every
// build, and full of URLs and addresses that are code, not data.
func CheckSite(dir string) ([]string, error) {
	if _, err := os.Stat(filepath.Join(dir, "demo-api", "manifest.json")); err != nil {
		return nil, fmt.Errorf("%s has no demo-api/manifest.json: not a demo build", dir)
	}
	var problems []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(dir, path)
		if !strings.HasPrefix(filepath.ToSlash(rel), "demo-api/") && filepath.Ext(path) != ".html" {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, p := range checkText(string(raw)) {
			problems = append(problems, rel+": "+p)
		}
		return nil
	})
	sort.Strings(problems)
	return problems, err
}

func checkText(s string) []string {
	seen := map[string]bool{}
	var out []string
	add := func(format string, v string) {
		if !seen[v] {
			seen[v] = true
			out = append(out, fmt.Sprintf(format, v))
		}
	}
	for _, m := range emailPattern.FindAllString(s, -1) {
		_, domain, _ := strings.Cut(m, "@")
		if !underAny(strings.ToLower(domain), exampleDomains) {
			add("email %s is not at an example domain", m)
		}
	}
	for _, m := range ipv4Pattern.FindAllString(s, -1) {
		if a, err := netip.ParseAddr(m); err == nil && !allowedAddr(a) {
			add("IP address %s is not in a documentation or private range", m)
		}
	}
	for _, m := range ipv6Pattern.FindAllStringSubmatch(s, -1) {
		if a, err := netip.ParseAddr(m[1]); err == nil && a.Is6() && !allowedAddr(a) {
			add("IP address %s is not in a documentation or private range", m[1])
		}
	}
	for _, m := range urlPattern.FindAllStringSubmatch(s, -1) {
		host := strings.ToLower(strings.TrimSuffix(m[1], "."))
		if host == "" || host == "localhost" {
			continue
		}
		if a, err := netip.ParseAddr(host); err == nil {
			if !allowedAddr(a) {
				add("URL host %s is not in a documentation or private range", host)
			}
			continue
		}
		if !underAny(host, allowedHosts) {
			add("URL host %s is not an example domain or an allowed public host", host)
		}
	}
	return out
}

func underAny(host string, domains []string) bool {
	for _, d := range domains {
		if host == d || strings.HasSuffix(host, "."+d) {
			return true
		}
	}
	return false
}

func allowedAddr(a netip.Addr) bool {
	a = a.Unmap()
	for _, p := range allowedPrefixes {
		if p.Contains(a) {
			return true
		}
	}
	return false
}
