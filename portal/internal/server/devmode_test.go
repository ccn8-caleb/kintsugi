package server

import (
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http/httptest"
	"testing"

	"github.com/ccn8-caleb/kintsugi/portal/internal/config"
	"github.com/ccn8-caleb/kintsugi/portal/internal/db"
)

// The dev-mode bypass code works only for connections from this machine
// (including port forwarding to localhost), never over the network.
func TestBypass2FAOnlyFromLoopback(t *testing.T) {
	s := &Server{cfg: config.Config{DevMode: true, Bypass2FA: true}}
	cases := map[string]bool{
		"127.0.0.1:51000":          true,
		"[::1]:51000":              true,
		"[::ffff:127.0.0.1]:51000": true,
		"100.101.102.103:51000":    false, // a tailnet peer
		"172.18.0.5:51000":         false, // a container, e.g. Traefik on the proxy network
		"192.168.1.20:51000":       false,
		"not-an-address":           false,
	}
	for remote, want := range cases {
		r := httptest.NewRequest("POST", "/api/v1/auth/login", nil)
		r.RemoteAddr = remote
		if got := s.bypass2FA(r); got != want {
			t.Errorf("bypass2FA from %s = %v, want %v", remote, got, want)
		}
		if got := s.checkTOTP(r, &db.User{}, "000000") == totpOK; got != want {
			t.Errorf("checkTOTP(000000) from %s accepted = %v, want %v", remote, got, want)
		}

		// The login page only advertises the bypass where it works.
		rec := httptest.NewRecorder()
		s.handleAuthConfig(rec, r)
		var body struct {
			TwoFaEnforced bool `json:"twoFaEnforced"`
		}
		if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body.TwoFaEnforced == want {
			t.Errorf("auth config from %s: twoFaEnforced = %v", remote, body.TwoFaEnforced)
		}
	}

	off := &Server{cfg: config.Config{DevMode: true}}
	r := httptest.NewRequest("POST", "/api/v1/auth/login", nil)
	r.RemoteAddr = "127.0.0.1:51000"
	if off.bypass2FA(r) || off.checkTOTP(r, &db.User{}, "000000") == totpOK {
		t.Error("bypass honoured although DEV_BYPASS_2FA is off")
	}
}

func TestListenAddresses(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	// Dev mode: loopback only (::1 may be skipped on IPv4-only hosts).
	s := &Server{cfg: config.Config{Port: "0", ListenAddrs: []string{"127.0.0.1", "::1"}}, logger: logger}
	listeners, err := s.listen()
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range listeners {
		if ip := l.Addr().(*net.TCPAddr).IP; !ip.IsLoopback() {
			t.Errorf("dev mode listens on %s", l.Addr())
		}
		_ = l.Close()
	}

	// Default outside dev mode: every interface.
	s = &Server{cfg: config.Config{Port: "0"}, logger: logger}
	listeners, err = s.listen()
	if err != nil {
		t.Fatal(err)
	}
	if len(listeners) != 1 || !listeners[0].Addr().(*net.TCPAddr).IP.IsUnspecified() {
		t.Errorf("default listeners = %v", listeners[0].Addr())
	}
	_ = listeners[0].Close()
}
