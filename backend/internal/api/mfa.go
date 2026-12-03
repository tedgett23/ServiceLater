package api

import (
	"encoding/base64"
	"errors"
	"net/http"

	"github.com/google/uuid"
	"rsc.io/qr"

	"github.com/servicelater/servicelater/backend/internal/auth"
	"github.com/servicelater/servicelater/backend/internal/db/dbgen"
)

// Two-step sign-in (security review M5; auth/mfa.go). Signing in with a password may answer 202 with a challenge
// instead of a session: {"mfa": "code"} asks for a code (POST /auth/mfa), {"mfa": "setup"} for setting an
// authenticator up first (POST /auth/mfa/setup, then /auth/mfa/setup/confirm). Each person manages their own on
// /account/mfa; an admin can reset someone's (DELETE /users/{id}/mfa).

// mfaChallengeDTO is a sign-in's second step.
type mfaChallengeDTO struct {
	// MFA is code (enter a code from the authenticator, or a recovery code) or setup (set one up first).
	MFA string `json:"mfa" enum:"code,setup"`
	// MFAToken goes back with the code; it lasts ten minutes.
	MFAToken string `json:"mfa_token"`
}

func challengeOut(c *auth.MFAChallenge) mfaChallengeDTO {
	if c.Setup {
		return mfaChallengeDTO{MFA: "setup", MFAToken: c.Token}
	}
	return mfaChallengeDTO{MFA: "code", MFAToken: c.Token}
}

// mfaSetupDTO is a new authenticator secret, to add to an app: scan the QR code, or type the secret.
type mfaSetupDTO struct {
	Secret string `json:"secret"`
	// URI is the otpauth:// address the QR code holds.
	URI string `json:"uri"`
	// QR is the URI as a PNG QR code, a data: address for an img.
	QR string `json:"qr"`
}

func setupOut(s auth.MFASetup) mfaSetupDTO {
	out := mfaSetupDTO{Secret: s.Secret, URI: s.URI}
	if code, err := qr.Encode(s.URI, qr.M); err == nil {
		out.QR = "data:image/png;base64," + base64.StdEncoding.EncodeToString(code.PNG())
	}
	return out
}

// mfaError answers the two-step sign-in errors people can act on.
func (h *handlers) mfaError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, auth.ErrInvalidCode):
		writeError(w, http.StatusUnprocessableEntity, err.Error())
	case errors.Is(err, auth.ErrMFAUnavailable):
		writeError(w, http.StatusServiceUnavailable, err.Error())
	case errors.Is(err, auth.ErrMFAEnabled), errors.Is(err, auth.ErrMFANotStarted), errors.Is(err, auth.ErrMFARequired):
		writeError(w, http.StatusConflict, err.Error())
	default:
		h.authError(w, err)
	}
}

// POST /auth/mfa with {"mfa_token", "code"}: the second step of signing in, with a code from the authenticator or a
// recovery code (each works once). The session is in cookies; the body is who signed in. Attempts are rate limited.
func (h *handlers) completeMFA(w http.ResponseWriter, r *http.Request) {
	var req struct {
		MFAToken string `json:"mfa_token"`
		Code     string `json:"code"`
	}
	if !decode(w, r, &req) {
		return
	}
	sess, err := h.auth.CompleteMFA(r.Context(), req.MFAToken, req.Code)
	if err != nil {
		h.mfaError(w, err)
		return
	}
	h.setCookies(w, r, sess)
	writeJSON(w, http.StatusOK, sess.User)
}

// POST /auth/mfa/setup with {"mfa_token"}: someone signing in who must use two-step sign-in and has none: a new
// secret to add to their authenticator.
func (h *handlers) setupMFAAtSignIn(w http.ResponseWriter, r *http.Request) {
	var req struct {
		MFAToken string `json:"mfa_token"`
	}
	if !decode(w, r, &req) {
		return
	}
	s, err := h.auth.SetupByChallenge(r.Context(), req.MFAToken)
	if err != nil {
		h.mfaError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, setupOut(s))
}

// mfaSignedInDTO is a sign-in that set two-step sign-in up: who signed in, and their recovery codes (shown once).
type mfaSignedInDTO struct {
	User          auth.User `json:"user"`
	RecoveryCodes []string  `json:"recovery_codes"`
}

// POST /auth/mfa/setup/confirm with {"mfa_token", "code"}: a code from the new secret turns two-step sign-in on and
// signs in. The recovery codes are in the answer, once.
func (h *handlers) confirmMFAAtSignIn(w http.ResponseWriter, r *http.Request) {
	var req struct {
		MFAToken string `json:"mfa_token"`
		Code     string `json:"code"`
	}
	if !decode(w, r, &req) {
		return
	}
	codes, sess, err := h.auth.ConfirmByChallenge(r.Context(), req.MFAToken, req.Code)
	if err != nil {
		h.mfaError(w, err)
		return
	}
	h.setCookies(w, r, sess)
	writeJSON(w, http.StatusOK, mfaSignedInDTO{User: sess.User, RecoveryCodes: codes})
}

// browserPerson is the signed-in person for their own two-step sign-in: never an API key.
func browserPerson(w http.ResponseWriter, r *http.Request) (auth.Principal, bool) {
	p, _ := auth.PrincipalFrom(r.Context())
	if p.KeyID != uuid.Nil {
		writeError(w, http.StatusForbidden, "two-step sign-in is for people signing in, not API keys")
		return p, false
	}
	return p, true
}

// GET /account/mfa: the caller's two-step sign-in: on or not, recovery codes left, whether it is required of them,
// and whether this server can keep the secret (available).
func (h *handlers) getMyMFA(w http.ResponseWriter, r *http.Request) {
	p, ok := browserPerson(w, r)
	if !ok {
		return
	}
	st, err := h.auth.MFAStatusOf(r.Context(), p.UserID)
	if err != nil {
		h.mfaError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

// reauthenticate checks the caller's current password before a change to how they sign in.
func (h *handlers) reauthenticate(w http.ResponseWriter, r *http.Request, p auth.Principal, password string) bool {
	var user dbgen.User
	if !h.tx(w, r, func(q *dbgen.Queries, _ auth.Principal) error {
		var err error
		user, err = q.GetUser(r.Context(), p.UserID)
		return err
	}) {
		return false
	}
	if err := h.auth.Reauthenticate(r.Context(), p.UserID, user.Email, password, signInClient(r)); err != nil {
		if errors.Is(err, auth.ErrInvalidCredentials) {
			writeError(w, http.StatusForbidden, "incorrect current password")
		} else {
			h.authError(w, err)
		}
		return false
	}
	return true
}

// POST /account/mfa/setup with {"password"}: start setting two-step sign-in up (the current password again): a new
// secret for the authenticator. Confirm it with a code (POST /account/mfa/confirm).
func (h *handlers) setupMyMFA(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Password string `json:"password"`
	}
	if !decode(w, r, &req) {
		return
	}
	p, ok := browserPerson(w, r)
	if !ok || !h.reauthenticate(w, r, p, req.Password) {
		return
	}
	s, err := h.auth.BeginMFA(r.Context(), p.UserID)
	if err != nil {
		h.mfaError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, setupOut(s))
}

// recoveryCodesDTO are new recovery codes, shown once: each signs in once in place of a code.
type recoveryCodesDTO struct {
	RecoveryCodes []string `json:"recovery_codes"`
}

// POST /account/mfa/confirm with {"code"}: a code from the new secret turns two-step sign-in on; the recovery codes,
// once.
func (h *handlers) confirmMyMFA(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Code string `json:"code"`
	}
	if !decode(w, r, &req) {
		return
	}
	p, ok := browserPerson(w, r)
	if !ok {
		return
	}
	codes, err := h.auth.ConfirmMFA(r.Context(), p.UserID, req.Code)
	if err != nil {
		h.mfaError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, recoveryCodesDTO{RecoveryCodes: codes})
}

// POST /account/mfa/off with {"password", "code"}: turn the caller's two-step sign-in off (their password and a
// current code); refused while it is required of them.
func (h *handlers) disableMyMFA(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if !decode(w, r, &req) {
		return
	}
	p, ok := browserPerson(w, r)
	if !ok || !h.reauthenticate(w, r, p, req.Password) {
		return
	}
	if err := h.auth.DisableMFA(r.Context(), p.UserID, req.Code); err != nil {
		h.mfaError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// POST /account/mfa/recovery-codes with {"code"}: replace the caller's recovery codes (a current code); the new ones,
// once.
func (h *handlers) newMyRecoveryCodes(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Code string `json:"code"`
	}
	if !decode(w, r, &req) {
		return
	}
	p, ok := browserPerson(w, r)
	if !ok {
		return
	}
	codes, err := h.auth.NewRecoveryCodesFor(r.Context(), p.UserID, req.Code)
	if err != nil {
		h.mfaError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, recoveryCodesDTO{RecoveryCodes: codes})
}

// DELETE /users/{id}/mfa (users:manage): reset someone's two-step sign-in (they lost their authenticator and their
// recovery codes); where it is required they set it up again as they next sign in. Like a password, only for someone
// who may do no more than the caller, unless the caller holds roles:manage (security review M1).
func (h *handlers) resetUserMFA(w http.ResponseWriter, r *http.Request) {
	id, ok := urlUUID(w, r, "id")
	if !ok {
		return
	}
	if !h.tx(w, r, func(q *dbgen.Queries, _ auth.Principal) error {
		if _, err := q.GetUser(r.Context(), id); err != nil {
			return err
		}
		may, err := q.MayManageCredentials(r.Context(), id)
		if err != nil {
			return err
		}
		if !may {
			return forbidden("resetting the two-step sign-in of someone who may do more than you needs roles:manage")
		}
		return nil
	}) {
		return
	}
	gone, err := h.auth.ResetMFA(r.Context(), id)
	if err != nil {
		h.mfaError(w, err)
		return
	}
	if !gone {
		writeError(w, http.StatusNotFound, "they have no two-step sign-in")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
