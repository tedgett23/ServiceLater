package records

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/servicelater/servicelater/backend/internal/apps"
	"github.com/servicelater/servicelater/backend/internal/db/dbgen"
)

// Reference fields (docs/apps-platform.md §8.1, "Reference fields"): a field that points at a person, a group or a
// row of an app's table holds its id. Whatever holds one (a record, a table's row, a CMDB item) is checked and shown
// the same way, through these two.

// CheckReferences refuses a reference field changed to point at nothing: no such person (or deactivated), group or
// row of the table it names. Values that did not change are left alone, as a form leaves stored values.
func CheckReferences(ctx context.Context, q *dbgen.Queries, fields []apps.FormField, before, after map[string]any) error {
	for _, fd := range fields {
		if fd.Type != apps.FieldReference {
			continue
		}
		v, ok := after[fd.Name].(string)
		if !ok || v == "" {
			continue
		}
		if was, ok := before[fd.Name].(string); ok && was == v {
			continue
		}
		id, err := uuid.Parse(v)
		if err != nil {
			return Invalid(fmt.Sprintf("%s takes an id", fd.Label))
		}
		exists, err := q.ReferenceExists(ctx, dbgen.ReferenceExistsParams{Target: fd.To, ID: id})
		if err != nil {
			return err
		}
		if !exists {
			return Invalid(fmt.Sprintf("%s points at %s that does not exist", fd.Label, map[bool]string{true: "someone", false: "something"}[fd.To == apps.RefPerson]))
		}
	}
	return nil
}

// ReferenceLabels are the names to show for the reference fields' values in each set of values, by id: a person's
// name, a group's, a row's. Those that no longer exist are left out (the page shows them as removed).
func ReferenceLabels(ctx context.Context, q *dbgen.Queries, fields []apps.FormField, values ...map[string]any) (map[string]string, error) {
	return referenceNames(ctx, q, false, fields, values...)
}

// ReferenceKeys are what a CSV file names each reference by, by id: a person's email, a group's or row's name (what
// an import reads back).
func ReferenceKeys(ctx context.Context, q *dbgen.Queries, fields []apps.FormField, values ...map[string]any) (map[string]string, error) {
	return referenceNames(ctx, q, true, fields, values...)
}

func referenceNames(ctx context.Context, q *dbgen.Queries, keys bool, fields []apps.FormField, values ...map[string]any) (map[string]string, error) {
	var people, groups, rows []uuid.UUID
	for _, fd := range fields {
		if fd.Type != apps.FieldReference {
			continue
		}
		for _, vs := range values {
			s, _ := vs[fd.Name].(string)
			id, err := uuid.Parse(s)
			if err != nil {
				continue
			}
			switch fd.To {
			case apps.RefPerson:
				people = append(people, id)
			case apps.RefGroup:
				groups = append(groups, id)
			default:
				rows = append(rows, id)
			}
		}
	}
	out := map[string]string{}
	if len(people)+len(groups)+len(rows) == 0 {
		return out, nil
	}
	found, err := q.ReferenceLabels(ctx, dbgen.ReferenceLabelsParams{People: people, Groups: groups, Rows: rows})
	for _, f := range found {
		if keys {
			out[f.ID.String()] = f.Key
		} else {
			out[f.ID.String()] = f.Label
		}
	}
	return out, err
}

// WithRequesterFields fills in the requester's added fields (record.requester_fields), as q's reader may see them.
// It reads nothing while no installed app adds fields to people.
func WithRequesterFields(ctx context.Context, q *dbgen.Queries, reg *apps.Registry, t *Ticket) error {
	if t == nil || reg == nil || len(reg.PersonFields()) == 0 || t.RequesterID == uuid.Nil {
		return nil
	}
	raw, err := q.GetPersonFields(ctx, t.RequesterID)
	if err != nil {
		return err
	}
	t.RequesterFields = DecodeFields(raw)
	return nil
}
