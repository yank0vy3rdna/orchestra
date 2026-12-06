package store

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

// Preview is a temporary public URL for a port of a session container.
type Preview struct {
	ID        int64  `json:"id"`
	SessionID int64  `json:"session_id"`
	Port      int    `json:"port"`
	Name      string `json:"name"`
	Slug      string `json:"slug"` // subdomain label
	Active    bool   `json:"active"`
	CreatedAt int64  `json:"created_at"`
	ExpiresAt int64  `json:"expires_at"`
	URL       string `json:"url,omitempty"` // filled by the API layer
}

const previewCols = `id, session_id, port, name, slug, active, created_at, expires_at`

func scanPreview(r interface{ Scan(...any) error }) (*Preview, error) {
	var p Preview
	var active int
	err := r.Scan(&p.ID, &p.SessionID, &p.Port, &p.Name, &p.Slug, &active, &p.CreatedAt, &p.ExpiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	p.Active = active == 1
	return &p, err
}

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// PublishPreview activates a preview for a session port. Republishing the
// same port reuses its slug (and TLS certificate) and extends the lifetime.
func (s *Store) PublishPreview(sessionID int64, port int, name string, expiresAt int64) (*Preview, error) {
	existing, err := scanPreview(s.db.QueryRow(`SELECT `+previewCols+` FROM previews WHERE session_id = ? AND port = ?`, sessionID, port))
	switch {
	case err == nil:
		if name == "" {
			name = existing.Name
		}
		if _, err := s.db.Exec(`UPDATE previews SET active = 1, name = ?, expires_at = ? WHERE id = ?`, name, expiresAt, existing.ID); err != nil {
			return nil, err
		}
		return s.GetPreview(existing.ID)
	case !errors.Is(err, ErrNotFound):
		return nil, err
	}
	slug := fmt.Sprintf("s%d-%d-%s", sessionID, port, randHex(5))
	res, err := s.db.Exec(`INSERT INTO previews (session_id, port, name, slug, created_at, expires_at) VALUES (?, ?, ?, ?, ?, ?)`,
		sessionID, port, name, slug, now(), expiresAt)
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	return s.GetPreview(id)
}

func (s *Store) GetPreview(id int64) (*Preview, error) {
	return scanPreview(s.db.QueryRow(`SELECT `+previewCols+` FROM previews WHERE id = ?`, id))
}

// ActivePreviewBySlug returns a live (active, not expired) preview.
func (s *Store) ActivePreviewBySlug(slug string) (*Preview, error) {
	return scanPreview(s.db.QueryRow(`SELECT `+previewCols+` FROM previews WHERE slug = ? AND active = 1 AND expires_at > ?`,
		strings.ToLower(slug), now()))
}

func (s *Store) ListPreviews(sessionID int64) ([]*Preview, error) {
	rows, err := s.db.Query(`SELECT `+previewCols+` FROM previews WHERE session_id = ? AND active = 1 AND expires_at > ? ORDER BY port`, sessionID, now())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Preview{}
	for rows.Next() {
		p, err := scanPreview(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) StopPreview(id int64) error {
	_, err := s.db.Exec(`UPDATE previews SET active = 0 WHERE id = ?`, id)
	return err
}

func (s *Store) ExtendPreview(id int64, expiresAt int64) error {
	_, err := s.db.Exec(`UPDATE previews SET expires_at = ? WHERE id = ? AND active = 1`, expiresAt, id)
	return err
}

// StopSessionPreviews deactivates all previews of a session (container stopped).
func (s *Store) StopSessionPreviews(sessionID int64) (int64, error) {
	res, err := s.db.Exec(`UPDATE previews SET active = 0 WHERE session_id = ? AND active = 1`, sessionID)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// ExpirePreviews deactivates expired previews and returns them.
func (s *Store) ExpirePreviews() ([]*Preview, error) {
	rows, err := s.db.Query(`SELECT `+previewCols+` FROM previews WHERE active = 1 AND expires_at <= ?`, now())
	if err != nil {
		return nil, err
	}
	var out []*Preview
	for rows.Next() {
		p, err := scanPreview(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, p)
	}
	rows.Close()
	for _, p := range out {
		_ = s.StopPreview(p.ID)
	}
	return out, nil
}

// ---- agent token: lets the agent inside the container call the orchestra API

func (s *Store) AgentToken(sessionID int64) (string, error) {
	var tok string
	if err := s.db.QueryRow(`SELECT agent_token FROM sessions WHERE id = ?`, sessionID).Scan(&tok); err != nil {
		return "", err
	}
	if tok != "" {
		return tok, nil
	}
	tok = randHex(24)
	_, err := s.db.Exec(`UPDATE sessions SET agent_token = ? WHERE id = ?`, tok, sessionID)
	return tok, err
}

func (s *Store) SessionByAgentToken(tok string) (*Session, error) {
	if len(tok) < 32 {
		return nil, ErrNotFound
	}
	return scanSession(s.db.QueryRow(sessionSelect+` WHERE s.agent_token = ?`, tok))
}

// ---- images the agent sends to the user (screenshots)

type Image struct {
	ID        int64  `json:"id"`
	SessionID int64  `json:"session_id"`
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	CreatedAt int64  `json:"created_at"`
}

func (s *Store) CreateImage(img *Image) error {
	img.CreatedAt = now()
	res, err := s.db.Exec(`INSERT INTO images (session_id, name, size, created_at) VALUES (?, ?, ?, ?)`, img.SessionID, img.Name, img.Size, img.CreatedAt)
	if err != nil {
		return err
	}
	img.ID, _ = res.LastInsertId()
	return nil
}

func (s *Store) GetImage(id int64) (*Image, error) {
	var img Image
	err := s.db.QueryRow(`SELECT id, session_id, name, size, created_at FROM images WHERE id = ?`, id).
		Scan(&img.ID, &img.SessionID, &img.Name, &img.Size, &img.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &img, err
}
