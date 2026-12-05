package store

import (
	"fmt"
	"path"
	"strings"
)

// Upload is a file the user put into a session. The file lives on the
// orchestrator disk and is copied into the container as ~/uploads/<name>.
type Upload struct {
	ID        int64  `json:"id"`
	SessionID int64  `json:"session_id"`
	Name      string `json:"name"` // unique within the session
	Size      int64  `json:"size"`
	Source    string `json:"source"`
	Delivered bool   `json:"delivered"`
	Announced bool   `json:"announced"`
	CreatedAt int64  `json:"created_at"`
}

// SanitizeFileName keeps a safe base name.
func SanitizeFileName(name string) string {
	name = path.Base(strings.ReplaceAll(name, "\\", "/"))
	name = strings.Map(func(r rune) rune {
		if r < 32 || r == '/' || r == 0x7f {
			return -1
		}
		return r
	}, name)
	name = strings.TrimSpace(strings.TrimLeft(name, "."))
	if name == "" || name == "." {
		name = "file"
	}
	if r := []rune(name); len(r) > 120 {
		ext := path.Ext(name)
		name = string(r[:120-len([]rune(ext))]) + ext
	}
	return name
}

// CreateUpload registers an upload, picking a name not used yet in the session
// ("a.png", "a-1.png", ...).
func (s *Store) CreateUpload(u *Upload) error {
	base := SanitizeFileName(u.Name)
	ext := path.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	for i := 0; ; i++ {
		name := base
		if i > 0 {
			name = fmt.Sprintf("%s-%d%s", stem, i, ext)
		}
		var n int
		if err := s.db.QueryRow(`SELECT COUNT(*) FROM uploads WHERE session_id = ? AND name = ?`, u.SessionID, name).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			u.Name = name
			break
		}
	}
	u.CreatedAt = now()
	res, err := s.db.Exec(`INSERT INTO uploads (session_id, name, size, source, created_at) VALUES (?, ?, ?, ?, ?)`,
		u.SessionID, u.Name, u.Size, u.Source, u.CreatedAt)
	if err != nil {
		return err
	}
	u.ID, _ = res.LastInsertId()
	return nil
}

func (s *Store) DeleteUpload(id int64) error {
	_, err := s.db.Exec(`DELETE FROM uploads WHERE id = ?`, id)
	return err
}

func (s *Store) ListUploads(sessionID int64, where string) ([]*Upload, error) {
	q := `SELECT id, session_id, name, size, source, delivered, announced, created_at FROM uploads WHERE session_id = ?`
	if where != "" {
		q += " AND " + where
	}
	rows, err := s.db.Query(q+" ORDER BY id", sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Upload{}
	for rows.Next() {
		var u Upload
		var d, a int
		if err := rows.Scan(&u.ID, &u.SessionID, &u.Name, &u.Size, &u.Source, &d, &a, &u.CreatedAt); err != nil {
			return nil, err
		}
		u.Delivered, u.Announced = d == 1, a == 1
		out = append(out, &u)
	}
	return out, rows.Err()
}

func (s *Store) MarkUploads(ids []int64, column string) error {
	if column != "delivered" && column != "announced" {
		return fmt.Errorf("bad column")
	}
	for _, id := range ids {
		if _, err := s.db.Exec(`UPDATE uploads SET `+column+` = 1 WHERE id = ?`, id); err != nil {
			return err
		}
	}
	return nil
}

// ResetDelivered marks all uploads of a session as not delivered (new container).
func (s *Store) ResetDelivered(sessionID int64) error {
	_, err := s.db.Exec(`UPDATE uploads SET delivered = 0 WHERE session_id = ?`, sessionID)
	return err
}
