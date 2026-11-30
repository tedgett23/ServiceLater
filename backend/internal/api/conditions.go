package api

import (
	"net/http"
	"time"

	"github.com/servicelater/servicelater/backend/internal/auth"
	"github.com/servicelater/servicelater/backend/internal/db/dbgen"
	"github.com/servicelater/servicelater/backend/internal/expr"
	"github.com/servicelater/servicelater/backend/internal/records"
)

// maxConditionTests is how many expressions one try may work out: a condition and each of its parts.
const maxConditionTests = 60

// conditionTestRequest is a condition (and its parts) to work out against a record.
type conditionTestRequest struct {
	// Record is the record's reference (INC42) or id.
	Record string `json:"record"`
	// Expressions are CEL conditions, as rules, forms and SLAs write them: usually the whole condition first, then
	// each of its parts, so the editor can say which held.
	Expressions []string `json:"expressions"`
}

// conditionResultDTO is one expression worked out.
type conditionResultDTO struct {
	// Value is whether it held; absent when it could not be worked out (Error says why).
	Value *bool  `json:"value,omitempty"`
	Error string `json:"error,omitempty"`
}

type conditionTestDTO struct {
	Reference string               `json:"reference"`
	Title     string               `json:"title"`
	Results   []conditionResultDTO `json:"results"`
}

// POST /conditions/test (rules:edit, forms:manage, catalog:manage, slas:manage or workflows:edit) with {"record",
// "expressions"}: work conditions out against a record as they would be on a save of it, by the caller: compiled
// against its type's form, read as the caller (under RLS), with nothing changed, so old is the record as it is and
// a test of whether something changed is false. Lookups are not counted here: an expression that reads one fails.
func (h *handlers) testConditions(w http.ResponseWriter, r *http.Request) {
	var req conditionTestRequest
	if !decode(w, r, &req) {
		return
	}
	if len(req.Expressions) == 0 || len(req.Expressions) > maxConditionTests {
		writeError(w, http.StatusUnprocessableEntity, "send 1 to 60 expressions")
		return
	}
	var out conditionTestDTO
	if !h.tx(w, r, func(q *dbgen.Queries, p auth.Principal) error {
		u, err := q.GetUser(r.Context(), p.UserID)
		if err != nil {
			return err
		}
		t, err := resolveTicket(r.Context(), q, req.Record)
		if err != nil {
			return err
		}
		full, err := records.Load(r.Context(), q, t.ID)
		if err != nil {
			return err
		}
		out.Reference, out.Title = full.Reference, full.Title
		env, err := expr.RuleFor(h.apps.FormOf(full.Type, full.CatalogItem).Types())
		if err != nil {
			return err
		}
		rec := full.ExprRecord()
		in := expr.Input{Record: rec, Old: rec, Now: time.Now(), Event: "update",
			User: &expr.User{ID: u.ID.String(), Name: u.Name, Email: u.Email, Role: u.Role}}
		for _, src := range req.Expressions {
			res := conditionResultDTO{}
			prog, err := env.Preview(src)
			if err == nil {
				var v bool
				if v, err = prog.Eval(r.Context(), in); err == nil {
					res.Value = &v
				}
			}
			if err != nil {
				res.Error = err.Error()
			}
			out.Results = append(out.Results, res)
		}
		return nil
	}) {
		return
	}
	writeJSON(w, http.StatusOK, out)
}
