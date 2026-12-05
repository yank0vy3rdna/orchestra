package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/yank0vy3rdna/orchestra/internal/docker"
	"github.com/yank0vy3rdna/orchestra/internal/store"
)

// UploadsDir is where uploaded files appear inside the container.
const UploadsDir = docker.AgentHome + "/uploads"

var ErrTooLarge = errors.New("file is too large")

func (m *Manager) uploadPath(sessionID, uploadID int64) string {
	return filepath.Join(m.uploadsDir, fmt.Sprint(sessionID), fmt.Sprint(uploadID))
}

// AddUpload stores a file for a session and copies it into the container if it
// is running (otherwise it is delivered before the next turn).
func (m *Manager) AddUpload(sessionID int64, name, source string, r io.Reader, maxBytes int64) (*store.Upload, error) {
	if _, err := m.store.GetSession(sessionID); err != nil {
		return nil, err
	}
	dir := filepath.Join(m.uploadsDir, fmt.Sprint(sessionID))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	tmp, err := os.CreateTemp(dir, "incoming-*")
	if err != nil {
		return nil, err
	}
	n, err := io.Copy(tmp, io.LimitReader(r, maxBytes+1))
	tmp.Close()
	if err == nil && n > maxBytes {
		err = ErrTooLarge
	}
	if err != nil {
		os.Remove(tmp.Name())
		return nil, err
	}
	u := &store.Upload{SessionID: sessionID, Name: name, Size: n, Source: source}
	if err := m.store.CreateUpload(u); err != nil {
		os.Remove(tmp.Name())
		return nil, err
	}
	if err := os.Rename(tmp.Name(), m.uploadPath(sessionID, u.ID)); err != nil {
		_ = m.store.DeleteUpload(u.ID)
		os.Remove(tmp.Name())
		return nil, err
	}
	m.emit(sessionID, KindUpload, map[string]any{"id": u.ID, "name": u.Name, "size": u.Size, "path": UploadsDir + "/" + u.Name, "source": source})
	_ = m.store.TouchSession(sessionID)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		if s, err := m.store.GetSession(sessionID); err == nil {
			if _, running, _ := m.rt.State(ctx, s.ContainerID); running {
				if err := m.deliverUploads(ctx, s); err != nil {
					m.log.Error("deliver upload", "session", sessionID, "err", err)
				}
			}
		}
	}()
	return u, nil
}

// deliverUploads copies not yet delivered files into the container.
func (m *Manager) deliverUploads(ctx context.Context, s *store.Session) error {
	m.uploadMu.Lock()
	defer m.uploadMu.Unlock()
	pending, err := m.store.ListUploads(s.ID, "delivered = 0")
	if err != nil || len(pending) == 0 {
		return err
	}
	for _, u := range pending {
		data, err := os.ReadFile(m.uploadPath(s.ID, u.ID))
		if err != nil {
			return err
		}
		if err := m.rt.WriteFiles(ctx, s.ContainerID, []docker.File{{Path: UploadsDir + "/" + u.Name, Content: data, Mode: 0o644}}); err != nil {
			return err
		}
		if err := m.store.MarkUploads([]int64{u.ID}, "delivered"); err != nil {
			return err
		}
	}
	return nil
}

// uploadsNote lists files uploaded since the previous turn; appended to the prompt.
func (m *Manager) uploadsNote(sessionID int64) (string, []*store.Upload) {
	fresh, err := m.store.ListUploads(sessionID, "announced = 0")
	if err != nil || len(fresh) == 0 {
		return "", nil
	}
	var b strings.Builder
	b.WriteString("\n\n---\nThe user uploaded these files; they are available in the container:\n")
	for _, u := range fresh {
		fmt.Fprintf(&b, "- %s/%s (%s)\n", UploadsDir, u.Name, humanSize(u.Size))
	}
	return b.String(), fresh
}

func (m *Manager) removeUploads(sessionID int64) {
	_ = os.RemoveAll(filepath.Join(m.uploadsDir, fmt.Sprint(sessionID)))
}

func humanSize(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}
