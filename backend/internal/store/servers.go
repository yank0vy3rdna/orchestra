package store

import (
	"database/sql"
	"errors"
)

type Server struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Host        string `json:"host"`
	Port        int    `json:"port"`
	Username    string `json:"username"`
	PrivateKey  string `json:"-"`
	HasKey      bool   `json:"has_key"`
	Description string `json:"description"`
	CreatedAt   int64  `json:"created_at"`
	UpdatedAt   int64  `json:"updated_at"`
}

const serverCols = `id, name, host, port, username, private_key_enc, description, created_at, updated_at`

func (s *Store) scanServer(r interface{ Scan(...any) error }) (*Server, error) {
	var sv Server
	var key string
	err := r.Scan(&sv.ID, &sv.Name, &sv.Host, &sv.Port, &sv.Username, &key, &sv.Description, &sv.CreatedAt, &sv.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	sv.PrivateKey = s.dec(key)
	sv.HasKey = sv.PrivateKey != ""
	return &sv, nil
}

func (s *Store) ListServers() ([]*Server, error) {
	return s.queryServers(`SELECT ` + serverCols + ` FROM servers ORDER BY name COLLATE NOCASE`)
}

// ProjectServers returns servers attached to a project.
func (s *Store) ProjectServers(projectID int64) ([]*Server, error) {
	return s.queryServers(`SELECT `+prefixed("s.", serverCols)+` FROM servers s
		JOIN project_servers ps ON ps.server_id = s.id WHERE ps.project_id = ? ORDER BY s.name`, projectID)
}

func (s *Store) queryServers(q string, args ...any) ([]*Server, error) {
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Server{}
	for rows.Next() {
		sv, err := s.scanServer(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sv)
	}
	return out, rows.Err()
}

func (s *Store) GetServer(id int64) (*Server, error) {
	return s.scanServer(s.db.QueryRow(`SELECT `+serverCols+` FROM servers WHERE id = ?`, id))
}

// SaveServer creates or updates a server. On update an empty PrivateKey keeps
// the stored key.
func (s *Store) SaveServer(sv *Server) error {
	ts := now()
	if sv.Port == 0 {
		sv.Port = 22
	}
	if sv.ID == 0 {
		key, err := s.enc(sv.PrivateKey)
		if err != nil {
			return err
		}
		res, err := s.db.Exec(`INSERT INTO servers (name, host, port, username, private_key_enc, description, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, sv.Name, sv.Host, sv.Port, sv.Username, key, sv.Description, ts, ts)
		if err != nil {
			return err
		}
		sv.ID, _ = res.LastInsertId()
		sv.CreatedAt = ts
	} else {
		res, err := s.db.Exec(`UPDATE servers SET name=?, host=?, port=?, username=?, description=?, updated_at=? WHERE id=?`,
			sv.Name, sv.Host, sv.Port, sv.Username, sv.Description, ts, sv.ID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		if sv.PrivateKey != "" {
			key, err := s.enc(sv.PrivateKey)
			if err != nil {
				return err
			}
			if _, err := s.db.Exec(`UPDATE servers SET private_key_enc=? WHERE id=?`, key, sv.ID); err != nil {
				return err
			}
		}
	}
	sv.UpdatedAt = ts
	return nil
}

func (s *Store) DeleteServer(id int64) error {
	_, err := s.db.Exec(`DELETE FROM servers WHERE id = ?`, id)
	return err
}

func prefixed(p, cols string) string {
	out := ""
	start := 0
	for i := 0; i <= len(cols); i++ {
		if i == len(cols) || cols[i] == ',' {
			col := cols[start:i]
			for len(col) > 0 && col[0] == ' ' {
				col = col[1:]
			}
			if out != "" {
				out += ", "
			}
			out += p + col
			start = i + 1
		}
	}
	return out
}
