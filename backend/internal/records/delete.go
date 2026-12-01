package records

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/servicelater/servicelater/backend/internal/authz"
	"github.com/servicelater/servicelater/backend/internal/db/dbgen"
)

// Delete removes a record for good: with records:delete:<type>, and only once nothing points at it (its tasks, the
// incidents and changes linked to it as a problem), else a conflict naming them. Its comments, links, files, clocks
// and notifications go with it; the trigger tasks_deleted (00021_record_deletions) keeps what was deleted in
// record_deletions, cancels the record's runs and tells those watching. Rules do not run: no app reacts to a delete.
func (s *Service) Delete(ctx context.Context, q *dbgen.Queries, a Actor, id uuid.UUID) error {
	row, err := q.GetTaskForUpdate(ctx, id)
	if err != nil {
		return err
	}
	if !a.CanRecord(authz.Delete, row.Type) {
		return needs("deleting it", row.Type, authz.Delete)
	}
	deps, err := q.RecordDependents(ctx, id)
	if err != nil {
		return err
	}
	var held []string
	for _, d := range []struct {
		n    int64
		what string
	}{{deps.Tasks, "task"}, {deps.Incidents, "incident"}, {deps.Changes, "change"}} {
		if d.n > 0 {
			held = append(held, plural(d.n, d.what))
		}
	}
	if len(held) > 0 {
		return Conflict(fmt.Sprintf("it cannot be deleted while %s point at it: delete or unlink them first", strings.Join(held, " and ")))
	}
	n, err := q.DeleteTask(ctx, id)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23503" {
		return Conflict("it cannot be deleted while other records point at it: delete or unlink them first")
	}
	if err != nil {
		return err
	}
	if n == 0 {
		return needs("deleting it", row.Type, authz.Delete)
	}
	return nil
}

func plural(n int64, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}
