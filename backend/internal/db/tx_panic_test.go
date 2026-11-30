package db_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/servicelater/servicelater/backend/internal/db"
	"github.com/servicelater/servicelater/backend/internal/dbtest"
)

// A callback that panics must still give its connection back: the HTTP router recovers the panic and the process
// carries on, so a connection left checked out would shrink the pool until every request hangs.
func TestAPanickingCallbackReleasesItsConnection(t *testing.T) {
	testPool(t) // migrates and resets the scratch database
	cfg, err := pgxpool.ParseConfig(dbtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	cfg.MaxConns = 1
	pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	user := mkUser(t, pool, "panic@x", "agent")
	var principal uuid.UUID
	if err := db.WithSystem(context.Background(), pool, func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), "SELECT app_principal('panic-app')").Scan(&principal)
	}); err != nil {
		t.Fatal(err)
	}

	runs := map[string]func(context.Context, func(pgx.Tx) error) error{
		"WithSystem": func(ctx context.Context, fn func(pgx.Tx) error) error { return db.WithSystem(ctx, pool, fn) },
		"WithUser":   func(ctx context.Context, fn func(pgx.Tx) error) error { return db.WithUser(ctx, pool, user, fn) },
		"WithPrincipal": func(ctx context.Context, fn func(pgx.Tx) error) error {
			return db.WithPrincipal(ctx, pool, principal, uuid.Nil, fn)
		},
	}
	for name, run := range runs {
		t.Run(name, func(t *testing.T) {
			func() {
				defer func() {
					if recover() == nil {
						t.Fatal("the panic did not reach the caller")
					}
				}()
				_ = run(context.Background(), func(pgx.Tx) error { panic("boom") })
			}()
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if err := db.WithSystem(ctx, pool, func(tx pgx.Tx) error {
				_, err := tx.Exec(ctx, "SELECT 1")
				return err
			}); err != nil {
				t.Fatalf("the next transaction could not run: %v", err)
			}
		})
	}
}
