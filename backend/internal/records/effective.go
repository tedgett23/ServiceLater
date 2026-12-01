package records

import (
	"context"
	"fmt"
	"time"

	"github.com/servicelater/servicelater/backend/internal/authz"
	"github.com/servicelater/servicelater/backend/internal/db/dbgen"
)

// Saying when a change happened (docs/apps-platform.md §7.8, "Importing history"). An actor holding
// records:backdate:<type> may give the time a record was created or a change was made, as an import from another
// system does. For that one save the time is "now": rules and guards see it, the record's created_at or updated_at and
// its history carry it (00007_records and 00013_history set them from app.effective_at), and SLA clocks move at it, with alerts
// that were owed before the save recorded but not sent (trackSLAs).

// Drift is how far ahead of the server's clock a given time may be.
const Drift = time.Minute

type effectiveKey struct{}

// withTime marks ctx as a save happening at t.
func withTime(ctx context.Context, t time.Time) context.Context {
	return context.WithValue(ctx, effectiveKey{}, t)
}

// withoutTime marks ctx as a save happening now, whatever it was given.
func withoutTime(ctx context.Context) context.Context {
	return context.WithValue(ctx, effectiveKey{}, nil)
}

// givenTime is the time the save in ctx was given, if any.
func givenTime(ctx context.Context) (time.Time, bool) {
	t, ok := ctx.Value(effectiveKey{}).(time.Time)
	return t, ok
}

// saveTime is when the save in ctx happens: the time it was given, else now.
func saveTime(ctx context.Context) time.Time {
	if t, ok := givenTime(ctx); ok {
		return t
	}
	return time.Now()
}

type historicalKey struct{}

// Historical marks ctx as work set off by a save that said when it happened (an import), done later: an async rule
// the save queued. Like the save itself, it notifies nobody (silent).
func Historical(ctx context.Context) context.Context {
	return context.WithValue(ctx, historicalKey{}, true)
}

// silent reports whether notifications are left out here: a save that says when it happened is history being
// brought in, not news, as SLA alerts already in the past are recorded and never sent (docs §7.8).
func silent(ctx context.Context) bool {
	if _, given := givenTime(ctx); given {
		return true
	}
	h, _ := ctx.Value(historicalKey{}).(bool)
	return h
}

// stamp is how a time is written for display in a refusal.
func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339) }

// mayBackdate refuses an actor who may not say when a change to a record of this type happened, and a time in the
// future.
func mayBackdate(a Actor, recordType string, at time.Time) error {
	if !a.CanRecord(authz.Backdate, recordType) {
		return needs("saying when a change happened", recordType, authz.Backdate)
	}
	if at.After(time.Now().Add(Drift)) {
		return Invalid(fmt.Sprintf("%s is in the future: a change cannot be said to happen later than now", stamp(at)))
	}
	return nil
}

// checkChangeTime refuses a time for a change to an existing record: never before it was created, and never before
// its last recorded change, so its history stays in order (a re-run import is refused, not written out of order).
func checkChangeTime(a Actor, t dbgen.Task, at time.Time) error {
	if err := mayBackdate(a, t.Type, at); err != nil {
		return err
	}
	if t.CreatedAt.Valid && at.Before(t.CreatedAt.Time) {
		return Invalid(fmt.Sprintf("%s is before the record was created (%s)", stamp(at), stamp(t.CreatedAt.Time)))
	}
	if t.UpdatedAt.Valid && at.Before(t.UpdatedAt.Time) {
		return Invalid(fmt.Sprintf("%s is before the record's last change (%s): changes must be given in the order they happened", stamp(at), stamp(t.UpdatedAt.Time)))
	}
	return nil
}

// setTime makes the database write t as the time of what this transaction saves, until undone with the returned
// function, so the next save in the same transaction (a script's next update) happens now unless it says otherwise.
// Saves are never made inside one another, so there is nothing to put back.
func setTime(ctx context.Context, q *dbgen.Queries, t time.Time) (func(), error) {
	if err := q.SetEffectiveAt(ctx, t.UTC().Format(time.RFC3339Nano)); err != nil {
		return nil, err
	}
	// Undoing it fails only when the transaction has already failed, and then nothing more is saved in it.
	return func() { _ = q.SetEffectiveAt(context.WithoutCancel(ctx), "") }, nil
}
