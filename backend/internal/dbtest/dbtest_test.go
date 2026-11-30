package dbtest

import (
	"context"
	"testing"
)

func TestScratchURLRequiresAnExplicitScratchDatabase(t *testing.T) {
	for dsn, want := range map[string]bool{
		"postgres://localhost/servicelater_test?sslmode=disable": true,
		"postgres://localhost/servicelater":                      false,
		"postgres://localhost":                                   false,
		"postgres://localhost/sl_test?dbname=servicelater":       false,
		"postgres://localhost/sl_test?service=deployment":        false,
	} {
		if got := scratchURL(dsn); got != want {
			t.Errorf("scratchURL(%q) = %v, want %v", dsn, got, want)
		}
	}
}

// A new table that no reset reaches keeps its rows from one test to the next. Every table must be emptied (named in
// truncated, or reached by CASCADE through a foreign key to one that is) or listed in retained with a reason.
func TestEveryTableIsResetOrRetained(t *testing.T) {
	pool := Pool(t)
	ctx := context.Background()
	rows, err := pool.Query(ctx, `WITH RECURSIVE reset(oid) AS (
			SELECT c.oid FROM pg_class c WHERE c.relnamespace = 'public'::regnamespace AND c.relkind = 'r' AND c.relname = ANY($1)
			UNION
			SELECT con.conrelid FROM pg_constraint con JOIN reset ON con.confrelid = reset.oid WHERE con.contype = 'f')
		SELECT c.relname, c.oid IN (SELECT oid FROM reset) FROM pg_class c
		WHERE c.relnamespace = 'public'::regnamespace AND c.relkind = 'r' ORDER BY 1`, truncated)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	seen := map[string]bool{}
	for rows.Next() {
		var name string
		var emptied bool
		if err := rows.Scan(&name, &emptied); err != nil {
			t.Fatal(err)
		}
		seen[name] = true
		_, kept := retained[name]
		switch {
		case !emptied && !kept:
			t.Errorf("%s is neither reset nor retained: add it to truncated, or to retained with the reason, in dbtest.go", name)
		case emptied && kept:
			t.Errorf("%s is reset and also listed as retained", name)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	for name := range retained {
		if !seen[name] {
			t.Errorf("retained lists %s, which is no table", name)
		}
	}
	for _, name := range truncated {
		if !seen[name] {
			t.Errorf("truncated lists %s, which is no table", name)
		}
	}
}
