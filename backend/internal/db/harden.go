package db

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// A server that is given a superuser login (the Postgres image's POSTGRES_USER is one) does not keep using it
// (security review M6). At every start it makes sure of a non-superuser owner role, <db>_owner, that owns the
// database and everything in it, with a password it derives from a key of its own; then it connects as that role
// for migrations and every request. A future SQL injection can then no longer RESET ROLE to a superuser and reach
// COPY ... TO PROGRAM. Hardening is idempotent (only what the superuser still owns is handed over) and runs before
// the migrations (so they create objects as the owner) and after them (a new database's migrations create the roles
// the owner must be able to SET ROLE to, which only a superuser may grant). SL_DATABASE_HARDEN=off keeps the login
// as given.

const hardenLock = 7_310_051 // pg_advisory_xact_lock: one server hardens at a time

// HardenEnabled reports whether a superuser login is to be traded for the owner role (SL_DATABASE_HARDEN, on by
// default).
func HardenEnabled() bool {
	return !strings.EqualFold(strings.TrimSpace(os.Getenv("SL_DATABASE_HARDEN")), "off")
}

// OwnerPassword is the owner role's password, derived from key (the server's secrets key): every server of an
// instance works it out alike, and it is set again at every start, so a new key changes it.
func OwnerPassword(key []byte) string {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte("servicelater/database-owner"))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// IsSuperuser reports whether the pool's login is a Postgres superuser.
func IsSuperuser(ctx context.Context, pool *pgxpool.Pool) (bool, error) {
	var super bool
	err := pool.QueryRow(ctx, "SELECT rolsuper FROM pg_roles WHERE rolname = current_user").Scan(&super)
	return super, err
}

// Harden, on a superuser's pool, makes sure of the owner role with password, hands it the database and every object
// of this application the superuser still owns, and lets it act as the application's roles. It returns the owner's
// connection address, the given url with the owner's name and password.
func Harden(ctx context.Context, superPool *pgxpool.Pool, superURL, password string) (string, error) {
	var owner string
	err := pgx.BeginFunc(ctx, superPool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", hardenLock); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, "SELECT current_database() || '_owner'").Scan(&owner); err != nil {
			return err
		}
		var exists bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = $1)", owner).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			if _, err := tx.Exec(ctx, fmt.Sprintf("CREATE ROLE %s LOGIN NOSUPERUSER CREATEROLE NOCREATEDB NOREPLICATION NOBYPASSRLS",
				pgx.Identifier{owner}.Sanitize())); err != nil {
				return err
			}
			slog.Info("database: created a non-superuser owner role for the server", "role", owner)
		}
		// The password, the right attributes (a role made by hand keeps no superuser), and the database.
		if _, err := tx.Exec(ctx, fmt.Sprintf("ALTER ROLE %s LOGIN NOSUPERUSER CREATEROLE NOBYPASSRLS PASSWORD %s",
			pgx.Identifier{owner}.Sanitize(), quoteLiteral(password))); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DO $$ BEGIN EXECUTE format('ALTER DATABASE %I OWNER TO %I', current_database(), current_database() || '_owner'); END $$`); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "SELECT set_config('servicelater.harden_owner', $1, true)", owner); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, handOver); err != nil {
			return fmt.Errorf("handing the database's objects to %s: %w", owner, err)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	u, err := url.Parse(superURL)
	if err != nil {
		return "", fmt.Errorf("database address: %w", err)
	}
	u.User = url.UserPassword(owner, password)
	return u.String(), nil
}

// handOver gives the owner (setting servicelater.harden_owner) the schemas and every relation, function, procedure and type in them that the caller
// owns (not extensions' own), and, once they exist, the application's roles (to SET ROLE to and to administer) and
// default privileges like those the migrations set for the role that ran them.
const handOver = `DO $$
DECLARE
    owner text := current_setting('servicelater.harden_owner');
    r record;
BEGIN
    FOR r IN SELECT n.nspname FROM pg_namespace n
             WHERE n.nspname IN ('public', 'query', 'searchfn') AND pg_get_userbyid(n.nspowner) = current_user LOOP
        EXECUTE format('ALTER SCHEMA %I OWNER TO %I', r.nspname, owner);
    END LOOP;
    FOR r IN SELECT c.oid, c.relkind, n.nspname, c.relname FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
             WHERE n.nspname IN ('public', 'query', 'searchfn') AND pg_get_userbyid(c.relowner) = current_user
               AND c.relkind IN ('r', 'p', 'v', 'm', 'S', 'f')
               AND NOT EXISTS (SELECT 1 FROM pg_depend d WHERE d.objid = c.oid AND d.deptype IN ('e', 'a', 'i'))
    LOOP
        EXECUTE format('ALTER %s %I.%I OWNER TO %I',
            CASE r.relkind WHEN 'v' THEN 'VIEW' WHEN 'm' THEN 'MATERIALIZED VIEW' WHEN 'S' THEN 'SEQUENCE'
                           WHEN 'f' THEN 'FOREIGN TABLE' ELSE 'TABLE' END, r.nspname, r.relname, owner);
    END LOOP;
    FOR r IN SELECT p.oid, p.prokind FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
             WHERE n.nspname IN ('public', 'query', 'searchfn') AND pg_get_userbyid(p.proowner) = current_user
               AND NOT EXISTS (SELECT 1 FROM pg_depend d WHERE d.objid = p.oid AND d.deptype = 'e')
    LOOP
        EXECUTE format('ALTER %s %s OWNER TO %I', CASE r.prokind WHEN 'p' THEN 'PROCEDURE' WHEN 'a' THEN 'AGGREGATE' ELSE 'FUNCTION' END,
            r.oid::regprocedure, owner);
    END LOOP;
    FOR r IN SELECT t.oid FROM pg_type t JOIN pg_namespace n ON n.oid = t.typnamespace
             WHERE n.nspname IN ('public', 'query', 'searchfn') AND pg_get_userbyid(t.typowner) = current_user
               AND t.typtype IN ('d', 'e') AND t.typelem = 0
               AND NOT EXISTS (SELECT 1 FROM pg_depend d WHERE d.objid = t.oid AND d.deptype = 'e')
    LOOP
        EXECUTE format('ALTER TYPE %s OWNER TO %I', r.oid::regtype, owner);
    END LOOP;
    -- The application's roles: the owner sets role to them per request, and sets the query role's password.
    FOR r IN SELECT rolname FROM pg_roles WHERE rolname IN ('servicelater_app', current_database() || '_query') LOOP
        EXECUTE format('GRANT %I TO %I WITH ADMIN TRUE, INHERIT FALSE, SET TRUE', r.rolname, owner);
    END LOOP;
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'servicelater_app') THEN
        EXECUTE format('ALTER DEFAULT PRIVILEGES FOR ROLE %I IN SCHEMA public GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO servicelater_app', owner);
        EXECUTE format('ALTER DEFAULT PRIVILEGES FOR ROLE %I IN SCHEMA public GRANT USAGE, SELECT ON SEQUENCES TO servicelater_app', owner);
    END IF;
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = current_database() || '_query')
       AND EXISTS (SELECT 1 FROM pg_namespace WHERE nspname = 'query') THEN
        EXECUTE format('ALTER DEFAULT PRIVILEGES FOR ROLE %I IN SCHEMA query GRANT SELECT ON TABLES TO %I', owner, current_database() || '_query');
    END IF;
END $$`

func quoteLiteral(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// Opened is a database connection as a server or a command uses it: the pool, and the address it was made from (the
// owner's, once hardened), for further pools; Super is set while a superuser's pool is kept to finish hardening
// after the migrations (FinishHardening), and nil otherwise.
type Opened struct {
	Pool  *pgxpool.Pool
	URL   string
	super *pgxpool.Pool
	pw    string
}

// OpenHardened connects (waiting up to wait for a database still starting) and, when the login is a superuser,
// hardening is on and key is given, trades it for the owner role (Harden). Without a key it keeps the superuser and
// says so. Call FinishHardening after the migrations.
func OpenHardened(ctx context.Context, rawURL string, key []byte, wait time.Duration) (*Opened, error) {
	pool, err := ConnectWaiting(ctx, rawURL, wait)
	if err != nil {
		return nil, err
	}
	super, err := IsSuperuser(ctx, pool)
	if err != nil {
		pool.Close()
		return nil, err
	}
	if !super {
		return &Opened{Pool: pool, URL: rawURL}, nil
	}
	if !HardenEnabled() || len(key) == 0 {
		slog.Warn("database: the server is connected as a Postgres superuser; give it a non-superuser login, or a secrets key "+
			"(SL_SECRETS_KEY) so it makes its own (security review M6)", "harden", HardenEnabled())
		return &Opened{Pool: pool, URL: rawURL}, nil
	}
	pw := OwnerPassword(key)
	ownerURL, err := Harden(ctx, pool, rawURL, pw)
	if err != nil {
		pool.Close()
		return nil, fmt.Errorf("database: making the non-superuser owner role (SL_DATABASE_HARDEN=off to skip): %w", err)
	}
	owned, err := Connect(ctx, ownerURL)
	if err != nil {
		pool.Close()
		return nil, fmt.Errorf("database: connecting as the owner role: %w", err)
	}
	return &Opened{Pool: owned, URL: ownerURL, super: pool, pw: pw}, nil
}

// FinishHardening, after the migrations, hands the owner what they made and lets it act as the roles they created
// (on a new database), then lets the superuser's connections go.
func (o *Opened) FinishHardening(ctx context.Context, rawURL string) error {
	if o.super == nil {
		return nil
	}
	defer func() { o.super.Close(); o.super = nil }()
	_, err := Harden(ctx, o.super, rawURL, o.pw)
	return err
}
