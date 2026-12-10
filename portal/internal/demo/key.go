// Package demo builds the public demo's data: a synthetic organisation
// seeded through the portal's own API, a findings example repository, and
// the recorded API responses the static demo answers from.
// See docs/design/delivery-data-and-public-demo.md §5.
package demo

import (
	"net/url"
	"sort"
	"strings"
)

// Key is the canonical form of a request URL: the path, then the query
// parameters sorted by name and value, each encoded as JavaScript's
// encodeURIComponent does, with no "?" when there are none. The browser's
// demo layer (ui/src/lib/demo.ts) computes the same key, so a recording is
// found whatever order the page built its query in.
func Key(rawURL string) (string, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", err
	}
	q := u.Query()
	type pair struct{ k, v string }
	var pairs []pair
	for k, vs := range q {
		for _, v := range vs {
			pairs = append(pairs, pair{k, v})
		}
	}
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].k != pairs[j].k {
			return pairs[i].k < pairs[j].k
		}
		return pairs[i].v < pairs[j].v
	})
	var b strings.Builder
	b.WriteString(u.Path)
	for i, p := range pairs {
		if i == 0 {
			b.WriteByte('?')
		} else {
			b.WriteByte('&')
		}
		b.WriteString(encodeURIComponent(p.k))
		b.WriteByte('=')
		b.WriteString(encodeURIComponent(p.v))
	}
	return b.String(), nil
}

// encodeURIComponent escapes everything but A-Z a-z 0-9 - _ . ! ~ * ' ( ),
// as JavaScript's function of that name does (UTF-8, upper-case hex).
func encodeURIComponent(s string) string {
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if 'A' <= c && c <= 'Z' || 'a' <= c && c <= 'z' || '0' <= c && c <= '9' || strings.IndexByte("-_.!~*'()", c) >= 0 {
			b.WriteByte(c)
			continue
		}
		b.WriteByte('%')
		b.WriteByte(hex[c>>4])
		b.WriteByte(hex[c&15])
	}
	return b.String()
}
