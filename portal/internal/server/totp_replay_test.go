package server

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ccn8-caleb/kintsugi/portal/internal/auth"
)

func totpAt(t *testing.T, secret string, at time.Time) string {
	t.Helper()
	code, err := auth.TOTPCode(secret, at)
	if err != nil {
		t.Fatal(err)
	}
	return code
}

func expectReused(t *testing.T, what string, r response, status int) {
	t.Helper()
	expectStatus(t, what, r, status)
	if !strings.Contains(r.Raw, "already used") {
		t.Errorf("%s: want an 'already used' message, got %s", what, r.Raw)
	}
}

// A code stays valid for up to 90 seconds (clock-drift window), but each code
// works once: replaying one someone saw or captured gets nowhere.
func TestTOTPCodesAreSingleUse(t *testing.T) {
	env := newTestEnv(t)
	secret := auth.NewTOTPSecret()
	email := env.createUser(roleAdmin, secret)
	now := time.Now()
	code := totpAt(t, secret, now)

	signIn := func(c *client, code string) response {
		return c.do("POST", "/api/v1/auth/login", map[string]string{"email": email, "password": testPassword, "totp": code})
	}
	invite := func(c *client, code string) response {
		return c.do("POST", "/api/v1/admin/invites", map[string]string{
			"email": "replay-" + auth.RandomToken()[:6] + "@test.local", "role": roleViewer, "confirmCode": code,
		})
	}

	admin := env.client()
	expectStatus(t, "first sign-in", signIn(admin, code), http.StatusOK)
	expectReused(t, "same code, second sign-in", signIn(env.client(), code), http.StatusUnauthorized)
	expectReused(t, "same code confirming an admin action", invite(admin, code), http.StatusForbidden)

	// The next code is accepted once (it is inside the ±1-step window already).
	next := totpAt(t, secret, now.Add(30*time.Second))
	expectStatus(t, "next code", invite(admin, next), http.StatusCreated)
	expectReused(t, "next code again", invite(admin, next), http.StatusForbidden)

	// Older codes are refused too, although they may still be inside the window.
	if r := signIn(env.client(), totpAt(t, secret, now.Add(-30*time.Second))); r.Status != http.StatusUnauthorized {
		t.Errorf("older code: status %d, want 401: %s", r.Status, r.Raw)
	}
}

// The code typed while enrolling signs the user in, so it is used up as well.
func TestEnrollmentCodeIsUsedUp(t *testing.T) {
	env := newTestEnv(t)
	admin := env.adminClient()
	email := "enroll-replay-" + auth.RandomToken()[:6] + "@test.local"
	r := admin.invite(email, roleOperator)
	expectStatus(t, "create invite", r, http.StatusCreated)
	token := tokenFromLink(t, r.Body["link"].(string))

	newUser := env.client()
	open := newUser.do("POST", "/api/v1/invites/open", map[string]string{"token": token})
	expectStatus(t, "open invite", open, http.StatusOK)
	secret := open.Body["totp"].(map[string]any)["secret"].(string)
	code := totpAt(t, secret, time.Now())
	accept := newUser.do("POST", "/api/v1/invites/accept", map[string]string{"token": token, "password": testPassword, "totp": code})
	expectStatus(t, "accept invite", accept, http.StatusOK)

	replay := env.client().do("POST", "/api/v1/auth/login", map[string]string{"email": email, "password": testPassword, "totp": code})
	expectReused(t, "enrollment code used to sign in", replay, http.StatusUnauthorized)
}

// Two requests racing with one code: exactly one wins.
func TestClaimTOTPStepIsAtomic(t *testing.T) {
	env := newTestEnv(t)
	id := env.userID(env.createUser(roleOperator, auth.NewTOTPSecret()))
	step := time.Now().Unix() / 30

	var wins atomic.Int32
	var wg sync.WaitGroup
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ok, err := env.store.ClaimTOTPStep(context.Background(), id, step)
			if err != nil {
				t.Error(err)
			}
			if ok {
				wins.Add(1)
			}
		}()
	}
	wg.Wait()
	if wins.Load() != 1 {
		t.Errorf("%d concurrent claims of one step succeeded, want exactly 1", wins.Load())
	}
	if ok, _ := env.store.ClaimTOTPStep(context.Background(), id, step-1); ok {
		t.Error("an older step was accepted after a newer one")
	}
	if ok, _ := env.store.ClaimTOTPStep(context.Background(), id, step+1); !ok {
		t.Error("the next step was refused")
	}
}
