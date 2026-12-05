package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/yank0vy3rdna/orchestra/internal/agent"
	"github.com/yank0vy3rdna/orchestra/internal/store"
)

func (s *Server) handleListSessions(w http.ResponseWriter, r *http.Request) {
	pid, _ := strconv.ParseInt(r.URL.Query().Get("project_id"), 10, 64)
	list, err := s.store.ListSessions(pid)
	if err != nil {
		fail(w, err)
		return
	}
	ok(w, list)
}

func (s *Server) handleCreateSession(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ProjectID int64  `json:"project_id"`
		Title     string `json:"title"`
		Prompt    string `json:"prompt"`
	}
	if err := readJSON(r, &req); err != nil {
		fail(w, err)
		return
	}
	sess, err := s.mgr.CreateSession(req.ProjectID, req.Title, req.Prompt, "web")
	if err != nil {
		fail(w, err)
		return
	}
	ok(w, sess)
}

func (s *Server) sessionFromPath(w http.ResponseWriter, r *http.Request) (*store.Session, bool) {
	id, err := pathID(r)
	if err != nil {
		fail(w, err)
		return nil, false
	}
	sess, err := s.store.GetSession(id)
	if err != nil {
		fail(w, err)
		return nil, false
	}
	return sess, true
}

func (s *Server) handleGetSession(w http.ResponseWriter, r *http.Request) {
	if sess, okk := s.sessionFromPath(w, r); okk {
		ok(w, sess)
	}
}

func (s *Server) handlePatchSession(w http.ResponseWriter, r *http.Request) {
	sess, okk := s.sessionFromPath(w, r)
	if !okk {
		return
	}
	var req struct {
		Title  string  `json:"title"`
		Model  *string `json:"model"`
		Effort *string `json:"effort"`
	}
	if err := readJSON(r, &req); err != nil {
		fail(w, err)
		return
	}
	if t := strings.TrimSpace(req.Title); t != "" {
		_ = s.store.UpdateSession(sess.ID, map[string]any{"title": t})
	}
	if req.Model != nil || req.Effort != nil {
		model, effort := sess.Model, sess.Effort
		if req.Model != nil {
			model = strings.TrimSpace(*req.Model)
		}
		if req.Effort != nil {
			effort = *req.Effort
		}
		if err := validModel(model, effort); err != nil {
			fail(w, err)
			return
		}
		s.mgr.SetModel(sess.ID, model, effort)
	}
	sess, _ = s.store.GetSession(sess.ID)
	s.mgr.Hub().PublishSession(sess)
	ok(w, sess)
}

func (s *Server) handleDeleteSession(w http.ResponseWriter, r *http.Request) {
	sess, okk := s.sessionFromPath(w, r)
	if !okk {
		return
	}
	ctx, cancel := ctxTimeout(r, 2*time.Minute)
	defer cancel()
	if err := s.mgr.DeleteSession(ctx, sess.ID); err != nil {
		fail(w, err)
		return
	}
	ok(w, map[string]bool{"ok": true})
}

func (s *Server) handleListEvents(w http.ResponseWriter, r *http.Request) {
	sess, okk := s.sessionFromPath(w, r)
	if !okk {
		return
	}
	after, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > 5000 {
		limit = 2000
	}
	evs, err := s.store.ListEvents(sess.ID, after, limit)
	if err != nil {
		fail(w, err)
		return
	}
	ok(w, evs)
}

func (s *Server) handlePrompt(w http.ResponseWriter, r *http.Request) {
	sess, okk := s.sessionFromPath(w, r)
	if !okk {
		return
	}
	var req struct {
		Text string `json:"text"`
	}
	if err := readJSON(r, &req); err != nil {
		fail(w, err)
		return
	}
	p, err := s.mgr.Enqueue(sess.ID, req.Text, "web")
	if err != nil {
		fail(w, badRequest("%v", err))
		return
	}
	ok(w, p)
}

func (s *Server) handleInterrupt(w http.ResponseWriter, r *http.Request) {
	if sess, okk := s.sessionFromPath(w, r); okk {
		ok(w, map[string]bool{"interrupted": s.mgr.Interrupt(sess.ID)})
	}
}

func (s *Server) handleClearQueue(w http.ResponseWriter, r *http.Request) {
	if sess, okk := s.sessionFromPath(w, r); okk {
		n, err := s.mgr.ClearQueue(sess.ID)
		if err != nil {
			fail(w, err)
			return
		}
		ok(w, map[string]int64{"cleared": n})
	}
}

func (s *Server) handleContainerStart(w http.ResponseWriter, r *http.Request) {
	sess, okk := s.sessionFromPath(w, r)
	if !okk {
		return
	}
	ctx, cancel := ctxTimeout(r, 2*time.Minute)
	defer cancel()
	if err := s.mgr.StartContainer(ctx, sess.ID); err != nil {
		errJSON(w, 400, err.Error())
		return
	}
	ok(w, map[string]bool{"ok": true})
}

func (s *Server) handleContainerStop(w http.ResponseWriter, r *http.Request) {
	sess, okk := s.sessionFromPath(w, r)
	if !okk {
		return
	}
	ctx, cancel := ctxTimeout(r, time.Minute)
	defer cancel()
	if err := s.mgr.StopContainer(ctx, sess.ID); err != nil {
		errJSON(w, 400, err.Error())
		return
	}
	ok(w, map[string]bool{"ok": true})
}

func (s *Server) handleRetry(w http.ResponseWriter, r *http.Request) {
	if sess, okk := s.sessionFromPath(w, r); okk {
		if err := s.mgr.Retry(sess.ID); err != nil {
			errJSON(w, 400, err.Error())
			return
		}
		ok(w, map[string]bool{"ok": true})
	}
}

// ---------------------------------------------------------------- websockets

func (s *Server) acceptWS(w http.ResponseWriter, r *http.Request) (*websocket.Conn, error) {
	opts := &websocket.AcceptOptions{}
	if s.cfg.DevMode {
		opts.InsecureSkipVerify = true
	}
	c, err := websocket.Accept(w, r, opts)
	if err != nil {
		return nil, err
	}
	c.SetReadLimit(1 << 20)
	return c, nil
}

func wsWriteJSON(ctx context.Context, c *websocket.Conn, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	wctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return c.Write(wctx, websocket.MessageText, b)
}

// handleSessionWS streams session events. Query `after` = last seen event id.
func (s *Server) handleSessionWS(w http.ResponseWriter, r *http.Request) {
	sess, okk := s.sessionFromPath(w, r)
	if !okk {
		return
	}
	c, err := s.acceptWS(w, r)
	if err != nil {
		return
	}
	defer c.CloseNow()
	ctx := c.CloseRead(r.Context())

	sub, unsub := s.mgr.Hub().Subscribe(sess.ID)
	defer unsub()
	gsub, gunsub := s.mgr.Hub().SubscribeSessions()
	defer gunsub()

	last, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
	// backfill anything missed (subscription is already active, so no gap)
	for {
		evs, err := s.store.ListEvents(sess.ID, last, 1000)
		if err != nil {
			return
		}
		for _, e := range evs {
			if err := wsWriteJSON(ctx, c, map[string]any{"type": "event", "event": e}); err != nil {
				return
			}
			last = e.ID
		}
		if len(evs) < 1000 {
			break
		}
	}
	if cur, err := s.store.GetSession(sess.ID); err == nil {
		_ = wsWriteJSON(ctx, c, map[string]any{"type": "session", "session": cur})
	}
	ping := time.NewTicker(30 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case e := <-sub:
			if e.ID <= last {
				continue
			}
			last = e.ID
			if err := wsWriteJSON(ctx, c, map[string]any{"type": "event", "event": e}); err != nil {
				return
			}
		case gs := <-gsub:
			if gs.ID != sess.ID {
				continue
			}
			if err := wsWriteJSON(ctx, c, map[string]any{"type": "session", "session": gs}); err != nil {
				return
			}
		case <-ping.C:
			pctx, cancel := context.WithTimeout(ctx, 10*time.Second)
			err := c.Ping(pctx)
			cancel()
			if err != nil {
				return
			}
		}
	}
}

// handleGlobalWS pushes session list changes.
func (s *Server) handleGlobalWS(w http.ResponseWriter, r *http.Request) {
	c, err := s.acceptWS(w, r)
	if err != nil {
		return
	}
	defer c.CloseNow()
	ctx := c.CloseRead(r.Context())
	sub, unsub := s.mgr.Hub().SubscribeSessions()
	defer unsub()
	ping := time.NewTicker(30 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case sess := <-sub:
			if err := wsWriteJSON(ctx, c, map[string]any{"type": "session", "session": sess}); err != nil {
				return
			}
		case <-ping.C:
			pctx, cancel := context.WithTimeout(ctx, 10*time.Second)
			err := c.Ping(pctx)
			cancel()
			if err != nil {
				return
			}
		}
	}
}

// handleTerminalWS bridges xterm.js with an interactive shell in the container.
// Client → server: text frames with JSON {"type":"input","data":"..."} or
// {"type":"resize","rows":N,"cols":N}. Server → client: binary terminal output.
func (s *Server) handleTerminalWS(w http.ResponseWriter, r *http.Request) {
	sess, okk := s.sessionFromPath(w, r)
	if !okk {
		return
	}
	rows, _ := strconv.Atoi(r.URL.Query().Get("rows"))
	cols, _ := strconv.Atoi(r.URL.Query().Get("cols"))
	if rows <= 0 {
		rows = 30
	}
	if cols <= 0 {
		cols = 120
	}
	c, err := s.acceptWS(w, r)
	if err != nil {
		return
	}
	defer c.CloseNow()
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	_ = c.Write(ctx, websocket.MessageBinary, []byte("\x1b[2mConnecting to session container…\x1b[0m\r\n"))
	octx, ocancel := context.WithTimeout(ctx, 3*time.Minute)
	tty, done, err := s.mgr.OpenTerminal(octx, sess.ID, uint(rows), uint(cols))
	ocancel()
	if err != nil {
		_ = c.Write(ctx, websocket.MessageBinary, []byte("\r\n\x1b[31m"+err.Error()+"\x1b[0m\r\n"))
		c.Close(websocket.StatusNormalClosure, "")
		return
	}
	defer done()
	defer tty.Conn.Close()

	go func() {
		defer cancel()
		buf := make([]byte, 32*1024)
		for {
			n, err := tty.Reader.Read(buf)
			if n > 0 {
				if werr := c.Write(ctx, websocket.MessageBinary, buf[:n]); werr != nil {
					return
				}
			}
			if err != nil {
				if err != io.EOF {
					s.log.Debug("terminal read", "err", err)
				}
				_ = c.Write(ctx, websocket.MessageBinary, []byte("\r\n\x1b[2m[process exited]\x1b[0m\r\n"))
				c.Close(websocket.StatusNormalClosure, "exited")
				return
			}
		}
	}()

	for {
		_, data, err := c.Read(ctx)
		if err != nil {
			return
		}
		var msg struct {
			Type string `json:"type"`
			Data string `json:"data"`
			Rows uint   `json:"rows"`
			Cols uint   `json:"cols"`
		}
		if json.Unmarshal(data, &msg) != nil {
			continue
		}
		switch msg.Type {
		case "input":
			if _, err := tty.Conn.Write([]byte(msg.Data)); err != nil {
				return
			}
		case "resize":
			if msg.Rows > 0 && msg.Cols > 0 {
				_ = tty.Resize(ctx, msg.Rows, msg.Cols)
			}
		}
	}
}

const maxUploadBytes = 100 << 20

// handleUpload accepts multipart files (field "file", repeatable), streaming
// each one to disk.
func (s *Server) handleUpload(w http.ResponseWriter, r *http.Request) {
	sess, okk := s.sessionFromPath(w, r)
	if !okk {
		return
	}
	mr, err := r.MultipartReader()
	if err != nil {
		fail(w, badRequest("expected multipart/form-data"))
		return
	}
	out := []*store.Upload{}
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			fail(w, badRequest("read upload: %v", err))
			return
		}
		if part.FormName() != "file" || part.FileName() == "" {
			part.Close()
			continue
		}
		u, err := s.mgr.AddUpload(sess.ID, part.FileName(), "web", part, maxUploadBytes)
		part.Close()
		if errors.Is(err, agent.ErrTooLarge) {
			errJSON(w, 413, "file_too_large")
			return
		}
		if err != nil {
			fail(w, err)
			return
		}
		out = append(out, u)
	}
	ok(w, out)
}

func (s *Server) handleListUploads(w http.ResponseWriter, r *http.Request) {
	if sess, okk := s.sessionFromPath(w, r); okk {
		list, err := s.store.ListUploads(sess.ID, "")
		if err != nil {
			fail(w, err)
			return
		}
		ok(w, list)
	}
}
