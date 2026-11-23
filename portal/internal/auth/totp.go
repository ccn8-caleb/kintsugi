// Package auth contains credential primitives: TOTP codes and random tokens.
package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"net/url"
	"strings"
	"time"
)

const (
	totpPeriod = 30 // seconds per time step (RFC 6238 default)
	totpDigits = 6
	// totpSkew accepts codes from this many steps before/after now, to tolerate clock drift.
	totpSkew = 1
)

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

// VerifyTOTP reports whether code is a valid RFC 6238 code for the base32 secret at time now.
// It does not prevent reuse; callers that sign people in use MatchTOTP and
// record the returned step (see db.Store.ClaimTOTPStep).
func VerifyTOTP(base32Secret, code string, now time.Time) bool {
	_, ok := MatchTOTP(base32Secret, code, now)
	return ok
}

// MatchTOTP checks a code like VerifyTOTP and also returns the time step it
// matched (Unix time / 30 s). A code is valid for up to three steps (90 s) to
// tolerate clock drift, so recording the step is what makes codes single-use.
func MatchTOTP(base32Secret, code string, now time.Time) (step int64, ok bool) {
	key, err := b32.DecodeString(strings.ToUpper(strings.TrimSpace(base32Secret)))
	if err != nil || len(key) == 0 || len(code) != totpDigits {
		return 0, false
	}
	counter := now.Unix() / totpPeriod
	for offset := int64(-totpSkew); offset <= totpSkew; offset++ {
		if subtle.ConstantTimeCompare([]byte(totpCode(key, counter+offset)), []byte(code)) == 1 {
			return counter + offset, true
		}
	}
	return 0, false
}

// TOTPCode returns the code for a base32 secret at time now.
func TOTPCode(base32Secret string, now time.Time) (string, error) {
	key, err := b32.DecodeString(strings.ToUpper(strings.TrimSpace(base32Secret)))
	if err != nil {
		return "", fmt.Errorf("decode TOTP secret: %w", err)
	}
	return totpCode(key, now.Unix()/totpPeriod), nil
}

// totpCode computes the HOTP value (RFC 4226) for one counter step.
func totpCode(key []byte, counter int64) string {
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], uint64(counter))
	mac := hmac.New(sha1.New, key)
	mac.Write(buf[:])
	sum := mac.Sum(nil)

	offset := sum[len(sum)-1] & 0x0f
	bin := binary.BigEndian.Uint32(sum[offset:offset+4]) & 0x7fffffff
	return fmt.Sprintf("%0*d", totpDigits, bin%1_000_000)
}

// NewTOTPSecret returns a random 160-bit base32 secret (RFC 4226 recommended length).
func NewTOTPSecret() string {
	var b [20]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic("crypto/rand failed: " + err.Error())
	}
	return b32.EncodeToString(b[:])
}

// TOTPURI returns the otpauth:// URI that authenticator apps import (usually via QR code).
func TOTPURI(issuer, account, base32Secret string) string {
	label := url.PathEscape(issuer + ":" + account)
	q := url.Values{
		"secret":    {base32Secret},
		"issuer":    {issuer},
		"algorithm": {"SHA1"},
		"digits":    {fmt.Sprint(totpDigits)},
		"period":    {fmt.Sprint(totpPeriod)},
	}
	return "otpauth://totp/" + label + "?" + q.Encode()
}

// RandomToken returns a hex-encoded token with 192 bits of entropy.
func RandomToken() string {
	var b [24]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic("crypto/rand failed: " + err.Error()) // never happens on supported platforms
	}
	return hex.EncodeToString(b[:])
}

// HashToken returns the SHA-256 hex digest used to store tokens at rest.
func HashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}
