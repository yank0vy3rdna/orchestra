package api

import (
	"fmt"
	"html"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/yank0vy3rdna/orchestra/internal/agent"
	"github.com/yank0vy3rdna/orchestra/internal/store"
)

// ---------------------------------------------------------------- agent API (bearer token)

func (s *Server) agentAuth(h func(http.ResponseWriter, *http.Request, *store.Session)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		sess, err := s.store.SessionByAgentToken(strings.TrimSpace(tok))
		if err != nil {
			errJSON(w, 401, "invalid agent token")
			return
		}
		h(w, r, sess)
	})
}

func (s *Server) handleAgentPublish(w http.ResponseWriter, r *http.Request, sess *store.Session) {
	var req struct {
		Port     int    `json:"port"`
		Name     string `json:"name"`
		TTLHours int    `json:"ttl_hours"`
	}
	if err := readJSON(r, &req); err != nil {
		fail(w, err)
		return
	}
	ctx, cancel := ctxTimeout(r, 30*time.Second)
	defer cancel()
	p, err := s.mgr.PublishPreview(ctx, sess.ID, req.Port, req.Name, req.TTLHours)
	if err != nil {
		errJSON(w, 400, err.Error())
		return
	}
	ok(w, p)
}

func (s *Server) handleAgentListPreviews(w http.ResponseWriter, r *http.Request, sess *store.Session) {
	ok(w, s.mgr.Previews(sess.ID))
}

func (s *Server) handleAgentStopPreview(w http.ResponseWriter, r *http.Request, sess *store.Session) {
	port, _ := strconv.Atoi(r.PathValue("port"))
	for _, p := range s.mgr.Previews(sess.ID) {
		if p.Port == port {
			_ = s.mgr.StopPreview(sess.ID, p.ID, "stopped")
			ok(w, map[string]bool{"ok": true})
			return
		}
	}
	errJSON(w, 404, "no active preview on this port")
}

// ---------------------------------------------------------------- user API

func (s *Server) handleListPreviews(w http.ResponseWriter, r *http.Request) {
	if sess, okk := s.sessionFromPath(w, r); okk {
		ok(w, s.mgr.Previews(sess.ID))
	}
}

func (s *Server) previewID(r *http.Request) int64 {
	id, _ := strconv.ParseInt(r.PathValue("pid"), 10, 64)
	return id
}

func (s *Server) handleStopPreview(w http.ResponseWriter, r *http.Request) {
	if sess, okk := s.sessionFromPath(w, r); okk {
		if err := s.mgr.StopPreview(sess.ID, s.previewID(r), "stopped"); err != nil {
			fail(w, err)
			return
		}
		ok(w, map[string]bool{"ok": true})
	}
}

func (s *Server) handleExtendPreview(w http.ResponseWriter, r *http.Request) {
	if sess, okk := s.sessionFromPath(w, r); okk {
		p, err := s.mgr.ExtendPreview(sess.ID, s.previewID(r))
		if err != nil {
			fail(w, err)
			return
		}
		ok(w, p)
	}
}

func (s *Server) handleImage(w http.ResponseWriter, r *http.Request) {
	sess, okk := s.sessionFromPath(w, r)
	if !okk {
		return
	}
	iid, _ := strconv.ParseInt(r.PathValue("iid"), 10, 64)
	img, err := s.store.GetImage(iid)
	if err != nil || img.SessionID != sess.ID {
		errJSON(w, 404, "not found")
		return
	}
	f, err := os.Open(s.mgr.ImagePath(sess.ID, img.ID))
	if err != nil {
		errJSON(w, 404, "not found")
		return
	}
	defer f.Close()
	w.Header().Set("Cache-Control", "private, max-age=86400")
	http.ServeContent(w, r, img.Name, time.UnixMilli(img.CreatedAt), f)
}

// ---------------------------------------------------------------- preview proxy

// previewSlug returns the preview label if the request is for <slug>.<preview domain>.
func (s *Server) previewSlug(r *http.Request) (string, bool) {
	domain := s.mgr.PreviewDomain()
	if domain == "" {
		return "", false
	}
	host := strings.ToLower(r.Host)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	label, found := strings.CutSuffix(host, "."+domain)
	if !found || label == "" || strings.Contains(label, ".") {
		return "", false
	}
	return label, true
}

func previewPage(w http.ResponseWriter, status int, title, text string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	fmt.Fprintf(w, `<!doctype html><html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>%s</title>
<style>body{font-family:system-ui,sans-serif;background:#0b0d12;color:#e6e9ef;display:flex;min-height:100vh;align-items:center;justify-content:center;margin:0}
div{max-width:440px;padding:24px;text-align:center}h1{font-size:20px}p{color:#8b93a7;line-height:1.5}</style></head>
<body><div><h1>%s</h1><p>%s</p></div></body></html>`, html.EscapeString(title), html.EscapeString(title), html.EscapeString(text))
}

func (s *Server) servePreview(w http.ResponseWriter, r *http.Request, slug string) {
	p, err := s.store.ActivePreviewBySlug(slug)
	if err != nil {
		previewPage(w, 404, "Preview not found", "This preview has expired, was stopped, or its session was deleted. Ask the agent to publish it again.")
		return
	}
	target := &url.URL{Scheme: "http", Host: agent.PreviewTarget(p)}
	proxy := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			pr.SetXForwarded()
			pr.Out.Header.Set("X-Forwarded-Host", r.Host)
			pr.Out.Header.Set("X-Forwarded-Proto", "https")
			// dev servers (Vite, webpack, Next) only accept localhost by default
			pr.Out.Host = fmt.Sprintf("localhost:%d", p.Port)
		},
		FlushInterval: 100 * time.Millisecond,
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			s.log.Debug("preview upstream", "slug", slug, "err", err)
			previewPage(w, 502, "The app is not responding", "The preview exists, but nothing answers on port "+strconv.Itoa(p.Port)+" in the session container. The app may have crashed or the container may be stopped.")
		},
	}
	proxy.ServeHTTP(w, r)
}

// handleTLSAsk is Caddy's on-demand TLS permission check: certificates are
// issued only for hostnames of active previews.
func (s *Server) handleTLSAsk(w http.ResponseWriter, r *http.Request) {
	domain := strings.ToLower(r.URL.Query().Get("domain"))
	pd := s.mgr.PreviewDomain()
	if label, found := strings.CutSuffix(domain, "."+pd); pd != "" && found && !strings.Contains(label, ".") {
		if _, err := s.store.ActivePreviewBySlug(label); err == nil {
			w.WriteHeader(200)
			return
		}
	}
	w.WriteHeader(403)
}
