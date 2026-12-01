package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/servicelater/servicelater/backend/internal/auth"
	"github.com/servicelater/servicelater/backend/internal/db/dbgen"
)

// stepDataDTO is one visit to a workflow step with the variables it started with and those it changed, for the
// builder's step window and the run viewer. Values too large to keep whole come as {"$trimmed": {bytes, items or
// chars}, "$value": their first part}.
type stepDataDTO struct {
	RunID      uuid.UUID       `json:"run_id"`
	Seq        int32           `json:"seq"`
	StepID     string          `json:"step_id"`
	Type       string          `json:"type"`
	Outcome    string          `json:"outcome" enum:"ok,waiting,timeout,failed"`
	Detail     json.RawMessage `json:"detail"`
	Error      string          `json:"error"`
	DurationMs int32           `json:"duration_ms"`
	At         time.Time       `json:"at"`
	// Pass is the pass of a run that repeats the visit was in, from 1.
	Pass int64 `json:"pass"`
	// Recorded is false for a visit made before steps kept their variables: In and Out are then empty.
	Recorded bool `json:"recorded"`
	// In is every variable as the step found it; Out what it changed (a removed variable as null).
	In  map[string]any `json:"in"`
	Out map[string]any `json:"out"`
	// Reference is the run's record, when it has one and the reader may see it.
	Reference string `json:"reference,omitempty"`
}

// stepData works out a visit's variables: the snapshot where its pass began, with the changes of every step between.
func stepData(ctx context.Context, q *dbgen.Queries, s dbgen.WorkflowStep) (stepDataDTO, error) {
	out := stepDataDTO{RunID: s.ExecutionID, Seq: s.Seq, StepID: s.StepID, Type: s.Type, Outcome: s.Outcome, Detail: s.Detail,
		Error: s.Error, DurationMs: s.DurationMs, At: s.CreatedAt.Time, In: map[string]any{}, Out: map[string]any{}}
	if len(out.Detail) == 0 {
		out.Detail = json.RawMessage("{}")
	}
	start, err := q.GetPassStart(ctx, dbgen.GetPassStartParams{ExecutionID: s.ExecutionID, Seq: s.Seq})
	if errors.Is(err, pgx.ErrNoRows) || s.VarsOut == nil {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	out.Recorded = true
	_ = json.Unmarshal(start.VarsIn, &out.In)
	if out.In == nil {
		out.In = map[string]any{}
	}
	changes, err := q.ListStepChanges(ctx, dbgen.ListStepChangesParams{ExecutionID: s.ExecutionID, FromSeq: start.Seq, ToSeq: s.Seq})
	if err != nil {
		return out, err
	}
	for _, c := range changes {
		var m map[string]any
		if json.Unmarshal(c.VarsOut, &m) != nil {
			continue
		}
		for k, v := range m {
			if v == nil {
				delete(out.In, k)
			} else {
				out.In[k] = v
			}
		}
	}
	_ = json.Unmarshal(s.VarsOut, &out.Out)
	if out.Out == nil {
		out.Out = map[string]any{}
	}
	out.Pass, err = q.CountPassesTo(ctx, dbgen.CountPassesToParams{ExecutionID: s.ExecutionID, Seq: s.Seq})
	return out, err
}

// GET /workflow-runs/{id}/steps/{seq} (workflows:read_all): one step of a run, with the variables it started with and
// those it changed.
func (h *handlers) getRunStep(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	seq, err := strconv.ParseInt(chi.URLParam(r, "seq"), 10, 32)
	if err != nil {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	var out stepDataDTO
	if !h.tx(w, r, func(q *dbgen.Queries, _ auth.Principal) error {
		s, err := q.GetStepAt(r.Context(), dbgen.GetStepAtParams{ExecutionID: id, Seq: int32(seq)}) //nolint:gosec // parsed as 32 bits
		if err != nil {
			return err
		}
		out, err = stepData(r.Context(), q, s)
		return err
	}) {
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// GET /workflows/{app}/{name}/steps/{step}/last (workflows:read_all or workflows:edit): the newest visit to a step among
// the workflow's 50 newest runs, with its variables, so the builder can show what the step works with. 404 when no
// recent run reached it.
func (h *handlers) getLastStepVisit(w http.ResponseWriter, r *http.Request) {
	var out stepDataDTO
	if !h.tx(w, r, func(q *dbgen.Queries, _ auth.Principal) error {
		s, err := q.LastStepVisit(r.Context(), dbgen.LastStepVisitParams{App: chi.URLParam(r, "app"), Workflow: chi.URLParam(r, "name"),
			StepID: chi.URLParam(r, "step")})
		if err != nil {
			return err
		}
		if out, err = stepData(r.Context(), q, s); err != nil {
			return err
		}
		if v, err := q.GetExecutionView(r.Context(), s.ExecutionID); err == nil {
			out.Reference = v.Reference
		}
		return nil
	}) {
		return
	}
	writeJSON(w, http.StatusOK, out)
}
