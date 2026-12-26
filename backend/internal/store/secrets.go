package store

import (
	"database/sql"
	"errors"
)

// Secret is a named value (API key, token…) that can be linked to projects.
// Sessions of a linked project get it as a file; the value is never returned
// by the API.
type Secret struct {
	ID          int64    `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Value       string   `json:"-"`
	ProjectIDs  []int64  `json:"project_ids"`
	UsedBy      []string `json:"used_by"` // project names
	CreatedAt   int64    `json:"created_at"`
	UpdatedAt   int64    `json:"updated_at"`
}

const secretCols = `id, name, description, value_enc, created_at, updated_at`

func (s *Store) scanSecret(r interface{ Scan(...any) error }) (*Secret, error) {
	var x Secret
	var enc string
	err := r.Scan(&x.ID, &x.Name, &x.Description, &enc, &x.CreatedAt, &x.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	x.Value = s.dec(enc)
	x.ProjectIDs, x.UsedBy = []int64{}, []string{}
	return &x, nil
}

func (s *Store) querySecrets(q string, args ...any) ([]*Secret, error) {
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Secret{}
	for rows.Next() {
		x, err := s.scanSecret(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// ListSecrets returns all secrets with the projects they are linked to.
func (s *Store) ListSecrets() ([]*Secret, error) {
	list, err := s.querySecrets(`SELECT ` + secretCols + ` FROM secrets ORDER BY name COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	byID := map[int64]*Secret{}
	for _, x := range list {
		byID[x.ID] = x
	}
	rows, err := s.db.Query(`SELECT ps.secret_id, p.id, p.name FROM project_secrets ps JOIN projects p ON p.id = ps.project_id ORDER BY p.name COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var sid, pid int64
		var name string
		if err := rows.Scan(&sid, &pid, &name); err != nil {
			return nil, err
		}
		if x := byID[sid]; x != nil {
			x.ProjectIDs = append(x.ProjectIDs, pid)
			x.UsedBy = append(x.UsedBy, name)
		}
	}
	return list, rows.Err()
}

// ProjectSecrets returns the secrets (with values) linked to a project.
func (s *Store) ProjectSecrets(projectID int64) ([]*Secret, error) {
	return s.querySecrets(`SELECT `+secretCols+` FROM secrets WHERE id IN (SELECT secret_id FROM project_secrets WHERE project_id = ?) ORDER BY name COLLATE NOCASE`, projectID)
}

func (s *Store) GetSecret(id int64) (*Secret, error) {
	x, err := s.scanSecret(s.db.QueryRow(`SELECT `+secretCols+` FROM secrets WHERE id = ?`, id))
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(`SELECT p.id, p.name FROM project_secrets ps JOIN projects p ON p.id = ps.project_id WHERE ps.secret_id = ? ORDER BY p.name COLLATE NOCASE`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var pid int64
		var name string
		if err := rows.Scan(&pid, &name); err != nil {
			return nil, err
		}
		x.ProjectIDs = append(x.ProjectIDs, pid)
		x.UsedBy = append(x.UsedBy, name)
	}
	return x, rows.Err()
}

// SaveSecret creates or updates a secret and replaces its project links.
// On update an empty Value keeps the stored one.
func (s *Store) SaveSecret(x *Secret, projectIDs []int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	ts := now()
	if x.ID == 0 {
		enc, err := s.enc(x.Value)
		if err != nil {
			return err
		}
		res, err := tx.Exec(`INSERT INTO secrets (name, description, value_enc, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
			x.Name, x.Description, enc, ts, ts)
		if err != nil {
			return err
		}
		x.ID, _ = res.LastInsertId()
		x.CreatedAt = ts
	} else {
		var res sql.Result
		if x.Value != "" {
			enc, err := s.enc(x.Value)
			if err != nil {
				return err
			}
			res, err = tx.Exec(`UPDATE secrets SET name=?, description=?, value_enc=?, updated_at=? WHERE id=?`, x.Name, x.Description, enc, ts, x.ID)
			if err != nil {
				return err
			}
		} else {
			res, err = tx.Exec(`UPDATE secrets SET name=?, description=?, updated_at=? WHERE id=?`, x.Name, x.Description, ts, x.ID)
			if err != nil {
				return err
			}
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
	}
	x.UpdatedAt = ts
	if projectIDs != nil {
		if _, err := tx.Exec(`DELETE FROM project_secrets WHERE secret_id = ?`, x.ID); err != nil {
			return err
		}
		for _, pid := range projectIDs {
			if _, err := tx.Exec(`INSERT OR IGNORE INTO project_secrets (project_id, secret_id) VALUES (?, ?)`, pid, x.ID); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

func (s *Store) DeleteSecret(id int64) error {
	_, err := s.db.Exec(`DELETE FROM secrets WHERE id = ?`, id)
	return err
}
