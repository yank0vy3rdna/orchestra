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
	KeyID       int64  `json:"key_id"`
	KeyName     string `json:"key_name"`
	PrivateKey  string `json:"-"` // from the referenced SSH key
	Description string `json:"description"`
	CreatedAt   int64  `json:"created_at"`
	UpdatedAt   int64  `json:"updated_at"`
}

const serverSelect = `SELECT s.id, s.name, s.host, s.port, s.username, COALESCE(s.key_id, 0), COALESCE(k.name, ''),
	COALESCE(k.private_key_enc, ''), s.description, s.created_at, s.updated_at
	FROM servers s LEFT JOIN ssh_keys k ON k.id = s.key_id`

func (s *Store) scanServer(r interface{ Scan(...any) error }) (*Server, error) {
	var sv Server
	var key string
	err := r.Scan(&sv.ID, &sv.Name, &sv.Host, &sv.Port, &sv.Username, &sv.KeyID, &sv.KeyName, &key, &sv.Description, &sv.CreatedAt, &sv.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	sv.PrivateKey = s.dec(key)
	return &sv, nil
}

func (s *Store) ListServers() ([]*Server, error) {
	return s.queryServers(serverSelect + ` ORDER BY s.name COLLATE NOCASE`)
}

// ProjectServers returns servers attached to a project.
func (s *Store) ProjectServers(projectID int64) ([]*Server, error) {
	return s.queryServers(serverSelect+` JOIN project_servers ps ON ps.server_id = s.id WHERE ps.project_id = ? ORDER BY s.name`, projectID)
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
	return s.scanServer(s.db.QueryRow(serverSelect+` WHERE s.id = ?`, id))
}

func nullID(id int64) any {
	if id == 0 {
		return nil
	}
	return id
}

func (s *Store) SaveServer(sv *Server) error {
	ts := now()
	if sv.Port == 0 {
		sv.Port = 22
	}
	if sv.ID == 0 {
		res, err := s.db.Exec(`INSERT INTO servers (name, host, port, username, key_id, description, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, sv.Name, sv.Host, sv.Port, sv.Username, nullID(sv.KeyID), sv.Description, ts, ts)
		if err != nil {
			return err
		}
		sv.ID, _ = res.LastInsertId()
		sv.CreatedAt = ts
	} else {
		res, err := s.db.Exec(`UPDATE servers SET name=?, host=?, port=?, username=?, key_id=?, description=?, updated_at=? WHERE id=?`,
			sv.Name, sv.Host, sv.Port, sv.Username, nullID(sv.KeyID), sv.Description, ts, sv.ID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
	}
	sv.UpdatedAt = ts
	return nil
}

func (s *Store) DeleteServer(id int64) error {
	_, err := s.db.Exec(`DELETE FROM servers WHERE id = ?`, id)
	return err
}
