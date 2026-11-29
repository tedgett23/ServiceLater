package settings

import (
	"context"
	"encoding/json"
)

// MCPPrefix names the MCP server's settings (Admin → Platform → MCP, docs/mcp.md).
const MCPPrefix = "mcp."

// MCP is whether AI agents may reach this instance over the Model Context Protocol at /mcp, and what they may do there
// beyond what their keys allow.
type MCP struct {
	// Enabled serves /mcp. Off, it answers 404.
	Enabled bool `json:"enabled"`
	// ReadOnly offers and runs only the tools that change nothing.
	ReadOnly bool `json:"read_only"`
	// PublicComments lets agents post comments the requester sees (and is told about). Off, they write internal
	// notes only, so text an agent read cannot be sent out through a notification.
	PublicComments bool `json:"public_comments"`
}

func (m *MCP) fields() map[string]*bool {
	return map[string]*bool{"enabled": &m.Enabled, "read_only": &m.ReadOnly, "public_comments": &m.PublicComments}
}

// MCPFrom reads the MCP settings; each is off unless stored.
func MCPFrom(stored map[string][]byte) MCP {
	var m MCP
	for name, ptr := range m.fields() {
		if raw, ok := stored[MCPPrefix+name]; ok {
			_ = json.Unmarshal(raw, ptr)
		}
	}
	return m
}

// Rows are the MCP settings as they are stored.
func (m MCP) Rows() map[string][]byte {
	out := map[string][]byte{}
	for name, ptr := range m.fields() {
		out[MCPPrefix+name], _ = json.Marshal(*ptr)
	}
	return out
}

// ReadMCP reads the MCP settings, as the system.
func ReadMCP(ctx context.Context, q SettingsReader) (MCP, error) {
	rows, err := q.GetSystemSettings(ctx, MCPPrefix)
	stored := map[string][]byte{}
	for _, r := range rows {
		stored[r.Name] = r.Value
	}
	return MCPFrom(stored), err
}
