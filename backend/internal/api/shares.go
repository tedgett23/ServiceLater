package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/servicelater/servicelater/backend/internal/auth"
	"github.com/servicelater/servicelater/backend/internal/authz"
	"github.com/servicelater/servicelater/backend/internal/db/dbgen"
)

// Sharing a record with groups (docs/apps-platform.md §9.9): the members of a group get one record, to read
// (see it, comment publicly) or to work (also change it, move it, be assigned it). Shared by whoever may update
// records of the type; the database enforces the same (task_shares policies, app_task_share in the tasks policies).

// shareDTO is one group a record is shared with.
type shareDTO struct {
	GroupID   uuid.UUID `json:"group_id"`
	GroupName string    `json:"group_name"`
	// Access is read (see it, comment publicly) or work (also change it, move it, be assigned it).
	Access    string    `json:"access" enum:"read,work"`
	CreatedAt time.Time `json:"created_at"`
}

func sharesOf(ctx context.Context, q *dbgen.Queries, id uuid.UUID) ([]shareDTO, error) {
	rows, err := q.ListTaskShares(ctx, id)
	out := make([]shareDTO, len(rows))
	for i, s := range rows {
		out[i] = shareDTO{GroupID: s.GroupID, GroupName: s.GroupName, Access: s.Access, CreatedAt: s.CreatedAt.Time}
	}
	return out, err
}

// GET /tickets/{id}/shares (signed in, for anyone who sees the record): the groups it is shared with.
func (h *handlers) listShares(w http.ResponseWriter, r *http.Request) {
	var out []shareDTO
	if !h.tx(w, r, func(q *dbgen.Queries, _ auth.Principal) error {
		t, err := loadTicket(r, q)
		if err != nil {
			return err
		}
		out, err = sharesOf(r.Context(), q, t.ID)
		return err
	}) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

// PUT /tickets/{id}/shares/{groupId} (records:update for the record's type) with {"access": "read"|"work"}: share the
// record with a group, or change how; the shares now.
func (h *handlers) shareTicket(w http.ResponseWriter, r *http.Request) {
	groupID, ok := urlUUID(w, r, "groupId")
	if !ok {
		return
	}
	var req struct {
		// Access is read (see it, comment publicly) or work (also change it, move it, be assigned it).
		Access string `json:"access" enum:"read,work"`
	}
	if !decode(w, r, &req) {
		return
	}
	if req.Access != "read" && req.Access != "work" {
		writeError(w, http.StatusUnprocessableEntity, "access must be read or work")
		return
	}
	var out []shareDTO
	if !h.tx(w, r, func(q *dbgen.Queries, p auth.Principal) error {
		t, err := loadTicket(r, q)
		if err != nil {
			return err
		}
		if !p.Perms.CanRecord(authz.Update, t.Type) {
			return forbidden(fmt.Sprintf("sharing it needs %s", authz.Record(authz.Update, t.Type)))
		}
		if _, err := q.GetGroup(r.Context(), groupID); errors.Is(err, pgx.ErrNoRows) {
			return invalid("there is no such group")
		} else if err != nil {
			return err
		}
		if err := q.ShareTask(r.Context(), dbgen.ShareTaskParams{TaskID: t.ID, GroupID: groupID, Access: req.Access}); err != nil {
			return err
		}
		out, err = sharesOf(r.Context(), q, t.ID)
		return err
	}) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

// DELETE /tickets/{id}/shares/{groupId} (records:update for the record's type): stop sharing it with a group.
func (h *handlers) unshareTicket(w http.ResponseWriter, r *http.Request) {
	groupID, ok := urlUUID(w, r, "groupId")
	if !ok {
		return
	}
	if !h.tx(w, r, func(q *dbgen.Queries, p auth.Principal) error {
		t, err := loadTicket(r, q)
		if err != nil {
			return err
		}
		if !p.Perms.CanRecord(authz.Update, t.Type) {
			return forbidden(fmt.Sprintf("unsharing it needs %s", authz.Record(authz.Update, t.Type)))
		}
		n, err := q.UnshareTask(r.Context(), dbgen.UnshareTaskParams{TaskID: t.ID, GroupID: groupID})
		if err == nil && n == 0 {
			return notFound()
		}
		return err
	}) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
