package api

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/servicelater/servicelater/backend/internal/auth"
	"github.com/servicelater/servicelater/backend/internal/db/dbgen"
)

// DELETE /tickets/{id} (records:delete:<type>): delete a record for good. Refused with 409 while other records point
// at it (its tasks; the incidents and changes linked to it as a problem); its comments, links, files and clocks go
// with it, its runs are cancelled, and what was deleted is kept (GET /record-deletions).
func (h *handlers) deleteTicket(w http.ResponseWriter, r *http.Request) {
	if !h.tx(w, r, func(q *dbgen.Queries, p auth.Principal) error {
		row, err := loadTicket(r, q)
		if err != nil {
			return err
		}
		return h.svc.Delete(r.Context(), q, actorOf(p), row.ID)
	}) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// recordDeletionDTO is a deleted record: what it was, who deleted it and when.
type recordDeletionDTO struct {
	ID        int64     `json:"id"`
	RecordID  uuid.UUID `json:"record_id"`
	Type      string    `json:"type"`
	Reference string    `json:"reference"`
	Title     string    `json:"title"`
	// Record is the record's row as it was, with its incident, change or request fields under that name.
	Record        json.RawMessage `json:"record"`
	DeletedAt     time.Time       `json:"deleted_at"`
	DeletedBy     *uuid.UUID      `json:"deleted_by"`
	DeletedByName string          `json:"deleted_by_name"`
}

// GET /record-deletions?type=&limit=&offset= (records:delete:<type>): the records deleted, newest first; each is
// listed to those who may delete records of its type.
func (h *handlers) listRecordDeletions(w http.ResponseWriter, r *http.Request) {
	qs := r.URL.Query()
	limit, offset := defaultLimit, 0
	if !intParam(w, qs.Get("limit"), "limit", 1, maxLimit, &limit) || !intParam(w, qs.Get("offset"), "offset", 0, 1<<30, &offset) {
		return
	}
	arg := dbgen.ListRecordDeletionsParams{Limit: int32(limit + 1), Offset: int32(offset)} //nolint:gosec // bounded by intParam
	if t := qs.Get("type"); t != "" {
		arg.Type = pgtype.Text{String: t, Valid: true}
	}
	out := []recordDeletionDTO{}
	more := false
	if !h.tx(w, r, func(q *dbgen.Queries, _ auth.Principal) error {
		rows, err := q.ListRecordDeletions(r.Context(), arg)
		if err != nil {
			return err
		}
		if len(rows) > limit {
			rows, more = rows[:limit], true
		}
		for _, d := range rows {
			x := recordDeletionDTO{ID: d.ID, RecordID: d.TaskID, Type: d.Type, Reference: d.Reference, Title: d.Title, Record: d.Record,
				DeletedAt: d.DeletedAt.Time, DeletedByName: d.DeletedByName}
			if d.DeletedBy.Valid {
				x.DeletedBy = &d.DeletedBy.UUID
			}
			out = append(out, x)
		}
		return nil
	}) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out, "limit": limit, "offset": offset, "has_more": more})
}
