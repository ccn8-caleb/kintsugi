package server

import (
	"net/http/httptest"
	"net/netip"
	"testing"

	"github.com/ccn8-caleb/kintsugi/portal/internal/config"
)

func TestClientIPBehindTrustedProxies(t *testing.T) {
	trusted := []netip.Prefix{netip.MustParsePrefix("10.0.1.0/24"), netip.MustParsePrefix("127.0.0.1/32")}
	cases := []struct {
		name    string
		proxies []netip.Prefix
		peer    string
		xff     []string // one entry per header line
		want    string
	}{
		{"no trusted proxies: header ignored", nil, "10.0.1.5:443", []string{"203.0.113.9"}, "10.0.1.5"},
		{"trusted proxy forwards the client", trusted, "10.0.1.5:443", []string{"203.0.113.9"}, "203.0.113.9"},
		{"client-supplied entries are ignored", trusted, "10.0.1.5:443", []string{"6.6.6.6, 203.0.113.9"}, "203.0.113.9"},
		{"two trusted proxies in a row", trusted, "127.0.0.1:443", []string{"203.0.113.9, 10.0.1.7"}, "203.0.113.9"},
		{"untrusted peer: header ignored", trusted, "198.51.100.2:443", []string{"203.0.113.9"}, "198.51.100.2"},
		{"trusted proxy without header", trusted, "10.0.1.5:443", nil, "10.0.1.5"},
		{"malformed entry: nearest known address", trusted, "10.0.1.5:443", []string{"203.0.113.9, not-an-ip"}, "10.0.1.5"},
		{"several header lines", trusted, "10.0.1.5:443", []string{"6.6.6.6", "203.0.113.9"}, "203.0.113.9"},
		{"IPv6 client", trusted, "10.0.1.5:443", []string{"2001:db8::1"}, "2001:db8::1"},
		{"only trusted hops: leftmost", trusted, "10.0.1.5:443", []string{"10.0.1.9"}, "10.0.1.9"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := &Server{cfg: config.Config{TrustedProxies: c.proxies}}
			r := httptest.NewRequest("POST", "/api/v1/auth/login", nil)
			r.RemoteAddr = c.peer
			for _, v := range c.xff {
				r.Header.Add("X-Forwarded-For", v)
			}
			if got := s.clientIP(r); got != c.want {
				t.Errorf("clientIP = %s, want %s", got, c.want)
			}
		})
	}
}

// A reverse proxy on this machine connects from loopback while serving
// someone else, so forwarded requests never get the dev bypass.
func TestBypassRefusedForProxiedLoopbackRequests(t *testing.T) {
	s := &Server{cfg: config.Config{DevMode: true, Bypass2FA: true}}
	for _, h := range []string{"X-Forwarded-For", "X-Real-Ip", "Forwarded"} {
		r := httptest.NewRequest("POST", "/api/v1/auth/login", nil)
		r.RemoteAddr = "127.0.0.1:51000"
		r.Header.Set(h, "for=203.0.113.9")
		if s.bypass2FA(r) {
			t.Errorf("bypass honoured for a loopback request with %s", h)
		}
	}
}
