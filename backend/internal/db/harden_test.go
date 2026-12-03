package db_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	sldb "github.com/servicelater/servicelater/backend/internal/db"
	"github.com/servicelater/servicelater/backend/internal/dbtest"
)

// Security review M6: a server given a superuser login migrates and runs as a non-superuser owner role it makes for
// itself, which owns everything and may act as the application's roles; a database migrated by a superuser before
// is handed over the same way; and running it again changes nothing.
func TestAServerGivenASuperuserRunsAsAnOwnerRole(t *testing.T) {
	ctx := context.Background()
	url := dbtest.FreshDatabase(t)
	probe, err := sldb.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	super, err := sldb.IsSuperuser(ctx, probe)
	probe.Close()
	if err != nil || !super {
		t.Skip("the test database login is not a superuser: nothing to harden")
	}
	// An install from before: migrated by the superuser.
	old, err := sldb.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	if err := sldb.Migrate(ctx, old); err != nil {
		t.Fatal(err)
	}
	old.Close()

	key := []byte("0123456789abcdef0123456789abcdef")
	for range 2 { // and again: nothing changes
		o, err := sldb.OpenHardened(ctx, url, key, time.Second)
		if err != nil {
			t.Fatal(err)
		}
		if err := sldb.Migrate(ctx, o.Pool); err != nil {
			t.Fatal(err)
		}
		if err := o.FinishHardening(ctx, url); err != nil {
			t.Fatal(err)
		}
		if super, err := sldb.IsSuperuser(ctx, o.Pool); err != nil || super {
			t.Fatalf("still a superuser: %v %v", super, err)
		}
		var leftover int
		if err := o.Pool.QueryRow(ctx, `SELECT
			(SELECT count(*) FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
			  WHERE n.nspname IN ('public', 'query', 'searchfn') AND c.relowner <> (SELECT oid FROM pg_roles WHERE rolname = current_user)) +
			(SELECT count(*) FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
			  WHERE n.nspname IN ('public', 'query', 'searchfn') AND p.proowner <> (SELECT oid FROM pg_roles WHERE rolname = current_user)
			    AND NOT EXISTS (SELECT 1 FROM pg_depend d WHERE d.objid = p.oid AND d.deptype = 'e'))`).Scan(&leftover); err != nil {
			t.Fatal(err)
		}
		if leftover != 0 {
			t.Errorf("%d objects not owned by the owner role", leftover)
		}
		// It acts as the application role, under RLS, as every request does.
		if err := sldb.WithUser(ctx, o.Pool, uuid.New(), func(tx pgx.Tx) error {
			var n int
			return tx.QueryRow(ctx, "SELECT count(*) FROM tasks").Scan(&n)
		}); err != nil {
			t.Errorf("as the application role: %v", err)
		}
		o.Pool.Close()
	}
}
