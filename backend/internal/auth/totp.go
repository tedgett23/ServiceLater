package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1" //nolint:gosec // TOTP (RFC 6238) as authenticator apps implement it is HMAC-SHA1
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

// Time-based one-time codes (RFC 6238) for two-step sign-in (security review M5): six digits, a 30-second step,
// HMAC-SHA1, as every authenticator app reads an otpauth:// address. A code is good for its step and one either side
// (clock drift), and never twice: the caller keeps the last step used.

const (
	totpStep   = 30
	totpDigits = 6
	totpDrift  = 1 // steps either side
)

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

// NewTOTPSecret is a new random secret (160 bits), base32 as authenticator apps take it.
func NewTOTPSecret() string {
	b := make([]byte, 20)
	_, _ = rand.Read(b)
	return b32.EncodeToString(b)
}

// TOTPCode is the code for a secret at a time.
func TOTPCode(secret string, at time.Time) string {
	return totpAt(secret, at.Unix()/totpStep)
}

func totpAt(secret string, step int64) string {
	key, err := b32.DecodeString(strings.ToUpper(strings.ReplaceAll(secret, " ", "")))
	if err != nil {
		return ""
	}
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(step)) //nolint:gosec // steps are positive
	mac := hmac.New(sha1.New, key)
	mac.Write(msg[:])
	sum := mac.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	n := binary.BigEndian.Uint32(sum[off:off+4]) & 0x7fffffff
	return fmt.Sprintf("%0*d", totpDigits, n%1_000_000)
}

// CheckTOTP says whether code is the secret's code near now, at a step after lastStep (so it cannot be used twice),
// and which step it was.
func CheckTOTP(secret, code string, now time.Time, lastStep int64) (int64, bool) {
	code = strings.ReplaceAll(strings.TrimSpace(code), " ", "")
	if len(code) != totpDigits {
		return 0, false
	}
	cur := now.Unix() / totpStep
	for d := -totpDrift; d <= totpDrift; d++ {
		step := cur + int64(d)
		if step <= lastStep {
			continue
		}
		if subtle.ConstantTimeCompare([]byte(totpAt(secret, step)), []byte(code)) == 1 {
			return step, true
		}
	}
	return 0, false
}

// TOTPURI is the otpauth:// address an authenticator app reads (from a QR code): ServiceLater, the account, the
// secret.
func TOTPURI(issuer, account, secret string) string {
	v := url.Values{"secret": {secret}, "issuer": {issuer}, "algorithm": {"SHA1"}, "digits": {"6"}, "period": {"30"}}
	return "otpauth://totp/" + url.PathEscape(issuer+":"+account) + "?" + v.Encode()
}

// NewRecoveryCodes are ten one-time codes for when the authenticator is lost (xxxx-xxxx, hex), and their hashes to
// keep. Each has 32 random bits; with the sign-in limits that is far beyond guessing.
func NewRecoveryCodes() (codes, hashes []string) {
	for range 10 {
		b := make([]byte, 4)
		_, _ = rand.Read(b)
		h := hex.EncodeToString(b)
		c := h[:4] + "-" + h[4:]
		codes = append(codes, c)
		hashes = append(hashes, RecoveryHash(c))
	}
	return codes, hashes
}

// RecoveryHash is how a recovery code is kept: SHA-256 of its normal form (lowercase, no dash or spaces).
func RecoveryHash(code string) string {
	norm := strings.ToLower(strings.NewReplacer("-", "", " ", "").Replace(strings.TrimSpace(code)))
	sum := sha256.Sum256([]byte("servicelater/recovery/" + norm))
	return hex.EncodeToString(sum[:])
}
