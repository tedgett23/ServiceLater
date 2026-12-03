package api

import (
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/servicelater/servicelater/backend/internal/auth"
	"github.com/servicelater/servicelater/backend/internal/authz"
	"github.com/servicelater/servicelater/backend/internal/db"
	"github.com/servicelater/servicelater/backend/internal/db/dbgen"
)

const refreshPath = "/api/v1/auth"

// POST /auth/login with {"email", "password"}: signs in. The session is in cookies (sl_access, short-lived, and
// sl_refresh); the body is who signed in. With two-step sign-in, a right password answers 202 with what comes next
// (mfa.go) and no session yet. Attempts are rate limited per account and place, per place and per account.
func (h *handlers) login(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if !decode(w, r, &req) {
		return
	}
	sess, err := h.auth.Login(r.Context(), req.Email, req.Password, signInClient(r))
	var challenge *auth.MFAChallenge
	if errors.As(err, &challenge) {
		// The password was right; two-step sign-in comes next (mfa.go).
		writeJSON(w, http.StatusAccepted, challengeOut(challenge))
		return
	}
	if err != nil {
		h.authError(w, err)
		return
	}
	h.setCookies(w, r, sess)
	writeJSON(w, http.StatusOK, sess.User)
}

// signInClient is the place a sign-in comes from, for its rate limits: the client's address (clientAddress).
func signInClient(r *http.Request) string { return clientAddress(r).String() }

// trustedProxies are the proxies (SL_TRUSTED_PROXIES: addresses or CIDR ranges, comma-separated) whose
// X-Forwarded-For says who the client is (security review M5). None by default: the header is the client's to write.
var trustedProxies = sync.OnceValue(func() []netip.Prefix {
	var out []netip.Prefix
	for _, s := range strings.Split(os.Getenv("SL_TRUSTED_PROXIES"), ",") {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if p, err := netip.ParsePrefix(s); err == nil {
			out = append(out, p.Masked())
		} else if a, err := netip.ParseAddr(s); err == nil {
			out = append(out, netip.PrefixFrom(a, a.BitLen()))
		} else {
			slog.Warn("SL_TRUSTED_PROXIES: not an address or range; ignored", "value", s)
		}
	}
	return out
})

func trusted(a netip.Addr, proxies []netip.Prefix) bool {
	a = a.Unmap()
	for _, p := range proxies {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

// clientAddress is who a request comes from: the connection's address, or, when that is a trusted proxy, the
// nearest address in X-Forwarded-For that is not one (read from the right: what the client wrote comes first).
func clientAddress(r *http.Request) netip.Addr {
	return clientAddressFrom(r, trustedProxies())
}

func clientAddressFrom(r *http.Request, proxies []netip.Prefix) netip.Addr {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return netip.Addr{}
	}
	addr = addr.Unmap()
	if !trusted(addr, proxies) {
		return addr
	}
	hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	for i := len(hops) - 1; i >= 0; i-- {
		a, err := netip.ParseAddr(strings.TrimSpace(hops[i]))
		if err != nil {
			return addr // a hop we cannot read: stop at the last one we trust
		}
		addr = a.Unmap()
		if !trusted(addr, proxies) {
			return addr
		}
	}
	return addr
}

// POST /auth/refresh: swaps the refresh cookie for a new pair of cookies. Presenting an already used refresh token
// again, after a few seconds' grace for tabs refreshing at once, ends that whole session.
func (h *handlers) refresh(w http.ResponseWriter, r *http.Request) {
	c, err := r.Cookie(auth.RefreshCookie)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "not authenticated")
		return
	}
	sess, err := h.auth.Refresh(r.Context(), c.Value)
	if err != nil {
		if errors.Is(err, auth.ErrInvalidSession) {
			clearCookies(w, r)
		}
		h.authError(w, err)
		return
	}
	h.setCookies(w, r, sess)
	writeJSON(w, http.StatusOK, sess.User)
}

// POST /auth/logout: ends the session and clears its cookies. It succeeds whether or not one was signed in.
func (h *handlers) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(auth.RefreshCookie); err == nil {
		if err := h.auth.Logout(r.Context(), c.Value); err != nil {
			slog.Error("logout", "err", err)
		}
	}
	clearCookies(w, r)
	w.WriteHeader(http.StatusNoContent)
}

// GET /auth/me: who is signed in.
func (h *handlers) me(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFrom(r.Context())
	var u dbgen.User
	var perms []string
	err := db.WithUser(r.Context(), h.pool, p.UserID, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		var err error
		if u, err = q.GetUser(r.Context(), p.UserID); err != nil {
			return err
		}
		perms, err = q.PermissionsOf(r.Context(), p.UserID)
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) || u.DeactivatedAt.Valid {
		writeError(w, http.StatusUnauthorized, "not authenticated")
		return
	}
	if err != nil {
		slog.Error("me", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	if p.Scopes != nil { // a narrowed API key: what it may do, not all its account may
		perms = authz.Narrow(perms, p.Scopes)
	}
	writeJSON(w, http.StatusOK, auth.User{ID: u.ID, Email: u.Email, Name: u.Name, Role: u.Role, Permissions: perms})
}

func (h *handlers) authError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, auth.ErrInvalidCredentials), errors.Is(err, auth.ErrInvalidSession):
		writeError(w, http.StatusUnauthorized, err.Error())
	case errors.Is(err, auth.ErrPasswordsOff):
		writeError(w, http.StatusForbidden, err.Error())
	case errors.Is(err, auth.ErrRateLimited):
		w.Header().Set("Retry-After", "900")
		writeError(w, http.StatusTooManyRequests, err.Error())
	default:
		slog.Error("auth", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
	}
}

func secure(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

func (h *handlers) setCookies(w http.ResponseWriter, r *http.Request, s *auth.Session) {
	http.SetCookie(w, cookie(r, auth.AccessCookie, s.AccessToken, "/", s.AccessExpires, 0))
	// The refresh token is only ever sent to the auth endpoints.
	http.SetCookie(w, cookie(r, auth.RefreshCookie, s.RefreshToken, refreshPath, s.RefreshExpires, 0))
}

func clearCookies(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, cookie(r, auth.AccessCookie, "", "/", time.Time{}, -1))
	http.SetCookie(w, cookie(r, auth.RefreshCookie, "", refreshPath, time.Time{}, -1))
}

// cookie builds an httpOnly, SameSite=Strict cookie. Secure follows the request scheme so plain-HTTP dev and
// TLS-terminating proxies (X-Forwarded-Proto) both work; production runs behind HTTPS.
func cookie(r *http.Request, name, value, path string, expires time.Time, maxAge int) *http.Cookie {
	return &http.Cookie{ //nolint:gosec // Secure is deliberately request-dependent, see above
		Name: name, Value: value, Path: path, Expires: expires, MaxAge: maxAge,
		HttpOnly: true, Secure: secure(r), SameSite: http.SameSiteStrictMode,
	}
}
