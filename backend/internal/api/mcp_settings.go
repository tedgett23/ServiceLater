package api

import (
	"net/http"

	"github.com/servicelater/servicelater/backend/internal/auth"
	"github.com/servicelater/servicelater/backend/internal/db/dbgen"
	"github.com/servicelater/servicelater/backend/internal/settings"
)

// mcpSettingsDTO is the MCP server's settings, with what it offers.
type mcpSettingsDTO struct {
	settings.MCP
	// Path is where the server answers, on this instance's address.
	Path string `json:"path"`
	// Tools are every tool the server has; a key is offered those its permissions allow.
	Tools []mcpToolDTO `json:"tools"`
}

func (h *handlers) readMCPSettings(r *http.Request, q *dbgen.Queries) (mcpSettingsDTO, error) {
	cfg, err := settings.ReadMCP(r.Context(), q)
	return mcpSettingsDTO{MCP: cfg, Path: "/mcp", Tools: mcpToolList()}, err
}

// GET /settings/mcp (settings:manage): whether AI agents may reach this instance over MCP at /mcp, what they may do
// there, and the tools it has.
func (h *handlers) getMCPSettings(w http.ResponseWriter, r *http.Request) {
	var out mcpSettingsDTO
	if !h.tx(w, r, func(q *dbgen.Queries, _ auth.Principal) error {
		var err error
		out, err = h.readMCPSettings(r, q)
		return err
	}) {
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// PUT /settings/mcp (settings:manage) with {"enabled", "read_only", "public_comments"}: turn the MCP server on or off;
// read_only offers only tools that change nothing; public_comments lets agents write comments the requester sees
// (off: internal notes only).
func (h *handlers) putMCPSettings(w http.ResponseWriter, r *http.Request) {
	var req settings.MCP
	if !decode(w, r, &req) {
		return
	}
	var out mcpSettingsDTO
	if !h.tx(w, r, func(q *dbgen.Queries, _ auth.Principal) error {
		for name, value := range req.Rows() {
			if err := q.UpsertSetting(r.Context(), dbgen.UpsertSettingParams{Name: name, Value: value}); err != nil {
				return err
			}
		}
		var err error
		out, err = h.readMCPSettings(r, q)
		return err
	}) {
		return
	}
	writeJSON(w, http.StatusOK, out)
}
