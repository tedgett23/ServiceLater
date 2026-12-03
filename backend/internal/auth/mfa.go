package auth

import (
	"context"
	"crypto/sha256"
	"errors"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/servicelater/servicelater/backend/internal/db"
	"github.com/servicelater/servicelater/backend/internal/db/dbgen"
	"github.com/servicelater/servicelater/backend/internal/ratelimit"
	"github.com/servicelater/servicelater/backend/internal/secrets"
	"github.com/servicelater/servicelater/backend/internal/settings"
)

// Two-step sign-in (security review M5): after the right password, someone with an authenticator set up is asked for
// a code (or a recovery code) before a session is issued; someone the instance requires it of who has none sets one
// up first. The step between is a short-lived challenge token, signed with a key of its own so it can never pass as
// an access token. Single sign-on leaves this to the identity provider; API keys are not people signing in.

// MFAChallenge is Login's answer when a password was right but a second step is needed: the token to send back with
// the code (POST /auth/mfa), or, with Setup, to set an authenticator up first (POST /auth/mfa/setup).
type MFAChallenge struct {
	Token string
	Setup bool
}

func (c *MFAChallenge) Error() string { return "a code from your authenticator is needed" }

var (
	ErrInvalidCode    = errors.New("that code is not right, or was used already")
	ErrMFAUnavailable = errors.New("two-step sign-in needs the server's secrets key (SL_SECRETS_KEY)")
	ErrMFAEnabled     = errors.New("two-step sign-in is on already")
	ErrMFANotStarted  = errors.New("start setting two-step sign-in up first")
	ErrMFARequired    = errors.New("two-step sign-in is required here, so it cannot be turned off")
)

const (
	challengeTTL     = 10 * time.Minute
	purposeMFA       = "mfa"
	purposeMFASetup  = "mfa-setup"
	settingMFA       = "sign_in.mfa"
	mfaIssuer        = "ServiceLater"
	mfaSecretPrefix  = "mfa:"
	mfaAttemptPrefix = "mfa:"
)

// MFA policies (setting sign_in.mfa): who must use two-step sign-in.
const (
	MFAOff      = "off"
	MFAAdmins   = "admins"
	MFAEveryone = "everyone"
)

// MFAPolicy is the instance's sign_in.mfa: off (the default), admins or everyone.
func MFAPolicy(ctx context.Context, q *dbgen.Queries) (string, error) {
	rows, err := q.GetSystemSettings(ctx, settingMFA)
	if err != nil {
		return MFAOff, err
	}
	for _, r := range rows {
		if r.Name == settingMFA {
			switch v := strings.Trim(string(r.Value), `"`); v {
			case MFAAdmins, MFAEveryone:
				return v, nil
			}
		}
	}
	return MFAOff, nil
}

func requiredFor(policy, role string) bool {
	return policy == MFAEveryone || (policy == MFAAdmins && role == "admin")
}

type challengeClaims struct {
	Purpose string `json:"pur"`
	jwt.RegisteredClaims
}

// challengeKey is the challenge tokens' own key: derived from the JWT secret, so an access token never verifies as a
// challenge or the other way round.
func (s *Service) challengeKey() []byte {
	sum := sha256.Sum256(append(append([]byte{}, s.tokens.secret...), "servicelater/mfa-challenge"...))
	return sum[:]
}

func (s *Service) challenge(userID uuid.UUID, purpose string) (string, error) {
	now := time.Now()
	return jwt.NewWithClaims(jwt.SigningMethodHS256, challengeClaims{Purpose: purpose, RegisteredClaims: jwt.RegisteredClaims{
		Subject: userID.String(), IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(now.Add(challengeTTL)),
	}}).SignedString(s.challengeKey())
}

func (s *Service) openChallenge(token, purpose string) (uuid.UUID, error) {
	var c challengeClaims
	_, err := jwt.ParseWithClaims(token, &c, func(*jwt.Token) (any, error) { return s.challengeKey(), nil },
		jwt.WithValidMethods([]string{"HS256"}), jwt.WithExpirationRequired())
	if err != nil || c.Purpose != purpose {
		return uuid.Nil, ErrInvalidSession
	}
	id, err := uuid.Parse(c.Subject)
	if err != nil {
		return uuid.Nil, ErrInvalidSession
	}
	return id, nil
}

// secondStep decides, in Login's transaction, whether a right password is enough: nil, or the challenge to answer.
func (s *Service) secondStep(ctx context.Context, q *dbgen.Queries, userID uuid.UUID, role string) (*MFAChallenge, error) {
	row, err := q.GetMFA(ctx, userID)
	if err == nil && row.EnabledAt.Valid {
		tok, err := s.challenge(userID, purposeMFA)
		return &MFAChallenge{Token: tok}, err
	}
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	policy, err := MFAPolicy(ctx, q)
	if err != nil || !requiredFor(policy, role) {
		return nil, err
	}
	tok, err := s.challenge(userID, purposeMFASetup)
	return &MFAChallenge{Token: tok, Setup: true}, err
}

// mfaLimited counts a code attempt against the person (the sign-in limit per account and place applies to codes
// too): wrong codes cannot be tried at speed.
func (s *Service) mfaLimited(ctx context.Context, q *dbgen.Queries, userID uuid.UUID) error {
	limits, err := loadLimits(ctx, q)
	if err != nil {
		return err
	}
	n, err := q.HitRateLimit(ctx, dbgen.HitRateLimitParams{Key: mfaAttemptPrefix + userID.String(),
		WindowSecs: (time.Duration(limits.SignInWindowMinutes) * time.Minute).Seconds()})
	if err != nil {
		return err
	}
	if int(n) > limits.SignInAttempts {
		return ErrRateLimited
	}
	return nil
}

func (s *Service) openSecret(row dbgen.UserMfa) (string, error) {
	if !s.Keys.Configured() {
		return "", ErrMFAUnavailable
	}
	return s.Keys.Open(mfaSecretPrefix+row.UserID.String(), secrets.Sealed{KeyID: row.KeyID, Nonce: row.Nonce, Ciphertext: row.Ciphertext})
}

// useCode checks a code (or, when recovery is allowed, a recovery code) for someone with two-step sign-in on, and
// uses it up.
func (s *Service) useCode(ctx context.Context, q *dbgen.Queries, userID uuid.UUID, code string, recovery bool) error {
	row, err := q.GetMFA(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !row.EnabledAt.Valid) {
		return ErrInvalidCode
	} else if err != nil {
		return err
	}
	secret, err := s.openSecret(row)
	if err != nil {
		return err
	}
	if step, ok := CheckTOTP(secret, code, time.Now(), row.LastStep); ok {
		if n, err := q.UseMFAStep(ctx, dbgen.UseMFAStepParams{UserID: userID, Step: step}); err != nil || n == 1 {
			return err
		}
		return ErrInvalidCode
	}
	if recovery {
		if n, err := q.UseRecoveryCode(ctx, dbgen.UseRecoveryCodeParams{UserID: userID, Hash: RecoveryHash(code)}); err != nil || n == 1 {
			return err
		}
	}
	return ErrInvalidCode
}

// CompleteMFA answers a sign-in's challenge with a code from the authenticator or a recovery code: the session.
// Attempts are rate limited per person; the attempt is counted even when wrong.
func (s *Service) CompleteMFA(ctx context.Context, token, code string) (*Session, error) {
	userID, err := s.openChallenge(token, purposeMFA)
	if err != nil {
		return nil, err
	}
	if err := db.WithSystem(ctx, s.pool, func(tx pgx.Tx) error { return s.mfaLimited(ctx, dbgen.New(tx), userID) }); err != nil {
		return nil, err
	}
	var sess *Session
	err = db.WithSystem(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		if err := s.useCode(ctx, q, userID, code, true); err != nil {
			return err
		}
		if err := q.ResetRateLimit(ctx, mfaAttemptPrefix+userID.String()); err != nil {
			return err
		}
		sess, err = s.sessionFor(ctx, q, userID)
		return err
	})
	return sess, err
}

func (s *Service) sessionFor(ctx context.Context, q *dbgen.Queries, userID uuid.UUID) (*Session, error) {
	u, err := q.GetSignInUser(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && u.DeactivatedAt.Valid) {
		return nil, ErrInvalidSession
	} else if err != nil {
		return nil, err
	}
	return s.issue(ctx, q, User{ID: u.ID, Email: u.Email, Name: u.Name, Role: u.Role}, uuid.New())
}

// MFASetup is a secret being set up: for the person to add to their authenticator (by the otpauth:// address, as a
// QR code, or by typing the secret).
type MFASetup struct {
	Secret string
	URI    string
}

// BeginMFA starts setting two-step sign-in up for someone: a new secret, kept sealed until they confirm a code from
// it. Starting again replaces one not confirmed yet.
func (s *Service) BeginMFA(ctx context.Context, userID uuid.UUID) (MFASetup, error) {
	if !s.Keys.Configured() {
		return MFASetup{}, ErrMFAUnavailable
	}
	var out MFASetup
	err := db.WithSystem(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		if row, err := q.GetMFA(ctx, userID); err == nil && row.EnabledAt.Valid {
			return ErrMFAEnabled
		} else if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		u, err := q.GetSignInUser(ctx, userID)
		if err != nil {
			return err
		}
		secret := NewTOTPSecret()
		sealed, err := s.Keys.Seal(mfaSecretPrefix+userID.String(), secret)
		if err != nil {
			return err
		}
		if err := q.StartMFA(ctx, dbgen.StartMFAParams{UserID: userID, KeyID: sealed.KeyID, Nonce: sealed.Nonce, Ciphertext: sealed.Ciphertext}); err != nil {
			return err
		}
		out = MFASetup{Secret: secret, URI: TOTPURI(mfaIssuer, u.Email, secret)}
		return nil
	})
	return out, err
}

// ConfirmMFA turns two-step sign-in on with a code from the new secret: the recovery codes, shown once.
func (s *Service) ConfirmMFA(ctx context.Context, userID uuid.UUID, code string) ([]string, error) {
	if err := db.WithSystem(ctx, s.pool, func(tx pgx.Tx) error { return s.mfaLimited(ctx, dbgen.New(tx), userID) }); err != nil {
		return nil, err
	}
	var codes []string
	err := db.WithSystem(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		row, err := q.GetMFA(ctx, userID)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrMFANotStarted
		} else if err != nil {
			return err
		}
		if row.EnabledAt.Valid {
			return ErrMFAEnabled
		}
		secret, err := s.openSecret(row)
		if err != nil {
			return err
		}
		step, ok := CheckTOTP(secret, code, time.Now(), 0)
		if !ok {
			return ErrInvalidCode
		}
		var hashes []string
		codes, hashes = NewRecoveryCodes()
		return q.EnableMFA(ctx, dbgen.EnableMFAParams{UserID: userID, LastStep: step, Recovery: hashes})
	})
	return codes, err
}

// SetupByChallenge is BeginMFA for someone signing in who must set two-step sign-in up first (their setup token).
func (s *Service) SetupByChallenge(ctx context.Context, token string) (MFASetup, error) {
	userID, err := s.openChallenge(token, purposeMFASetup)
	if err != nil {
		return MFASetup{}, err
	}
	return s.BeginMFA(ctx, userID)
}

// ConfirmByChallenge is ConfirmMFA for someone signing in: the recovery codes and their session.
func (s *Service) ConfirmByChallenge(ctx context.Context, token, code string) ([]string, *Session, error) {
	userID, err := s.openChallenge(token, purposeMFASetup)
	if err != nil {
		return nil, nil, err
	}
	codes, err := s.ConfirmMFA(ctx, userID, code)
	if err != nil {
		return nil, nil, err
	}
	var sess *Session
	err = db.WithSystem(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		sess, err = s.sessionFor(ctx, dbgen.New(tx), userID)
		return err
	})
	return codes, sess, err
}

// MFAStatus is someone's two-step sign-in: on or not, how many recovery codes are left, and whether the instance
// requires it of them.
type MFAStatus struct {
	Enabled      bool `json:"enabled"`
	RecoveryLeft int  `json:"recovery_left"`
	Required     bool `json:"required"`
	// Available says the server can keep secrets (SL_SECRETS_KEY), which two-step sign-in needs.
	Available bool `json:"available"`
}

func (s *Service) MFAStatusOf(ctx context.Context, userID uuid.UUID) (MFAStatus, error) {
	out := MFAStatus{Available: s.Keys.Configured()}
	err := db.WithSystem(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		u, err := q.GetSignInUser(ctx, userID)
		if err != nil {
			return err
		}
		policy, err := MFAPolicy(ctx, q)
		if err != nil {
			return err
		}
		out.Required = requiredFor(policy, u.Role)
		row, err := q.GetMFA(ctx, userID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		} else if err != nil {
			return err
		}
		out.Enabled, out.RecoveryLeft = row.EnabledAt.Valid, len(row.Recovery)
		return nil
	})
	return out, err
}

// DisableMFA turns someone's own two-step sign-in off, with a current code; refused while the instance requires it of
// them.
func (s *Service) DisableMFA(ctx context.Context, userID uuid.UUID, code string) error {
	st, err := s.MFAStatusOf(ctx, userID)
	if err != nil {
		return err
	}
	if st.Required {
		return ErrMFARequired // before the code, which a refused request should not use up
	}
	return s.withCode(ctx, userID, code, func(q *dbgen.Queries) error {
		_, err := q.DeleteMFA(ctx, userID)
		return err
	})
}

// NewRecoveryCodesFor replaces someone's recovery codes, with a current code: the new ones, shown once.
func (s *Service) NewRecoveryCodesFor(ctx context.Context, userID uuid.UUID, code string) ([]string, error) {
	codes, hashes := NewRecoveryCodes()
	err := s.withCode(ctx, userID, code, func(q *dbgen.Queries) error {
		return q.SetRecoveryCodes(ctx, dbgen.SetRecoveryCodesParams{UserID: userID, Recovery: hashes})
	})
	if err != nil {
		return nil, err
	}
	return codes, nil
}

func (s *Service) withCode(ctx context.Context, userID uuid.UUID, code string, then func(q *dbgen.Queries) error) error {
	if err := db.WithSystem(ctx, s.pool, func(tx pgx.Tx) error { return s.mfaLimited(ctx, dbgen.New(tx), userID) }); err != nil {
		return err
	}
	return db.WithSystem(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		if err := s.useCode(ctx, q, userID, code, false); err != nil {
			return err
		}
		return then(q)
	})
}

// ResetMFA takes someone's two-step sign-in away (an admin's reset, when they lost their authenticator and their
// recovery codes): they set it up again at their next sign-in if it is required. Whether the caller may is the API's
// to decide (MayManageCredentials).
func (s *Service) ResetMFA(ctx context.Context, userID uuid.UUID) (bool, error) {
	var gone bool
	err := db.WithSystem(ctx, s.pool, func(tx pgx.Tx) error {
		n, err := dbgen.New(tx).DeleteMFA(ctx, userID)
		gone = n > 0
		return err
	})
	return gone, err
}

func loadLimits(ctx context.Context, q *dbgen.Queries) (settings.Limits, error) {
	return ratelimit.Load(ctx, q)
}
