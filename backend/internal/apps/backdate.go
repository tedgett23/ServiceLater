package apps

import (
	"fmt"
	"strings"
	"time"

	"github.com/servicelater/servicelater/backend/internal/authz"
)

// Saying when a change happened (docs/apps-platform.md §7.8, "Importing history"): record.create's created_at and
// record.update's and record.transition's at give the time, for an app whose manifest holds records:backdate:<type>.
// The save path (internal/records) checks the time itself; this checks what can be known before the app runs.

// timeProblem checks a literal time: RFC 3339 text. An =expression is checked when the step runs (StepTime).
func timeProblem(field string, v *Value, add func(string, ...any)) {
	if v == nil || v.Expr != "" {
		return
	}
	s, ok := v.Literal.(string)
	if !ok {
		add("%s must be a time in RFC 3339 (2026-03-02T09:00:00Z) or an =expression giving one", field)
		return
	}
	if _, err := time.Parse(time.RFC3339, s); err != nil {
		add("%s: %q is not a time in RFC 3339, such as 2026-03-02T09:00:00Z", field, s)
	}
}

// StepTime reads what a step's at or created_at gave: RFC 3339 text or a timestamp. Empty text or null is no time.
func StepTime(field string, v any) (*time.Time, error) {
	switch t := v.(type) {
	case nil:
		return nil, nil
	case time.Time:
		return &t, nil
	case string:
		if strings.TrimSpace(t) == "" {
			return nil, nil
		}
		at, err := time.Parse(time.RFC3339, strings.TrimSpace(t))
		if err != nil {
			return nil, fmt.Errorf("%s: %q is not a time in RFC 3339, such as 2026-03-02T09:00:00Z", field, t)
		}
		return &at, nil
	}
	return nil, fmt.Errorf("%s must give a time in RFC 3339 text, not %T", field, v)
}

// checkBackdating refuses a workflow step that says when a change happened in an app whose manifest does not hold
// records:backdate for the type it changes. (A script's update(..., at=...) is checked when it runs.)
func checkBackdating(m *Manifest, defs []Definition, p *Problems) {
	var perms authz.Set
	if m != nil {
		perms = authz.Set(m.Permissions)
	}
	for _, d := range defs {
		if d.Workflow == nil {
			continue
		}
		for _, st := range d.Workflow.Steps {
			field, recordType := "at", d.Workflow.RecordType
			switch {
			case st.Type == StepRecordCreate && st.CreatedAt != nil:
				field, recordType = "created_at", st.RecordType
			case (st.Type == StepRecordUpdate || st.Type == StepRecordTransition) && st.At != nil:
			default:
				continue
			}
			if recordType == "" || recordType == "task" {
				recordType = authz.AllTypes
			}
			if !perms.CanRecord(authz.Backdate, recordType) {
				p.add(d.File, "step %s: %s says when a change happened, which needs the %s permission: add it to the app's manifest",
					st.ID, field, authz.Record(authz.Backdate, recordType))
			}
		}
	}
}
