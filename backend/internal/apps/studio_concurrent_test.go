package apps_test

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"github.com/servicelater/servicelater/backend/internal/apps"
	"github.com/servicelater/servicelater/backend/internal/db"
	"github.com/servicelater/servicelater/backend/internal/db/dbgen"
	"github.com/servicelater/servicelater/backend/internal/dbtest"

	"github.com/jackc/pgx/v5"
)

// Editors changing different files of one app at the same time must all keep their edits. Each save used to compile
// the whole app from the layer it had read, and the last install put the earlier definitions back.
func TestConcurrentStudioSavesOfDifferentFilesAllLand(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.Pool(t)
	dbtest.InstallFirstParty(t, pool)

	names := []string{"incident-on-hold", "incident-resolved", "resolve-breached", "resolve-warning", "respond-breached", "respond-warning"}
	var wg sync.WaitGroup
	errs := make([]error, len(names))
	for i, n := range names {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, errs[i] = apps.UpdateStudio(ctx, pool, apps.StudioUpdate{App: "incident-management", InstalledBy: "test",
				Files: map[string][]byte{"notifications/" + n + ".yaml": []byte(fmt.Sprintf("title: \"Edited %d\"\n", i))}})
		}()
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("save %d reported %v", i, err)
		}
	}

	var stored map[string][]byte
	if err := db.WithSystem(ctx, pool, func(tx pgx.Tx) (err error) {
		stored, err = apps.LoadStudio(ctx, dbgen.New(tx), "incident-management")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if len(stored) != len(names) {
		t.Errorf("%d of %d edits are stored", len(stored), len(names))
	}
	reg := apps.NewRegistry(pool)
	if err := reg.Load(ctx); err != nil {
		t.Fatal(err)
	}
	for i, n := range names {
		want := fmt.Sprintf("Edited %d", i)
		if got := reg.Notification("incident-management", n); got == nil || got.Title != want {
			t.Errorf("%s is installed as %+v, want title %q", n, got, want)
		}
	}
}
