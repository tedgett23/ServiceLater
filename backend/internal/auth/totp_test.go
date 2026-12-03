package auth

import (
	"encoding/base32"
	"testing"
	"time"
)

// RFC 6238 appendix B's SHA-1 vectors (its 8-digit codes, last six digits), so any authenticator app agrees.
func TestTOTPMatchesTheRFC(t *testing.T) {
	secret := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString([]byte("12345678901234567890"))
	for unix, want := range map[int64]string{59: "287082", 1111111109: "081804", 1111111111: "050471", 1234567890: "005924", 2000000000: "279037"} {
		if got := TOTPCode(secret, time.Unix(unix, 0)); got != want {
			t.Errorf("at %d: %s, want %s", unix, got, want)
		}
	}
}

func TestTOTPChecksDriftAndReplay(t *testing.T) {
	s := NewTOTPSecret()
	now := time.Unix(1_800_000_000, 0)
	step, ok := CheckTOTP(s, TOTPCode(s, now), now, 0)
	if !ok || step != now.Unix()/30 {
		t.Fatalf("now: %v %d", ok, step)
	}
	if _, ok := CheckTOTP(s, TOTPCode(s, now), now, step); ok {
		t.Error("the same code twice")
	}
	if _, ok := CheckTOTP(s, TOTPCode(s, now.Add(-30*time.Second)), now, 0); !ok {
		t.Error("one step behind is accepted")
	}
	if _, ok := CheckTOTP(s, TOTPCode(s, now.Add(-90*time.Second)), now, 0); ok {
		t.Error("three steps behind is not")
	}
	if _, ok := CheckTOTP(s, "12345", now, 0); ok {
		t.Error("five digits")
	}
	codes, hashes := NewRecoveryCodes()
	if len(codes) != 10 || RecoveryHash(" "+codes[3]+" ") != hashes[3] || RecoveryHash(codes[3][:4]+codes[3][5:]) != hashes[3] {
		t.Errorf("recovery codes: %v", codes)
	}
}
