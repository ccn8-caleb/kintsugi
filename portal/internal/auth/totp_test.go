package auth

import (
	"encoding/base32"
	"testing"
	"time"
)

// RFC 6238 Appendix B test vectors (SHA-1, 8-digit codes truncated to the last 6 digits).
func TestTOTPCodeRFC6238Vectors(t *testing.T) {
	key := []byte("12345678901234567890")
	cases := []struct {
		unix int64
		want string // last 6 digits of the RFC's 8-digit value
	}{
		{59, "287082"},         // 94287082
		{1111111109, "081804"}, // 07081804
		{1111111111, "050471"}, // 14050471
		{1234567890, "005924"}, // 89005924
		{2000000000, "279037"}, // 69279037
	}
	for _, c := range cases {
		if got := totpCode(key, c.unix/totpPeriod); got != c.want {
			t.Errorf("t=%d: got %s, want %s", c.unix, got, c.want)
		}
	}
}

func TestVerifyTOTP(t *testing.T) {
	key := []byte("12345678901234567890")
	secret := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(key)
	now := time.Unix(1111111111, 0)
	current := totpCode(key, now.Unix()/totpPeriod)

	if !VerifyTOTP(secret, current, now) {
		t.Fatal("current code rejected")
	}
	if !VerifyTOTP(secret, current, now.Add(totpPeriod*time.Second)) {
		t.Error("code from previous step should be accepted (clock skew)")
	}
	if VerifyTOTP(secret, current, now.Add(3*totpPeriod*time.Second)) {
		t.Error("code from 3 steps ago should be rejected")
	}
	for _, bad := range []string{"", "12345", "1234567", "abcdef"} {
		if VerifyTOTP(secret, bad, now) {
			t.Errorf("malformed code %q accepted", bad)
		}
	}
	if VerifyTOTP("not base32!", current, now) {
		t.Error("invalid secret accepted")
	}
}

func TestMatchTOTPReturnsTheMatchedStep(t *testing.T) {
	key := []byte("12345678901234567890")
	secret := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(key)
	now := time.Unix(1111111111, 0)
	step := now.Unix() / totpPeriod

	if got, ok := MatchTOTP(secret, totpCode(key, step), now); !ok || got != step {
		t.Errorf("current code: step %d ok %v, want %d", got, ok, step)
	}
	// The code of the previous step is still accepted, and reports that step.
	if got, ok := MatchTOTP(secret, totpCode(key, step-1), now); !ok || got != step-1 {
		t.Errorf("previous code: step %d ok %v, want %d", got, ok, step-1)
	}
	if _, ok := MatchTOTP(secret, totpCode(key, step+2), now); ok {
		t.Error("code two steps ahead accepted")
	}
}
