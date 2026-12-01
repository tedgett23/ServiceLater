package api

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/servicelater/servicelater/backend/internal/apps"
	"github.com/servicelater/servicelater/backend/internal/auth"
	"github.com/servicelater/servicelater/backend/internal/db"
	"github.com/servicelater/servicelater/backend/internal/db/dbgen"
	"github.com/servicelater/servicelater/backend/internal/records"
	"github.com/servicelater/servicelater/backend/internal/ruleruns"
	"github.com/servicelater/servicelater/backend/internal/workflow"
)

// runDTO is a workflow execution as the run viewer shows it.
type runDTO struct {
	ID          uuid.UUID  `json:"id"`
	App         string     `json:"app"`
	Workflow    string     `json:"workflow"`
	AppVersion  string     `json:"app_version"`
	TicketID    *uuid.UUID `json:"ticket_id"`
	Reference   string     `json:"reference"`
	StartedBy   uuid.UUID  `json:"started_by"`
	Status      string     `json:"status" enum:"queued,running,waiting,done,failed,cancelled"`
	CurrentStep string     `json:"current_step"`
	StepsRun    int32      `json:"steps_run"`
	// Iteration is the pass a run that repeats is on (0 for the first, and for every run without a repeat step).
	Iteration  int32      `json:"iteration"`
	Error      string     `json:"error"`
	WakeAt     *time.Time `json:"wake_at"`
	CreatedAt  time.Time  `json:"created_at"`
	UpdatedAt  time.Time  `json:"updated_at"`
	FinishedAt *time.Time `json:"finished_at"`

	// Only on a single run: what the workflow looked like when it started, the variables now, and what happened.
	Start string      `json:"start,omitempty"`
	Graph []graphStep `json:"graph,omitempty"`
	// Definition is the workflow as it was when this run started, in the builder's shape (steps and their layout), so
	// the run can be drawn on the same canvas.
	Definition *runDefinition `json:"definition,omitempty"`
	Vars       any            `json:"vars,omitempty"`
	// Steps are what happened, oldest first: at most the last maxRunSteps of them (StepsRun says how many there were).
	Steps []stepDTO `json:"steps,omitempty"`
	// ParentID is the run whose subflow or foreach step started this one; Children the runs this one's steps started.
	ParentID *uuid.UUID    `json:"parent_id,omitempty"`
	Children []childRunDTO `json:"children,omitempty"`
}

// childRunDTO is a run a subflow or foreach step started.
type childRunDTO struct {
	ID       uuid.UUID `json:"id"`
	Workflow string    `json:"workflow"`
	Status   string    `json:"status" enum:"queued,running,waiting,done,failed,cancelled"`
	Step     string    `json:"step"`
	Index    int32     `json:"index"`
}

type runDefinition struct {
	Start  string                `json:"start"`
	Steps  []apps.Step           `json:"steps"`
	Layout map[string]apps.Point `json:"layout"`
}

type graphStep struct {
	ID   string      `json:"id"`
	Type string      `json:"type"`
	Next []graphEdge `json:"next"`
}

// graphEdge is one way out of a step. Kind is empty for the ordinary "next", and "then"/"else"/"timeout" for the
// branches a condition, wait or approval step can take, so the viewer can label them.
type graphEdge struct {
	To   string `json:"to"`
	Kind string `json:"kind,omitempty"`
}

type stepDTO struct {
	Seq        int32           `json:"seq"`
	StepID     string          `json:"step_id"`
	Type       string          `json:"type"`
	Outcome    string          `json:"outcome" enum:"ok,waiting,timeout,failed"`
	Detail     json.RawMessage `json:"detail"`
	Error      string          `json:"error"`
	DurationMs int32           `json:"duration_ms"`
	At         time.Time       `json:"at"`
}

func ts(t pgtype.Timestamptz) *time.Time {
	if !t.Valid {
		return nil
	}
	return &t.Time
}

func toRun(e dbgen.WorkflowExecution, reference string) runDTO {
	d := runDTO{ID: e.ID, App: e.App, Workflow: e.Workflow, AppVersion: e.AppVersion, Reference: reference, StartedBy: e.StartedBy,
		Status: e.Status, CurrentStep: e.CurrentStep, StepsRun: e.StepsRun, Iteration: e.Iteration, Error: e.Error, WakeAt: ts(e.WakeAt),
		CreatedAt: e.CreatedAt.Time, UpdatedAt: e.UpdatedAt.Time, FinishedAt: ts(e.FinishedAt)}
	if e.RecordID.Valid {
		id := e.RecordID.UUID
		d.TicketID = &id
	}
	return d
}

// graphOf reads the pinned definition into the shape the viewer draws, plus the id of its start step.
func graphOf(definition []byte) ([]graphStep, string) {
	var wf apps.Workflow
	if json.Unmarshal(definition, &wf) != nil {
		return nil, ""
	}
	out := make([]graphStep, 0, len(wf.Steps))
	for _, s := range wf.Steps {
		g := graphStep{ID: s.ID, Type: s.Type, Next: []graphEdge{}}
		add := func(to, kind string) {
			if to != "" {
				g.Next = append(g.Next, graphEdge{To: to, Kind: kind})
			}
		}
		add(s.Next, "")
		add(s.Then, "then")
		add(s.Else, "else")
		add(s.OnTimeout, "timeout")
		add(s.OnError, "error")
		for _, name := range s.BranchNames() {
			add(s.Branches[name], name)
		}
		out = append(out, g)
	}
	return out, wf.Start
}

type workflowDTO struct {
	App        string `json:"app"`
	Name       string `json:"name"`
	Version    string `json:"version"`
	RecordType string `json:"record_type"`
	Steps      int    `json:"steps"`
	// Edited says it was changed in ServiceLater's workflow builder.
	Edited bool `json:"edited"`
}

// workflowAppDTO is an installed app a workflow can belong to, and what its steps may then do.
type workflowAppDTO struct {
	Name        string   `json:"name"`
	Permissions []string `json:"permissions"`
}

func (h *handlers) appsWithPermissions(ctx context.Context) []workflowAppDTO {
	out := []workflowAppDTO{}
	perms := map[string][]string{}
	_ = db.WithSystem(ctx, h.pool, func(tx pgx.Tx) error {
		rows, err := dbgen.New(tx).ListApps(ctx)
		for _, a := range rows {
			var m apps.Manifest
			if json.Unmarshal(a.Manifest, &m) == nil {
				perms[a.Name] = m.Permissions
			}
		}
		return err
	})
	for _, a := range h.apps.Apps() {
		p := perms[a.Name]
		if p == nil {
			p = []string{}
		}
		out = append(out, workflowAppDTO{Name: a.Name, Permissions: p})
	}
	return out
}

// GET /workflows (staff): the installed workflows, which can be started by hand and edited in the builder, and apps:
// the installed apps a new workflow can belong to, with what their steps may do.
func (h *handlers) listWorkflows(w http.ResponseWriter, r *http.Request) {
	edited, err := h.workflowEditedNames(r.Context())
	if err != nil {
		writeDBError(w, err)
		return
	}
	out := []workflowDTO{}
	for _, wf := range h.apps.Workflows() {
		out = append(out, workflowDTO{App: wf.App, Name: wf.Name, Version: wf.Version, RecordType: wf.RecordType, Steps: len(wf.Steps),
			Edited: edited[wf.App+"/"+wf.Name]})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out, "apps": h.appsWithPermissions(r.Context())})
}

// GET /workflow-runs?status=&ticket=&workflow=&limit=&offset= (staff)
func (h *handlers) listRuns(w http.ResponseWriter, r *http.Request) {
	qs := r.URL.Query()
	limit, offset := defaultLimit, 0
	if !intParam(w, qs.Get("limit"), "limit", 1, maxLimit, &limit) || !intParam(w, qs.Get("offset"), "offset", 0, 1<<30, &offset) {
		return
	}
	arg := dbgen.ListExecutionViewsParams{Limit: int32(limit + 1), Offset: int32(offset)} //nolint:gosec // bounded by intParam
	if s := qs.Get("status"); s != "" {
		switch s {
		case workflow.Queued, workflow.Running, workflow.Waiting, workflow.Done, workflow.Failed, workflow.Cancelled:
			arg.Status = pgtype.Text{String: s, Valid: true}
		default:
			writeError(w, http.StatusBadRequest, "unknown status")
			return
		}
	}
	if s := qs.Get("workflow"); s != "" {
		arg.Workflow = pgtype.Text{String: s, Valid: true}
	}
	if s := qs.Get("app"); s != "" {
		arg.App = pgtype.Text{String: s, Valid: true}
	}
	var out []runDTO
	more := false
	if !h.tx(w, r, func(q *dbgen.Queries, _ auth.Principal) error {
		if s := qs.Get("ticket"); s != "" {
			t, err := resolveTicket(r.Context(), q, s)
			if err != nil {
				return err
			}
			arg.RecordID = uuid.NullUUID{UUID: t.ID, Valid: true}
		}
		rows, err := q.ListExecutionViews(r.Context(), arg)
		if err != nil {
			return err
		}
		if len(rows) > limit {
			rows, more = rows[:limit], true
		}
		for _, row := range rows {
			out = append(out, toRun(row.WorkflowExecution, row.Reference))
		}
		return nil
	}) {
		return
	}
	if out == nil {
		out = []runDTO{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out, "limit": limit, "offset": offset, "has_more": more})
}

// maxRunSteps is the most steps one run's page shows: a run that repeats may take thousands.
const maxRunSteps = 500

// GET /workflow-runs/{id} (staff)
func (h *handlers) getRun(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	var out runDTO
	if !h.tx(w, r, func(q *dbgen.Queries, _ auth.Principal) error {
		v, err := q.GetExecutionView(r.Context(), id)
		if err != nil {
			return err
		}
		out = toRun(v.WorkflowExecution, v.Reference)
		out.Graph, out.Start = graphOf(v.WorkflowExecution.Definition)
		var wf apps.Workflow
		if json.Unmarshal(v.WorkflowExecution.Definition, &wf) == nil {
			out.Definition = &runDefinition{Start: wf.Start, Steps: wf.Steps, Layout: wf.Layout}
			if out.Definition.Layout == nil {
				out.Definition.Layout = map[string]apps.Point{}
			}
		}
		_ = json.Unmarshal(v.WorkflowExecution.Vars, &out.Vars)
		steps, err := q.ListLastSteps(r.Context(), dbgen.ListLastStepsParams{ExecutionID: id, Limit: maxRunSteps})
		if err != nil {
			return err
		}
		slices.Reverse(steps)
		out.Steps = make([]stepDTO, 0, len(steps))
		for _, s := range steps {
			out.Steps = append(out.Steps, stepDTO{Seq: s.Seq, StepID: s.StepID, Type: s.Type, Outcome: s.Outcome, Detail: s.Detail, Error: s.Error, DurationMs: s.DurationMs, At: s.CreatedAt.Time})
		}
		if p := v.WorkflowExecution.ParentID; p.Valid {
			out.ParentID = &p.UUID
		}
		children, err := q.ListRunChildren(r.Context(), uuid.NullUUID{UUID: id, Valid: true})
		for _, c := range children {
			out.Children = append(out.Children, childRunDTO{ID: c.ID, Workflow: c.Workflow, Status: c.Status, Step: c.ParentStep.String, Index: c.ParentIndex.Int32})
		}
		return err
	}) {
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// maxStartVars is the most the variables a run is started with may come to, as JSON.
const maxStartVars = 64 << 10

// POST /workflow-runs (workflows:run) with {"workflow": "app/name", "ticket": "<id or reference>", "vars": {...}}:
// start a workflow by hand, for you. ticket is the record it runs on (one of the workflow's type), or left out for a
// workflow that works without one (as its schedule or webhook would start it); vars are its variables to begin with
// (an object, at most 64 KB, read as vars.<name>; a webhook's body is vars.payload).
func (h *handlers) startRun(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Workflow string         `json:"workflow"`
		Ticket   string         `json:"ticket"`
		Vars     map[string]any `json:"vars"`
	}
	if !decode(w, r, &req) {
		return
	}
	app, name, ok := strings.Cut(req.Workflow, "/")
	if !ok || app == "" || name == "" {
		writeError(w, http.StatusBadRequest, `"workflow" is required, as "app/name"`)
		return
	}
	if raw, _ := json.Marshal(req.Vars); len(raw) > maxStartVars {
		writeError(w, http.StatusUnprocessableEntity, "vars come to more than 64 KB")
		return
	}
	var out runDTO
	if !h.tx(w, r, func(q *dbgen.Queries, p auth.Principal) error {
		wf := h.apps.Workflow(app, name)
		if wf == nil {
			return notFound()
		}
		var t *records.Ticket
		if req.Ticket != "" {
			row, err := resolveTicket(r.Context(), q, req.Ticket)
			if err != nil {
				return err
			}
			loaded, err := records.Load(r.Context(), q, row.ID)
			if err != nil {
				return err
			}
			t = &loaded
		}
		id, err := h.svc.StartRun(r.Context(), q, actorOf(p), ruleruns.Cause{}, t, wf, req.Vars)
		if err != nil {
			return err
		}
		v, err := q.GetExecutionView(r.Context(), id)
		out = toRun(v.WorkflowExecution, v.Reference)
		return err
	}) {
		return
	}
	w.Header().Set("Location", "/api/v1/workflow-runs/"+out.ID.String())
	writeJSON(w, http.StatusCreated, out)
}

// POST /workflow-runs/{id}/cancel (staff)
func (h *handlers) cancelRun(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	var out runDTO
	if !h.tx(w, r, func(q *dbgen.Queries, _ auth.Principal) error {
		if _, err := q.GetExecution(r.Context(), id); err != nil { // hidden or missing: 404
			return err
		}
		n, err := q.CancelExecution(r.Context(), id)
		if err != nil {
			return err
		}
		if n == 0 {
			return records.Conflict("this run has already finished")
		}
		v, err := q.GetExecutionView(r.Context(), id)
		out = toRun(v.WorkflowExecution, v.Reference)
		return err
	}) {
		return
	}
	writeJSON(w, http.StatusOK, out)
}
