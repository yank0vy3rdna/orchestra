package store

import (
	"database/sql"
	"encoding/json"
	"errors"
)

// Session statuses.
const (
	StatusProvisioning = "provisioning" // container + clone being prepared
	StatusReady        = "ready"        // idle, waiting for a prompt
	StatusWorking      = "working"      // agent is executing a turn
	StatusFailed       = "failed"       // provisioning failed
)

// Container states.
const (
	ContainerNone    = "none"
	ContainerRunning = "running"
	ContainerStopped = "stopped"
)

type Session struct {
	ID              int64   `json:"id"`
	ProjectID       int64   `json:"project_id"`
	ProjectName     string  `json:"project_name"`
	Title           string  `json:"title"`
	Status          string  `json:"status"`
	Error           string  `json:"error"`
	ContainerID     string  `json:"-"`
	ContainerState  string  `json:"container_state"`
	ClaudeSessionID string  `json:"claude_session_id"`
	TGThreadID      int64   `json:"tg_thread_id"`
	PRURL           string  `json:"pr_url"`
	Model           string  `json:"model"`
	Effort          string  `json:"effort"`
	WaitUntil       int64   `json:"wait_until"`  // unix ms; >now while waiting for a retry or a limit reset
	WaitReason      string  `json:"wait_reason"` // limit | retry
	TotalCostUSD    float64 `json:"total_cost_usd"`
	QueuedPrompts   int     `json:"queued_prompts"`
	CreatedAt       int64   `json:"created_at"`
	UpdatedAt       int64   `json:"updated_at"`
	LastActivityAt  int64   `json:"last_activity_at"`
}

const sessionSelect = `SELECT s.id, s.project_id, p.name, s.title, s.status, s.error, s.container_id, s.container_state,
	s.claude_session_id, s.tg_thread_id, s.pr_url, s.model, s.effort, s.wait_until, s.wait_reason, s.total_cost_usd, s.created_at, s.updated_at, s.last_activity_at,
	(SELECT COUNT(*) FROM prompts q WHERE q.session_id = s.id AND q.status = 'queued')
	FROM sessions s JOIN projects p ON p.id = s.project_id`

func scanSession(r interface{ Scan(...any) error }) (*Session, error) {
	var x Session
	err := r.Scan(&x.ID, &x.ProjectID, &x.ProjectName, &x.Title, &x.Status, &x.Error, &x.ContainerID, &x.ContainerState,
		&x.ClaudeSessionID, &x.TGThreadID, &x.PRURL, &x.Model, &x.Effort, &x.WaitUntil, &x.WaitReason, &x.TotalCostUSD, &x.CreatedAt, &x.UpdatedAt, &x.LastActivityAt, &x.QueuedPrompts)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &x, err
}

func (s *Store) querySessions(where string, args ...any) ([]*Session, error) {
	rows, err := s.db.Query(sessionSelect+" "+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Session{}
	for rows.Next() {
		x, err := scanSession(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

func (s *Store) ListSessions(projectID int64) ([]*Session, error) {
	if projectID > 0 {
		return s.querySessions(`WHERE s.project_id = ? ORDER BY s.last_activity_at DESC`, projectID)
	}
	return s.querySessions(`ORDER BY s.last_activity_at DESC`)
}

func (s *Store) SessionsWithContainer() ([]*Session, error) {
	return s.querySessions(`WHERE s.container_state = 'running' ORDER BY s.last_activity_at ASC`)
}

func (s *Store) GetSession(id int64) (*Session, error) {
	return scanSession(s.db.QueryRow(sessionSelect+` WHERE s.id = ?`, id))
}

func (s *Store) SessionByThread(threadID int64) (*Session, error) {
	return scanSession(s.db.QueryRow(sessionSelect+` WHERE s.tg_thread_id = ?`, threadID))
}

func (s *Store) CreateSession(x *Session) error {
	ts := now()
	res, err := s.db.Exec(`INSERT INTO sessions (project_id, title, status, created_at, updated_at, last_activity_at) VALUES (?, ?, ?, ?, ?, ?)`,
		x.ProjectID, x.Title, x.Status, ts, ts, ts)
	if err != nil {
		return err
	}
	x.ID, _ = res.LastInsertId()
	x.CreatedAt, x.UpdatedAt, x.LastActivityAt = ts, ts, ts
	x.ContainerState = ContainerNone
	return nil
}

// UpdateSession sets arbitrary whitelisted columns.
func (s *Store) UpdateSession(id int64, fields map[string]any) error {
	allowed := map[string]bool{"title": true, "status": true, "error": true, "container_id": true, "container_state": true,
		"claude_session_id": true, "tg_thread_id": true, "pr_url": true, "last_activity_at": true, "model": true, "effort": true, "wait_until": true, "wait_reason": true}
	q := "UPDATE sessions SET updated_at = ?"
	args := []any{now()}
	for k, v := range fields {
		if !allowed[k] {
			return errors.New("field not allowed: " + k)
		}
		q += ", " + k + " = ?"
		args = append(args, v)
	}
	q += " WHERE id = ?"
	args = append(args, id)
	_, err := s.db.Exec(q, args...)
	return err
}

func (s *Store) TouchSession(id int64) error {
	_, err := s.db.Exec(`UPDATE sessions SET last_activity_at = ? WHERE id = ?`, now(), id)
	return err
}

func (s *Store) AddSessionCost(id int64, cost float64) error {
	_, err := s.db.Exec(`UPDATE sessions SET total_cost_usd = total_cost_usd + ? WHERE id = ?`, cost, id)
	return err
}

func (s *Store) DeleteSession(id int64) error {
	_, err := s.db.Exec(`DELETE FROM sessions WHERE id = ?`, id)
	return err
}

// ---- events ----

type Event struct {
	ID        int64           `json:"id"`
	SessionID int64           `json:"session_id"`
	Kind      string          `json:"kind"`
	Payload   json.RawMessage `json:"payload"`
	CreatedAt int64           `json:"created_at"`
}

func (s *Store) AddEvent(sessionID int64, kind string, payload any) (*Event, error) {
	var raw []byte
	switch p := payload.(type) {
	case json.RawMessage:
		raw = p
	case []byte:
		raw = p
	default:
		var err error
		if raw, err = json.Marshal(p); err != nil {
			return nil, err
		}
	}
	ts := now()
	res, err := s.db.Exec(`INSERT INTO events (session_id, kind, payload, created_at) VALUES (?, ?, ?, ?)`, sessionID, kind, string(raw), ts)
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	return &Event{ID: id, SessionID: sessionID, Kind: kind, Payload: raw, CreatedAt: ts}, nil
}

// ListEvents returns events with id > after (oldest first), at most limit.
func (s *Store) ListEvents(sessionID, after int64, limit int) ([]*Event, error) {
	rows, err := s.db.Query(`SELECT id, session_id, kind, payload, created_at FROM events WHERE session_id = ? AND id > ? ORDER BY id LIMIT ?`,
		sessionID, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Event{}
	for rows.Next() {
		var e Event
		var p string
		if err := rows.Scan(&e.ID, &e.SessionID, &e.Kind, &p, &e.CreatedAt); err != nil {
			return nil, err
		}
		e.Payload = json.RawMessage(p)
		out = append(out, &e)
	}
	return out, rows.Err()
}

// ---- prompts queue ----

const (
	PromptQueued  = "queued"
	PromptRunning = "running"
	PromptDone    = "done"
	PromptFailed  = "failed"
)

type Prompt struct {
	ID         int64  `json:"id"`
	SessionID  int64  `json:"session_id"`
	Text       string `json:"text"`
	Source     string `json:"source"` // web | telegram
	Status     string `json:"status"`
	CreatedAt  int64  `json:"created_at"`
	FinishedAt int64  `json:"finished_at"`
	Attempts   int    `json:"attempts"`
	Resume     bool   `json:"resume"`  // continue the interrupted conversation instead of re-sending the text
	Started    bool   `json:"started"` // Claude accepted the prompt (it is in the transcript)
}

func (s *Store) EnqueuePrompt(p *Prompt) error {
	p.CreatedAt = now()
	p.Status = PromptQueued
	res, err := s.db.Exec(`INSERT INTO prompts (session_id, text, source, status, created_at) VALUES (?, ?, ?, ?, ?)`,
		p.SessionID, p.Text, p.Source, p.Status, p.CreatedAt)
	if err != nil {
		return err
	}
	p.ID, _ = res.LastInsertId()
	return nil
}

// NextQueuedPrompts returns the oldest queued prompt for every session that
// has no running prompt and is ready.
func (s *Store) NextQueuedPrompts() ([]*Prompt, error) {
	rows, err := s.db.Query(`SELECT q.id, q.session_id, q.text, q.source, q.status, q.created_at, q.attempts, q.resume, q.started FROM prompts q
		JOIN sessions s ON s.id = q.session_id
		WHERE q.status = 'queued' AND s.status = 'ready' AND q.not_before <= ?
		AND q.id = (SELECT MIN(id) FROM prompts q2 WHERE q2.session_id = q.session_id AND q2.status = 'queued')
		AND NOT EXISTS (SELECT 1 FROM prompts r WHERE r.session_id = q.session_id AND r.status = 'running')
		ORDER BY q.id`, now())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Prompt{}
	for rows.Next() {
		var p Prompt
		var resume, started int
		if err := rows.Scan(&p.ID, &p.SessionID, &p.Text, &p.Source, &p.Status, &p.CreatedAt, &p.Attempts, &resume, &started); err != nil {
			return nil, err
		}
		p.Resume, p.Started = resume == 1, started == 1
		out = append(out, &p)
	}
	return out, rows.Err()
}

func (s *Store) SetPromptStatus(id int64, status string) error {
	fin := int64(0)
	if status == PromptDone || status == PromptFailed {
		fin = now()
	}
	_, err := s.db.Exec(`UPDATE prompts SET status = ?, finished_at = ? WHERE id = ?`, status, fin, id)
	return err
}

func (s *Store) ClearQueue(sessionID int64) (int64, error) {
	res, err := s.db.Exec(`UPDATE prompts SET status = 'failed', finished_at = ? WHERE session_id = ? AND status = 'queued'`, now(), sessionID)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// MarkPromptStarted records that Claude accepted the prompt.
func (s *Store) MarkPromptStarted(id int64) error {
	_, err := s.db.Exec(`UPDATE prompts SET started = 1 WHERE id = ?`, id)
	return err
}

// RequeuePrompt puts an interrupted prompt back in the queue to run at
// notBefore (unix ms); resume=true continues the conversation.
func (s *Store) RequeuePrompt(id int64, notBefore int64, resume, countAttempt bool) error {
	inc := 0
	if countAttempt {
		inc = 1
	}
	_, err := s.db.Exec(`UPDATE prompts SET status = 'queued', not_before = ?, resume = ?, attempts = attempts + ? WHERE id = ?`,
		notBefore, b2i(resume), inc, id)
	return err
}

// Interrupted describes a prompt that was running when Orchestra stopped.
type Interrupted struct {
	PromptID  int64
	SessionID int64
}

// RecoverAfterRestart requeues prompts that were running when Orchestra
// stopped (they continue the conversation) and resets session statuses.
func (s *Store) RecoverAfterRestart() ([]Interrupted, error) {
	rows, err := s.db.Query(`SELECT id, session_id FROM prompts WHERE status = 'running'`)
	if err != nil {
		return nil, err
	}
	var out []Interrupted
	for rows.Next() {
		var it Interrupted
		if err := rows.Scan(&it.PromptID, &it.SessionID); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, it)
	}
	rows.Close()
	if _, err := s.db.Exec(`UPDATE prompts SET status = 'queued', resume = started WHERE status = 'running'`); err != nil {
		return nil, err
	}
	_, err = s.db.Exec(`UPDATE sessions SET status = 'ready' WHERE status = 'working'`)
	return out, err
}
