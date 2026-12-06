package agent

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/yank0vy3rdna/orchestra/internal/docker"
	"github.com/yank0vy3rdna/orchestra/internal/store"
)

const (
	KindPreview = "preview" // {"action":"published"|"stopped"|"expired", "id","port","name","url","expires_at"}
	KindImage   = "image"   // {"id","name","size"}
	outboxDir   = orchestraDir + "/outbox"
	maxImage    = 10 << 20
)

var ErrPreviewDomain = errors.New("preview domain is not configured (Settings → General → Public URL)")

// PreviewDomain is the parent domain of preview subdomains.
func (m *Manager) PreviewDomain() string {
	if d := strings.TrimSpace(m.store.Get(store.KeyPreviewDomain)); d != "" {
		return strings.ToLower(d)
	}
	if u, err := url.Parse(m.store.Get(store.KeyPublicURL)); err == nil && u.Hostname() != "" {
		return strings.ToLower(u.Hostname())
	}
	return ""
}

func (m *Manager) PreviewURL(p *store.Preview) string {
	if d := m.PreviewDomain(); d != "" {
		return "https://" + p.Slug + "." + d
	}
	return ""
}

// PreviewTarget is the upstream address of a preview inside the session network.
func PreviewTarget(p *store.Preview) string {
	return fmt.Sprintf("%s:%d", docker.ContainerName(p.SessionID), p.Port)
}

func (m *Manager) previewTTL(hours int) time.Duration {
	if hours <= 0 {
		hours = m.store.GetInt(store.KeyPreviewTTLHours, 24)
	}
	return time.Duration(min(hours, 168)) * time.Hour
}

// PublishPreview exposes a port of the session container at a public URL.
func (m *Manager) PublishPreview(ctx context.Context, sessionID int64, port int, name string, ttlHours int) (*store.Preview, error) {
	if port < 1 || port > 65535 {
		return nil, errors.New("invalid port")
	}
	if m.PreviewDomain() == "" {
		return nil, ErrPreviewDomain
	}
	s, err := m.store.GetSession(sessionID)
	if err != nil {
		return nil, err
	}
	if _, running, _ := m.rt.State(ctx, s.ContainerID); !running {
		return nil, errors.New("the session container is not running")
	}
	if err := m.rt.ConnectSessionNetwork(ctx, s.ContainerID); err != nil {
		return nil, fmt.Errorf("attach session network: %w", err)
	}
	if err := docker.Dial(ctx, docker.ContainerName(sessionID), port); err != nil {
		return nil, fmt.Errorf("nothing is listening on port %d of the container (bind the server to 0.0.0.0, or publish the port with docker run -p / compose ports): %v", port, err)
	}
	p, err := m.store.PublishPreview(sessionID, port, strings.TrimSpace(name), time.Now().Add(m.previewTTL(ttlHours)).UnixMilli())
	if err != nil {
		return nil, err
	}
	p.URL = m.PreviewURL(p)
	m.emit(sessionID, KindPreview, map[string]any{"action": "published", "id": p.ID, "port": p.Port, "name": p.Name, "url": p.URL, "expires_at": p.ExpiresAt})
	_ = m.store.TouchSession(sessionID)
	return p, nil
}

func (m *Manager) StopPreview(sessionID, previewID int64, action string) error {
	p, err := m.store.GetPreview(previewID)
	if err != nil || p.SessionID != sessionID {
		return store.ErrNotFound
	}
	if err := m.store.StopPreview(p.ID); err != nil {
		return err
	}
	m.emit(sessionID, KindPreview, map[string]any{"action": action, "id": p.ID, "port": p.Port, "name": p.Name, "url": m.PreviewURL(p)})
	return nil
}

func (m *Manager) ExtendPreview(sessionID, previewID int64) (*store.Preview, error) {
	p, err := m.store.GetPreview(previewID)
	if err != nil || p.SessionID != sessionID || !p.Active {
		return nil, store.ErrNotFound
	}
	if err := m.store.ExtendPreview(p.ID, time.Now().Add(m.previewTTL(0)).UnixMilli()); err != nil {
		return nil, err
	}
	p, _ = m.store.GetPreview(p.ID)
	p.URL = m.PreviewURL(p)
	m.emit(sessionID, KindPreview, map[string]any{"action": "published", "id": p.ID, "port": p.Port, "name": p.Name, "url": p.URL, "expires_at": p.ExpiresAt})
	return p, nil
}

// Previews returns active previews with URLs.
func (m *Manager) Previews(sessionID int64) []*store.Preview {
	list, _ := m.store.ListPreviews(sessionID)
	for _, p := range list {
		p.URL = m.PreviewURL(p)
	}
	return list
}

// stopPreviewsWithContainer is called whenever a session container stops.
func (m *Manager) stopPreviewsWithContainer(sessionID int64) {
	for _, p := range m.Previews(sessionID) {
		_ = m.StopPreview(sessionID, p.ID, "stopped")
	}
}

func (m *Manager) expirePreviews() {
	expired, err := m.store.ExpirePreviews()
	if err != nil {
		return
	}
	for _, p := range expired {
		m.emit(p.SessionID, KindPreview, map[string]any{"action": "expired", "id": p.ID, "port": p.Port, "name": p.Name, "url": m.PreviewURL(p)})
	}
}

func (m *Manager) hasPreviews(sessionID int64) bool {
	list, _ := m.store.ListPreviews(sessionID)
	return len(list) > 0
}

// ---------------------------------------------------------------- images

func (m *Manager) ImagePath(sessionID, imageID int64) string {
	return filepath.Join(m.dataDir, "images", fmt.Sprint(sessionID), fmt.Sprint(imageID))
}

var imageExt = map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true}

// collectOutbox moves images the agent put into ~/.orchestra/outbox out of the
// container; they are shown in the chat and sent to Telegram with the result.
func (m *Manager) collectOutbox(ctx context.Context, s *store.Session) []int64 {
	files, err := m.rt.ReadDir(ctx, s.ContainerID, outboxDir, maxImage)
	if err != nil || len(files) == 0 {
		return nil
	}
	dir := filepath.Join(m.dataDir, "images", fmt.Sprint(s.ID))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil
	}
	var ids []int64
	for name, data := range files {
		if !imageExt[strings.ToLower(filepath.Ext(name))] {
			continue
		}
		img := &store.Image{SessionID: s.ID, Name: store.SanitizeFileName(name), Size: int64(len(data))}
		if err := m.store.CreateImage(img); err != nil {
			continue
		}
		if err := os.WriteFile(m.ImagePath(s.ID, img.ID), data, 0o600); err != nil {
			continue
		}
		ids = append(ids, img.ID)
		m.emit(s.ID, KindImage, map[string]any{"id": img.ID, "name": img.Name, "size": img.Size})
	}
	_, _, _, _ = m.rt.Run(ctx, s.ContainerID, docker.ExecOpts{Cmd: []string{"sh", "-c", "rm -f " + outboxDir + "/*"}})
	return ids
}
