package api_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/servicelater/servicelater/backend/internal/auth"
)

type challenge struct {
	MFA      string `json:"mfa"`
	MFAToken string `json:"mfa_token"`
}

func signIn(h http.Handler, email, password string) *httptest.ResponseRecorder {
	return do(h, "POST", "/api/v1/auth/login", fmt.Sprintf(`{"email":%q,"password":%q}`, email, password), nil)
}

// Security review M5: two-step sign-in. Someone turns it on from their account (password, then a code from the new
// secret, then recovery codes); signing in then takes a code (each step once) or a recovery code (each once). The
// instance can require it, and those without one set it up as they sign in. Turning it off needs a code and is
// refused while required; an admin resets someone's under the M1 rule; the challenge is never an access token.
func TestTwoStepSignIn(t *testing.T) {
	h, pool := setup(t)
	admin := newActor(t, h, pool, "mfa-admin@x.test", "admin")
	lena := newActor(t, h, pool, "mfa-lena@x.test", "end_user")
	manager := newActor(t, h, pool, "mfa-manager@x.test", "end_user")
	customRole(t, h, pool, admin, "people-manager", manager, "users:manage", "settings:manage")
	now := time.Now()

	// Lena turns it on.
	expect(t, lena.do(h, "POST", "/api/v1/account/mfa/setup", `{"password":"wrong"}`), 403, "the password first")
	w := lena.do(h, "POST", "/api/v1/account/mfa/setup", `{"password":"password-mfa-lena@x.test"}`)
	expect(t, w, 200, "a new secret")
	setup := decodeBody[struct{ Secret, URI, QR string }](t, w)
	if setup.Secret == "" || !strings.HasPrefix(setup.URI, "otpauth://totp/ServiceLater:mfa-lena@x.test?") || !strings.HasPrefix(setup.QR, "data:image/png;base64,") {
		t.Fatalf("setup: %+v", setup)
	}
	expect(t, lena.do(h, "POST", "/api/v1/account/mfa/confirm", `{"code":"000000"}`), 422, "a wrong code")
	w = lena.do(h, "POST", "/api/v1/account/mfa/confirm", `{"code":"`+auth.TOTPCode(setup.Secret, now)+`"}`)
	expect(t, w, 200, "turned on")
	codes := decodeBody[struct {
		RecoveryCodes []string `json:"recovery_codes"`
	}](t, w).RecoveryCodes
	if len(codes) != 10 {
		t.Fatalf("recovery codes: %v", codes)
	}
	if got := lena.do(h, "GET", "/api/v1/account/mfa", "").Body.String(); !strings.Contains(got, `"enabled":true`) || !strings.Contains(got, `"recovery_left":10`) {
		t.Errorf("status: %s", got)
	}

	// Signing in now takes a second step.
	w = signIn(h, "mfa-lena@x.test", "password-mfa-lena@x.test")
	expect(t, w, 202, "a right password asks for a code")
	if len(w.Result().Cookies()) != 0 {
		t.Error("no session before the code")
	}
	c := decodeBody[challenge](t, w)
	if c.MFA != "code" {
		t.Fatalf("challenge: %+v", c)
	}
	// The challenge is not an access token.
	expect(t, do(h, "GET", "/api/v1/auth/me", "", []*http.Cookie{{Name: auth.AccessCookie, Value: c.MFAToken, Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode}}), 401, "a challenge as a session")
	expect(t, do(h, "POST", "/api/v1/auth/mfa", `{"mfa_token":"`+c.MFAToken+`","code":"`+auth.TOTPCode(setup.Secret, now)+`"}`, nil), 422, "the code used to turn it on, again")
	w = do(h, "POST", "/api/v1/auth/mfa", `{"mfa_token":"`+c.MFAToken+`","code":"`+auth.TOTPCode(setup.Secret, now.Add(30*time.Second))+`"}`, nil)
	expect(t, w, 200, "the next code signs in")
	if len(w.Result().Cookies()) == 0 {
		t.Error("a session after the code")
	}
	w = signIn(h, "mfa-lena@x.test", "password-mfa-lena@x.test")
	c = decodeBody[challenge](t, w)
	expect(t, do(h, "POST", "/api/v1/auth/mfa", `{"mfa_token":"`+c.MFAToken+`","code":"`+codes[0]+`"}`, nil), 200, "a recovery code signs in")
	expect(t, do(h, "POST", "/api/v1/auth/mfa", `{"mfa_token":"`+c.MFAToken+`","code":"`+codes[0]+`"}`, nil), 422, "once")

	// Required of everyone: changing that needs roles:manage too.
	expect(t, manager.do(h, "PUT", "/api/v1/settings/sign-in", `{"mfa":"everyone"}`), 403, "a settings manager alone")
	expect(t, admin.do(h, "PUT", "/api/v1/settings/sign-in", `{"mfa":"sometimes"}`), 422, "an unknown requirement")
	expect(t, admin.do(h, "PUT", "/api/v1/settings/sign-in", `{"mfa":"everyone"}`), 200, "required of everyone")
	expect(t, lena.do(h, "POST", "/api/v1/account/mfa/off", `{"password":"password-mfa-lena@x.test","code":"`+auth.TOTPCode(setup.Secret, now.Add(60*time.Second))+`"}`), 409, "not off while required")

	// The manager has none: they set it up as they sign in.
	w = signIn(h, "mfa-manager@x.test", "password-mfa-manager@x.test")
	expect(t, w, 202, "setup first")
	c = decodeBody[challenge](t, w)
	if c.MFA != "setup" {
		t.Fatalf("challenge: %+v", c)
	}
	expect(t, do(h, "POST", "/api/v1/auth/mfa", `{"mfa_token":"`+c.MFAToken+`","code":"123456"}`, nil), 401, "a setup token is not a code challenge")
	w = do(h, "POST", "/api/v1/auth/mfa/setup", `{"mfa_token":"`+c.MFAToken+`"}`, nil)
	expect(t, w, 200, "a secret at sign-in")
	secret := decodeBody[struct{ Secret string }](t, w).Secret
	w = do(h, "POST", "/api/v1/auth/mfa/setup/confirm", `{"mfa_token":"`+c.MFAToken+`","code":"`+auth.TOTPCode(secret, now)+`"}`, nil)
	expect(t, w, 200, "set up and signed in")
	if got := w.Body.String(); !strings.Contains(got, `"recovery_codes":[`) || len(w.Result().Cookies()) == 0 {
		t.Errorf("signed in with recovery codes: %s", got)
	}

	// Resets: the manager may reset Lena's (no more than theirs) but not the admin's.
	expect(t, admin.do(h, "PUT", "/api/v1/settings/sign-in", `{"mfa":"off"}`), 200, "required no more")
	expect(t, manager.do(h, "DELETE", "/api/v1/users/"+lena.id+"/mfa", ""), 204, "a people manager resets an end user's")
	expect(t, manager.do(h, "DELETE", "/api/v1/users/"+lena.id+"/mfa", ""), 404, "nothing left to reset")
	expect(t, admin.do(h, "POST", "/api/v1/account/mfa/setup", `{"password":"password-mfa-admin@x.test"}`), 200, "the admin starts one")
	expect(t, manager.do(h, "DELETE", "/api/v1/users/"+admin.id+"/mfa", ""), 403, "but not an admin's")
	expect(t, signIn(h, "mfa-lena@x.test", "password-mfa-lena@x.test"), 200, "Lena signs in with her password alone again")
}
