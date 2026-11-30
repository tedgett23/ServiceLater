package api_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/servicelater/servicelater/backend/internal/apps"
	"github.com/servicelater/servicelater/backend/internal/db"
	"github.com/servicelater/servicelater/backend/internal/db/dbgen"
	"github.com/servicelater/servicelater/backend/internal/expr"
	"github.com/servicelater/servicelater/backend/internal/records"
)

// What a query step can filter by (apps.QueryFields) is what the database function app_find_records knows.
func TestQueryFieldsMatchTheDatabase(t *testing.T) {
	h, pool, _ := setupApps(t)
	admin := newActor(t, h, pool, "boss@x.test", "admin")
	sample := map[string]any{"text": "x", "id": uuid.NewString(), "time": time.Now()}
	for _, typ := range apps.CoreRecordTypes {
		fields, ok := apps.QueryFields(typ)
		if !ok {
			continue
		}
		for field, kind := range fields {
			for _, op := range apps.LookupOps {
				v := sample[kind]
				if op == "in" {
					if kind == "time" {
						continue
					}
					v = []string{sample[kind].(string)}
				}
				raw, _ := json.Marshal([]expr.Filter{{Field: field, Op: op, Value: v}})
				err := db.WithUser(context.Background(), pool, uuid.MustParse(admin.id), func(tx pgx.Tx) error {
					_, err := dbgen.New(tx).FindRecords(context.Background(), dbgen.FindRecordsParams{Type: typ, Filters: raw, Max: 5})
					return err
				})
				if err != nil {
					t.Errorf("%s.%s %s: %v", typ, field, op, err)
				}
			}
		}
	}
}

// Extra fields (fields.<name>) go through app_form_field_condition in both functions: every operator with each kind of
// value runs, ranges on text are refused, and a name that could not be a field's is refused before any SQL is built.
func TestFormFieldFiltersRunInTheDatabase(t *testing.T) {
	h, pool, _ := setupApps(t)
	admin := newActor(t, h, pool, "boss@x.test", "admin")
	values := map[string]any{"text": "INC1", "number": int64(3), "time": time.Now()}
	for _, op := range apps.LookupOps {
		for kind, v := range values {
			if op == "in" {
				v = []string{"INC1", "3"}
			}
			filters := []expr.Filter{{Field: "fields.servicenow_number", Op: op, Value: v}}
			refused := kind == "text" && op != "eq" && op != "ne" && op != "in" || kind == "time" && op == "in"
			if op == "in" && kind != "text" {
				continue // in always takes a list of text
			}
			raw, _ := json.Marshal(filters)
			err := db.WithUser(context.Background(), pool, uuid.MustParse(admin.id), func(tx pgx.Tx) error {
				q := dbgen.New(tx)
				if _, err := q.FindRecords(context.Background(), dbgen.FindRecordsParams{Type: "incident", Filters: raw, Max: 5}); err != nil {
					return err
				}
				_, err := records.Counter(q)(context.Background(), "incident", filters)
				return err
			})
			switch {
			case refused && (err == nil || !strings.Contains(err.Error(), "cannot be compared")):
				t.Errorf("%s with a %s value: %v, want refused", op, kind, err)
			case !refused && err != nil:
				t.Errorf("%s with a %s value: %v", op, kind, err)
			}
		}
	}
	for _, bad := range []string{"fields.Bad", "fields.a b", "fields.x'; drop table tasks; --", "fields."} {
		raw, _ := json.Marshal([]expr.Filter{{Field: bad, Op: "eq", Value: "x"}})
		err := db.WithUser(context.Background(), pool, uuid.MustParse(admin.id), func(tx pgx.Tx) error {
			_, err := dbgen.New(tx).FindRecords(context.Background(), dbgen.FindRecordsParams{Type: "incident", Filters: raw, Max: 5})
			return err
		})
		if err == nil || !strings.Contains(err.Error(), "is not a form field") {
			t.Errorf("%q: %v", bad, err)
		}
	}
	// A freeze has no form fields.
	err := db.WithUser(context.Background(), pool, uuid.MustParse(admin.id), func(tx pgx.Tx) error {
		_, err := records.Counter(dbgen.New(tx))(context.Background(), "freeze_window", []expr.Filter{{Field: "fields.x", Op: "eq", Value: "y"}})
		return err
	})
	if err == nil || !strings.Contains(err.Error(), "cannot be filtered by") {
		t.Errorf("a freeze by a form field: %v", err)
	}
}
