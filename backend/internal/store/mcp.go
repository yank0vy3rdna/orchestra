package store

import (
	"database/sql"
	"encoding/json"
	"errors"
)

type MCPServer struct {
	ID          int64             `json:"id"`
	Name        string            `json:"name"`
	Transport   string            `json:"transport"` // stdio | http | sse
	Command     string            `json:"command"`
	Args        []string          `json:"args"`
	Env         map[string]string `json:"env,omitempty"` // secret: never returned by API
	URL         string            `json:"url"`
	Headers     map[string]string `json:"headers,omitempty"` // secret: never returned by API
	Global      bool              `json:"global"`
	Enabled     bool              `json:"enabled"`
	Description string            `json:"description"`
	CreatedAt   int64             `json:"created_at"`
	UpdatedAt   int64             `json:"updated_at"`
}

const mcpCols = `id, name, transport, command, args_json, env_enc, url, headers_enc, global, enabled, description, created_at, updated_at`

func (s *Store) scanMCP(r interface{ Scan(...any) error }) (*MCPServer, error) {
	var m MCPServer
	var args, env, headers string
	var global, enabled int
	err := r.Scan(&m.ID, &m.Name, &m.Transport, &m.Command, &args, &env, &m.URL, &headers, &global, &enabled, &m.Description, &m.CreatedAt, &m.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	m.Global, m.Enabled = global == 1, enabled == 1
	_ = json.Unmarshal([]byte(args), &m.Args)
	if m.Args == nil {
		m.Args = []string{}
	}
	m.Env = map[string]string{}
	m.Headers = map[string]string{}
	if v := s.dec(env); v != "" {
		_ = json.Unmarshal([]byte(v), &m.Env)
	}
	if v := s.dec(headers); v != "" {
		_ = json.Unmarshal([]byte(v), &m.Headers)
	}
	return &m, nil
}

func (s *Store) ListMCP() ([]*MCPServer, error) {
	return s.queryMCP(`SELECT ` + mcpCols + ` FROM mcp_servers ORDER BY name COLLATE NOCASE`)
}

// ProjectMCP returns enabled MCP servers active for a project: global ones plus
// those explicitly attached.
func (s *Store) ProjectMCP(projectID int64) ([]*MCPServer, error) {
	return s.queryMCP(`SELECT `+mcpCols+` FROM mcp_servers WHERE enabled = 1 AND (global = 1 OR id IN
		(SELECT mcp_id FROM project_mcp WHERE project_id = ?)) ORDER BY name`, projectID)
}

func (s *Store) queryMCP(q string, args ...any) ([]*MCPServer, error) {
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*MCPServer{}
	for rows.Next() {
		m, err := s.scanMCP(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) GetMCP(id int64) (*MCPServer, error) {
	return s.scanMCP(s.db.QueryRow(`SELECT `+mcpCols+` FROM mcp_servers WHERE id = ?`, id))
}

func (s *Store) SaveMCP(m *MCPServer) error {
	args, _ := json.Marshal(nonNil(m.Args))
	envJSON, _ := json.Marshal(m.Env)
	hdrJSON, _ := json.Marshal(m.Headers)
	env, err := s.enc(string(envJSON))
	if err != nil {
		return err
	}
	hdr, err := s.enc(string(hdrJSON))
	if err != nil {
		return err
	}
	ts := now()
	if m.ID == 0 {
		res, err := s.db.Exec(`INSERT INTO mcp_servers (name, transport, command, args_json, env_enc, url, headers_enc, global, enabled, description, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			m.Name, m.Transport, m.Command, string(args), env, m.URL, hdr, b2i(m.Global), b2i(m.Enabled), m.Description, ts, ts)
		if err != nil {
			return err
		}
		m.ID, _ = res.LastInsertId()
		m.CreatedAt = ts
	} else {
		res, err := s.db.Exec(`UPDATE mcp_servers SET name=?, transport=?, command=?, args_json=?, env_enc=?, url=?, headers_enc=?, global=?, enabled=?, description=?, updated_at=? WHERE id=?`,
			m.Name, m.Transport, m.Command, string(args), env, m.URL, hdr, b2i(m.Global), b2i(m.Enabled), m.Description, ts, m.ID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
	}
	m.UpdatedAt = ts
	return nil
}

func (s *Store) DeleteMCP(id int64) error {
	_, err := s.db.Exec(`DELETE FROM mcp_servers WHERE id = ?`, id)
	return err
}

func nonNil(a []string) []string {
	if a == nil {
		return []string{}
	}
	return a
}
