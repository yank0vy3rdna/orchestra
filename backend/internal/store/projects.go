package store

import (
	"database/sql"
	"errors"
)

type Project struct {
	ID            int64   `json:"id"`
	Name          string  `json:"name"`
	Description   string  `json:"description"`
	RepoURL       string  `json:"repo_url"`
	DefaultBranch string  `json:"default_branch"`
	SetupScript   string  `json:"setup_script"`
	Instructions  string  `json:"instructions"`
	DockerEnabled bool    `json:"docker_enabled"`
	Model         string  `json:"model"`
	Effort        string  `json:"effort"`
	ServerIDs     []int64 `json:"server_ids"`
	MCPIDs        []int64 `json:"mcp_ids"`
	SecretIDs     []int64 `json:"secret_ids"`
	CreatedAt     int64   `json:"created_at"`
	UpdatedAt     int64   `json:"updated_at"`
}

const projectCols = `id, name, description, repo_url, default_branch, setup_script, instructions, docker_enabled, model, effort, created_at, updated_at`

func scanProject(r interface{ Scan(...any) error }) (*Project, error) {
	var p Project
	var docker int
	err := r.Scan(&p.ID, &p.Name, &p.Description, &p.RepoURL, &p.DefaultBranch, &p.SetupScript, &p.Instructions, &docker, &p.Model, &p.Effort, &p.CreatedAt, &p.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	p.DockerEnabled = docker == 1
	return &p, nil
}

func (s *Store) ListProjects() ([]*Project, error) {
	rows, err := s.db.Query(`SELECT ` + projectCols + ` FROM projects ORDER BY name COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	var out []*Project
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, p)
	}
	rows.Close()
	for _, p := range out {
		if err := s.loadProjectLinks(p); err != nil {
			return nil, err
		}
	}
	return out, rows.Err()
}

func (s *Store) GetProject(id int64) (*Project, error) {
	p, err := scanProject(s.db.QueryRow(`SELECT `+projectCols+` FROM projects WHERE id = ?`, id))
	if err != nil {
		return nil, err
	}
	return p, s.loadProjectLinks(p)
}

func (s *Store) loadProjectLinks(p *Project) error {
	var err error
	if p.ServerIDs, err = s.ids(`SELECT server_id FROM project_servers WHERE project_id = ? ORDER BY server_id`, p.ID); err != nil {
		return err
	}
	if p.MCPIDs, err = s.ids(`SELECT mcp_id FROM project_mcp WHERE project_id = ? ORDER BY mcp_id`, p.ID); err != nil {
		return err
	}
	p.SecretIDs, err = s.ids(`SELECT secret_id FROM project_secrets WHERE project_id = ? ORDER BY secret_id`, p.ID)
	return err
}

func (s *Store) ids(q string, args ...any) ([]int64, error) {
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

func (s *Store) SaveProject(p *Project) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	ts := now()
	if p.ID == 0 {
		res, err := tx.Exec(`INSERT INTO projects (name, description, repo_url, default_branch, setup_script, instructions, docker_enabled, model, effort, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			p.Name, p.Description, p.RepoURL, p.DefaultBranch, p.SetupScript, p.Instructions, b2i(p.DockerEnabled), p.Model, p.Effort, ts, ts)
		if err != nil {
			return err
		}
		p.ID, _ = res.LastInsertId()
		p.CreatedAt = ts
	} else {
		res, err := tx.Exec(`UPDATE projects SET name=?, description=?, repo_url=?, default_branch=?, setup_script=?, instructions=?, docker_enabled=?, model=?, effort=?, updated_at=? WHERE id=?`,
			p.Name, p.Description, p.RepoURL, p.DefaultBranch, p.SetupScript, p.Instructions, b2i(p.DockerEnabled), p.Model, p.Effort, ts, p.ID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
	}
	p.UpdatedAt = ts
	if _, err := tx.Exec(`DELETE FROM project_servers WHERE project_id = ?`, p.ID); err != nil {
		return err
	}
	for _, sid := range p.ServerIDs {
		if _, err := tx.Exec(`INSERT OR IGNORE INTO project_servers (project_id, server_id) VALUES (?, ?)`, p.ID, sid); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`DELETE FROM project_mcp WHERE project_id = ?`, p.ID); err != nil {
		return err
	}
	for _, mid := range p.MCPIDs {
		if _, err := tx.Exec(`INSERT OR IGNORE INTO project_mcp (project_id, mcp_id) VALUES (?, ?)`, p.ID, mid); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`DELETE FROM project_secrets WHERE project_id = ?`, p.ID); err != nil {
		return err
	}
	for _, sid := range p.SecretIDs {
		if _, err := tx.Exec(`INSERT OR IGNORE INTO project_secrets (project_id, secret_id) VALUES (?, ?)`, p.ID, sid); err != nil {
			return err
		}
	}
	if p.SecretIDs == nil {
		p.SecretIDs = []int64{}
	}
	if p.ServerIDs == nil {
		p.ServerIDs = []int64{}
	}
	if p.MCPIDs == nil {
		p.MCPIDs = []int64{}
	}
	return tx.Commit()
}

func (s *Store) DeleteProject(id int64) error {
	_, err := s.db.Exec(`DELETE FROM projects WHERE id = ?`, id)
	return err
}
