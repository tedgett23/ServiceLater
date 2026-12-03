package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/servicelater/servicelater/backend/internal/db"
	"github.com/servicelater/servicelater/backend/internal/db/dbgen"
	"github.com/servicelater/servicelater/backend/internal/ratelimit"
	"github.com/servicelater/servicelater/backend/internal/secrets"
)

const (
	// A refresh token presented again shortly after rotation is a parallel request (two tabs), not theft.
	reuseGrace = 10 * time.Second
)

var ErrEmailTaken = errors.New("a user with that email already exists")

var (
	// ErrPasswordsOff is a correct password from someone the sign-in settings send to single sign-on instead.
	ErrPasswordsOff       = errors.New("sign in with your organisation's single sign-on: passwords are for admins only here")
	ErrInvalidCredentials = errors.New("invalid email or password")
	ErrInvalidSession     = errors.New("invalid or expired session")
	ErrRateLimited        = errors.New("too many attempts, try again later")
)

type User struct {
	ID    uuid.UUID `json:"id"`
	Email string    `json:"email"`
	Name  string    `json:"name"`
	// Role is the base role: admin, agent or end_user.
	Role string `json:"role"`
	// Permissions are everything this person may do: their base role's, and those of roles granted to them or to
	// their groups. The web shows and hides things by these.
	Permissions []string `json:"permissions"`
}

// Session is what a successful login or refresh yields; the HTTP layer turns it into cookies.
type Session struct {
	User           User
	AccessToken    string
	AccessExpires  time.Time
	RefreshToken   string
	RefreshExpires time.Time
}

type Service struct {
	pool       *pgxpool.Pool
	tokens     *Tokens
	refreshTTL time.Duration
	// Keys seals two-step sign-in secrets; without it two-step sign-in cannot be set up.
	Keys *secrets.Keyring
}

func NewService(pool *pgxpool.Pool, tokens *Tokens, refreshTTL time.Duration) *Service {
	return &Service{pool: pool, tokens: tokens, refreshTTL: refreshTTL}
}

// Login checks credentials. clientKey (e.g. the remote IP) scopes the rate limit together with the email.
func (s *Service) Login(ctx context.Context, email, password, clientKey string) (*Session, error) {
	return s.login(ctx, email, password, clientKey, uuid.Nil)
}

// Reauthenticate proves control of the current account without creating another session.
func (s *Service) Reauthenticate(ctx context.Context, userID uuid.UUID, email, password, clientKey string) error {
	_, err := s.login(ctx, email, password, clientKey, userID)
	return err
}

func (s *Service) login(ctx context.Context, email, password, clientKey string, reauthenticate uuid.UUID) (*Session, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	key := "login:" + clientKey + ":" + email
	// Besides one account from one place: one place at any accounts (spraying one password), and one account from
	// anywhere (security review M5). All are counted before the password is checked, so a refused attempt costs no
	// bcrypt.
	placeKey, accountKey := "login-place:"+clientKey, "login-account:"+email

	// Count the attempt in its own committed transaction so failed logins still consume the budget.
	over := false
	err := db.WithSystem(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		limits, err := ratelimit.Load(ctx, q)
		if err != nil {
			return err
		}
		window := time.Duration(limits.SignInWindowMinutes) * time.Minute
		for _, c := range []struct {
			key   string
			limit int
		}{{key, limits.SignInAttempts}, {placeKey, limits.SignInPerAddress}, {accountKey, limits.SignInPerAccount}} {
			n, err := q.HitRateLimit(ctx, dbgen.HitRateLimitParams{Key: c.key, WindowSecs: window.Seconds()})
			if err != nil {
				return err
			}
			over = over || int(n) > c.limit
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if over {
		return nil, ErrRateLimited
	}

	var sess *Session
	var failure error
	err = db.WithSystem(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		u, err := q.GetLoginUser(ctx, email)
		if errors.Is(err, pgx.ErrNoRows) {
			burn(password)
			failure = ErrInvalidCredentials
			return nil
		}
		if err != nil {
			return err
		}
		if !CheckPassword(u.PasswordHash, password) {
			failure = ErrInvalidCredentials
			return nil
		}
		// Checked after the password, so the answer says nothing about an address to someone who does not know it.
		if reauthenticate != uuid.Nil && u.ID != reauthenticate {
			failure = ErrInvalidCredentials
			return nil
		}
		if reauthenticate == uuid.Nil && u.Role != "admin" {
			if adminsOnly, err := PasswordsForAdminsOnly(ctx, q); err != nil {
				return err
			} else if adminsOnly {
				failure = ErrPasswordsOff
				return nil
			}
		}
		if err := q.ResetRateLimit(ctx, accountKey); err != nil {
			return err
		}
		if err := q.ResetRateLimit(ctx, key); err != nil {
			return err
		}
		if reauthenticate != uuid.Nil {
			return nil
		}
		// A right password may not be enough: a code from their authenticator, or setting one up first.
		if c, err := s.secondStep(ctx, q, u.ID, u.Role); err != nil {
			return err
		} else if c != nil {
			failure = c
			return nil
		}
		sess, err = s.issue(ctx, q, User{ID: u.ID, Email: u.Email, Name: u.Name, Role: u.Role}, uuid.New())
		return err
	})
	if err != nil {
		return nil, err
	}
	if failure != nil {
		return nil, failure
	}
	return sess, nil
}

// Refresh rotates a refresh token. Presenting an already-rotated token outside the grace window revokes the
// whole session family (assume theft).
func (s *Service) Refresh(ctx context.Context, refreshToken string) (*Session, error) {
	var sess *Session
	var failure error
	err := db.WithSystem(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		row, err := q.GetSessionForUpdate(ctx, hashToken(refreshToken))
		if errors.Is(err, pgx.ErrNoRows) {
			failure = ErrInvalidSession
			return nil
		}
		if err != nil {
			return err
		}
		if !row.ExpiresAt.Time.After(time.Now()) {
			failure = ErrInvalidSession
			return nil
		}
		if row.RotatedAt.Valid {
			if time.Since(row.RotatedAt.Time) > reuseGrace {
				if err := q.DeleteSessionFamily(ctx, row.FamilyID); err != nil {
					return err
				}
			}
			failure = ErrInvalidSession
			return nil // commit the revocation
		}
		u, err := q.GetUser(ctx, row.UserID)
		if err != nil {
			return err
		}
		if u.DeactivatedAt.Valid { // deactivating revokes sessions too; this covers one that raced it
			failure = ErrInvalidSession
			return nil
		}
		if err := q.MarkSessionRotated(ctx, row.ID); err != nil {
			return err
		}
		sess, err = s.issue(ctx, q, User{ID: u.ID, Email: u.Email, Name: u.Name, Role: u.Role}, row.FamilyID)
		return err
	})
	if err != nil {
		return nil, err
	}
	if failure != nil {
		return nil, failure
	}
	return sess, nil
}

// Logout revokes the session family of a refresh token. Unknown tokens are ignored.
func (s *Service) Logout(ctx context.Context, refreshToken string) error {
	return db.WithSystem(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		row, err := q.GetSessionForUpdate(ctx, hashToken(refreshToken))
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		return q.DeleteSessionFamily(ctx, row.FamilyID)
	})
}

// Bootstrap creates the first admin if no users exist. It reports whether it created one.
func (s *Service) Bootstrap(ctx context.Context, email, name, password string) (bool, error) {
	hash, err := HashPassword(password)
	if err != nil {
		return false, fmt.Errorf("bootstrap admin: %w", err)
	}
	created := false
	err = db.WithSystem(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		// Serialise concurrent instances so exactly one creates the admin.
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtext('servicelater.bootstrap'))"); err != nil {
			return err
		}
		n, err := q.CountUsers(ctx)
		if err != nil || n > 0 {
			return err
		}
		u, err := q.CreateUser(ctx, dbgen.CreateUserParams{Email: email, Name: name, Role: "admin"})
		if err != nil {
			return err
		}
		created = true
		return q.UpsertCredentials(ctx, dbgen.UpsertCredentialsParams{UserID: u.ID, PasswordHash: hash})
	})
	return created, err
}

// CreateUser adds a user with a password. It is what the `servicelater user create` command uses.
func (s *Service) CreateUser(ctx context.Context, email, name, role, password string) (User, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	name = strings.TrimSpace(name)
	if !strings.Contains(email, "@") || name == "" {
		return User{}, errors.New("email and name are required")
	}
	if role != "admin" && role != "agent" && role != "end_user" {
		return User{}, errors.New("role must be admin, agent or end_user")
	}
	hash, err := HashPassword(password)
	if err != nil {
		return User{}, err
	}
	var out User
	err = db.WithSystem(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		u, err := q.CreateUser(ctx, dbgen.CreateUserParams{Email: email, Name: name, Role: role})
		if err != nil {
			var pe *pgconn.PgError
			if errors.As(err, &pe) && pe.Code == "23505" { // unique_violation
				return ErrEmailTaken
			}
			return err
		}
		out = User{ID: u.ID, Email: u.Email, Name: u.Name, Role: u.Role}
		return q.UpsertCredentials(ctx, dbgen.UpsertCredentialsParams{UserID: u.ID, PasswordHash: hash})
	})
	return out, err
}

// Cleanup removes expired sessions, stale rate-limit rows and webhook calls older than 30 days.
func (s *Service) Cleanup(ctx context.Context) error {
	return db.WithSystem(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		if _, err := q.DeleteExpiredSessions(ctx); err != nil {
			return err
		}
		if _, err := q.DeleteStaleRateLimits(ctx); err != nil {
			return err
		}
		_, err := q.DeleteOldWebhookDeliveries(ctx)
		return err
	})
}

// PasswordsForAdminsOnly reads the sign-in setting that sends everyone but admins to single sign-on.
func PasswordsForAdminsOnly(ctx context.Context, q *dbgen.Queries) (bool, error) {
	rows, err := q.GetSystemSettings(ctx, "sign_in.passwords")
	if err != nil {
		return false, err
	}
	for _, r := range rows {
		if r.Name == "sign_in.passwords" && string(r.Value) == `"admins"` {
			return true, nil
		}
	}
	return false, nil
}

// SignedInBySSO starts a session for someone single sign-on has just identified (sso.Manager.Finish), as Login does
// for a password. A deactivated account gets ErrInvalidSession.
func (s *Service) SignedInBySSO(ctx context.Context, userID uuid.UUID) (*Session, error) {
	var sess *Session
	err := db.WithSystem(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		u, err := q.GetSignInUser(ctx, userID)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && u.DeactivatedAt.Valid) {
			return ErrInvalidSession
		} else if err != nil {
			return err
		}
		sess, err = s.issue(ctx, q, User{ID: u.ID, Email: u.Email, Name: u.Name, Role: u.Role}, uuid.New())
		return err
	})
	return sess, err
}

func (s *Service) issue(ctx context.Context, q *dbgen.Queries, u User, family uuid.UUID) (*Session, error) {
	perms, err := q.PermissionsOf(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	u.Permissions = perms
	access, accessExp, err := s.tokens.Issue(u.ID, u.Role)
	if err != nil {
		return nil, err
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return nil, err
	}
	refresh := base64.RawURLEncoding.EncodeToString(raw)
	refreshExp := time.Now().Add(s.refreshTTL)
	if err := q.CreateSession(ctx, dbgen.CreateSessionParams{
		UserID: u.ID, FamilyID: family, TokenHash: hashToken(refresh), ExpiresAt: pgTime(refreshExp),
	}); err != nil {
		return nil, err
	}
	return &Session{User: u, AccessToken: access, AccessExpires: accessExp, RefreshToken: refresh, RefreshExpires: refreshExp}, nil
}

func pgTime(t time.Time) pgtype.Timestamptz { return pgtype.Timestamptz{Time: t, Valid: true} }

func hashToken(t string) []byte {
	h := sha256.Sum256([]byte(t))
	return h[:]
}
