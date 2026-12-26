// Package agent manages session containers and runs Claude Code turns.
package agent

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/yank0vy3rdna/orchestra/internal/docker"
	"github.com/yank0vy3rdna/orchestra/internal/store"
)

// Event kinds stored in the events table.
const (
	KindPrompt = "prompt" // {"text","source"}
	KindClaude = "claude" // raw stream-json line from claude
	KindStatus = "status" // {"text"} orchestra progress message
	KindError  = "error"  // {"text"}
	KindTurn   = "turn"   // {"state":"started"|"finished", ...}
	KindUpload = "upload" // {"id","name","size","path","source"}
)

// Notifier receives session lifecycle notifications (Telegram).
type Notifier interface {
	SessionCreated(s *store.Session)
	// TurnStarted: resumedAfter is "", "restart", "retry" or "limit".
	TurnStarted(s *store.Session, p *store.Prompt, resumedAfter string)
	TurnFinished(s *store.Session, result TurnResult)
	// TurnPaused: Orchestra will continue the turn by itself at `until`.
	// reason is "limit" or "retry" (attempt = retry number).
	TurnPaused(s *store.Session, reason string, until time.Time, attempt int, detail string)
	// TurnInterrupted: Orchestra restarted while the agent was working.
	TurnInterrupted(s *store.Session)
	// ContextCompacted: Claude compacted the conversation (autocompact or /compact).
	ContextCompacted(s *store.Session, trigger string, preTokens, postTokens int)
}

var ErrNoClaudeLogin = errors.New("Claude is not logged in (Settings → Claude)")

type TurnResult struct {
	Text string `json:"text"`
	// EarlierText is a much longer message the agent wrote earlier in the same
	// turn when the final text is just a short follow-up (e.g. after a background
	// task notification). Telegram shows it too, so the real answer isn't lost.
	EarlierText string  `json:"earlier_text,omitempty"`
	IsError     bool    `json:"is_error"`
	CostUSD     float64 `json:"cost_usd"`
	Duration    int64   `json:"duration_ms"`
	NumTurns    int     `json:"num_turns"`
	PRURL       string  `json:"pr_url,omitempty"`
	Cancelled   bool    `json:"cancelled,omitempty"`
	Images      []int64 `json:"images,omitempty"` // screenshots the agent sent
	Started     bool    `json:"-"`                // Claude accepted the prompt
	ResetsAt    int64   `json:"-"`                // unix seconds, from the latest rate_limit_event
}

type Manager struct {
	store *store.Store
	rt    *docker.Runtime
	hub   *Hub
	image string
	log   *slog.Logger

	dataDir    string
	agentAPI   string // orchestra API URL as seen from session containers
	uploadsDir string
	uploadMu   sync.Mutex

	mu        sync.Mutex
	notifier  Notifier
	running   map[int64]*turn // session id -> active turn
	terminals map[int64]int   // session id -> attached terminals
	sessLocks map[int64]*sync.Mutex
	waiting   map[int64]bool // sessions told they wait for a container slot
	wake      chan struct{}
}

type turn struct {
	cancel    context.CancelFunc
	cancelled bool
}

func NewManager(st *store.Store, rt *docker.Runtime, hub *Hub, image, dataDir string, log *slog.Logger) *Manager {
	return &Manager{
		store: st, rt: rt, hub: hub, image: image, log: log, dataDir: dataDir, uploadsDir: filepath.Join(dataDir, "uploads"),
		running: map[int64]*turn{}, terminals: map[int64]int{}, sessLocks: map[int64]*sync.Mutex{}, waiting: map[int64]bool{},
		wake: make(chan struct{}, 1),
	}
}

func (m *Manager) SetAgentAPI(u string) { m.agentAPI = u }

func (m *Manager) SetNotifier(n Notifier) {
	m.mu.Lock()
	m.notifier = n
	m.mu.Unlock()
}

func (m *Manager) getNotifier() Notifier {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.notifier
}

func (m *Manager) Hub() *Hub                { return m.hub }
func (m *Manager) Runtime() *docker.Runtime { return m.rt }
func (m *Manager) Image() string            { return m.image }

func (m *Manager) lock(sessionID int64) *sync.Mutex {
	m.mu.Lock()
	defer m.mu.Unlock()
	l, ok := m.sessLocks[sessionID]
	if !ok {
		l = &sync.Mutex{}
		m.sessLocks[sessionID] = l
	}
	return l
}

func (m *Manager) kick() {
	select {
	case m.wake <- struct{}{}:
	default:
	}
}

// Run starts the background scheduler and reaper. Blocks until ctx is done.
func (m *Manager) Run(ctx context.Context) {
	interrupted, err := m.store.RecoverAfterRestart()
	if err != nil {
		m.log.Error("recover after restart", "err", err)
	}
	m.reconcile(ctx)
	for _, it := range interrupted {
		m.status(it.SessionID, "Orchestra restarted while the agent was working — continuing automatically")
		_ = m.store.UpdateSession(it.SessionID, map[string]any{"wait_reason": "restart"})
		if n := m.getNotifier(); n != nil {
			if s, err := m.store.GetSession(it.SessionID); err == nil {
				go n.TurnInterrupted(s)
			}
		}
	}
	// provisioning is idempotent: resume whatever a restart interrupted
	if sessions, err := m.store.ListSessions(0); err == nil {
		for _, s := range sessions {
			if s.Status == store.StatusProvisioning {
				m.status(s.ID, "Orchestra restarted, resuming environment setup…")
				go m.provision(s.ID)
			}
		}
	}
	tick := time.NewTicker(3 * time.Second)
	reap := time.NewTicker(time.Minute)
	defer tick.Stop()
	defer reap.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			m.schedule(ctx)
		case <-m.wake:
			m.schedule(ctx)
		case <-reap.C:
			m.reapIdle(ctx)
		}
	}
}

// reconcile syncs container_state with Docker after a restart.
func (m *Manager) reconcile(ctx context.Context) {
	sessions, err := m.store.ListSessions(0)
	if err != nil {
		return
	}
	for _, s := range sessions {
		exists, running, err := m.rt.State(ctx, s.ContainerID)
		if err != nil {
			continue
		}
		state := store.ContainerNone
		if exists {
			state = store.ContainerStopped
			if running {
				state = store.ContainerRunning
			}
		}
		if state != s.ContainerState {
			_ = m.store.UpdateSession(s.ID, map[string]any{"container_state": state})
		}
	}
}

func (m *Manager) emit(sessionID int64, kind string, payload any) {
	e, err := m.store.AddEvent(sessionID, kind, payload)
	if err != nil {
		m.log.Error("add event", "err", err)
		return
	}
	m.hub.Publish(e)
}

func (m *Manager) status(sessionID int64, format string, args ...any) {
	m.emit(sessionID, KindStatus, map[string]string{"text": fmt.Sprintf(format, args...)})
}

func (m *Manager) publishSession(id int64) *store.Session {
	s, err := m.store.GetSession(id)
	if err != nil {
		return nil
	}
	m.hub.PublishSession(s)
	return s
}

func (m *Manager) update(id int64, fields map[string]any) {
	if err := m.store.UpdateSession(id, fields); err != nil {
		m.log.Error("update session", "id", id, "err", err)
	}
	m.publishSession(id)
}

// ---------------------------------------------------------------- lifecycle

// CreateSession registers a session and provisions it in the background. The
// optional first prompt is queued and runs once provisioning finishes.
func (m *Manager) CreateSession(projectID int64, title, firstPrompt, source string) (*store.Session, error) {
	if _, err := m.store.GetProject(projectID); err != nil {
		return nil, err
	}
	title = strings.TrimSpace(title)
	if title == "" {
		title = titleFromPrompt(firstPrompt)
	}
	s := &store.Session{ProjectID: projectID, Title: title, Status: store.StatusProvisioning}
	if err := m.store.CreateSession(s); err != nil {
		return nil, err
	}
	if strings.TrimSpace(firstPrompt) != "" {
		if _, err := m.Enqueue(s.ID, firstPrompt, source); err != nil {
			return nil, err
		}
	}
	full := m.publishSession(s.ID)
	if n := m.getNotifier(); n != nil && full != nil {
		go n.SessionCreated(full)
	}
	go m.provision(s.ID)
	return full, nil
}

func titleFromPrompt(p string) string {
	p = strings.TrimSpace(strings.Split(strings.TrimSpace(p), "\n")[0])
	if p == "" {
		return "New session " + time.Now().Format("02.01 15:04")
	}
	r := []rune(p)
	if len(r) > 60 {
		return string(r[:57]) + "..."
	}
	return p
}

func (m *Manager) provision(sessionID int64) {
	l := m.lock(sessionID)
	l.Lock()
	defer l.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	if err := m.doProvision(ctx, sessionID); err != nil {
		m.log.Error("provision failed", "session", sessionID, "err", err)
		m.emit(sessionID, KindError, map[string]string{"text": "Provisioning failed: " + err.Error()})
		m.update(sessionID, map[string]any{"status": store.StatusFailed, "error": err.Error()})
		return
	}
	m.update(sessionID, map[string]any{"status": store.StatusReady, "error": ""})
	m.status(sessionID, "Session is ready")
	m.kick()
}

func (m *Manager) doProvision(ctx context.Context, sessionID int64) error {
	s, err := m.store.GetSession(sessionID)
	if err != nil {
		return err
	}
	if err := m.ensureContainer(ctx, s); err != nil {
		return err
	}
	s, _ = m.store.GetSession(sessionID)
	env, err := m.loadEnv(s)
	if err != nil {
		return err
	}
	if err := m.syncFiles(ctx, s, env); err != nil {
		return err
	}
	if env.Repo.Valid() {
		m.status(sessionID, "Cloning %s…", env.Repo.FullName())
		script := fmt.Sprintf(`set -e
branch=%[3]s
fresh=0
if [ ! -d %[1]s/.git ]; then
  rm -rf %[1]s
  git clone %[2]s %[1]s 2>&1
  fresh=1
fi
cd %[1]s
if [ -n "$(git branch -r)" ]; then
  # switch to the base branch only right after cloning; never touch the agent's work on retries
  if [ "$fresh" = 1 ] && [ -n "$branch" ] && [ "$(git branch --show-current)" != "$branch" ]; then git checkout "$branch" 2>&1; fi
elif ! git rev-parse -q --verify HEAD >/dev/null; then
  # empty repository: no commits and no branches yet; make the first commit land on the base branch
  echo "Repository is empty"
  if [ -n "$branch" ]; then git symbolic-ref HEAD "refs/heads/$branch"; fi
fi
`, docker.Workspace, shellQuote(env.Repo.SSHURL()), shellQuote(env.Project.DefaultBranch))
		if err := m.runScript(ctx, s, env, script, docker.AgentHome); err != nil {
			return fmt.Errorf("git clone: %w", err)
		}
	} else {
		if err := m.runScript(ctx, s, env, fmt.Sprintf("mkdir -p %[1]s && cd %[1]s && (test -d .git || git init -q)", docker.Workspace), docker.AgentHome); err != nil {
			return err
		}
	}
	if strings.TrimSpace(env.Project.SetupScript) != "" {
		m.status(sessionID, "Running project setup script…")
		if err := m.runScript(ctx, s, env, "set -e\n"+env.Project.SetupScript, docker.Workspace); err != nil {
			return fmt.Errorf("setup script: %w", err)
		}
	}
	return nil
}

// runScript runs a bash script as the agent user, streaming output as status events.
func (m *Manager) runScript(ctx context.Context, s *store.Session, env *sessionEnv, script, dir string) error {
	p, err := m.rt.Exec(ctx, s.ContainerID, docker.ExecOpts{
		// not a login shell: Ubuntu's ~/.bash_logout would turn `exit 0` into exit 1
		Cmd: []string{"bash", "-c", script}, Env: env.execEnv(), WorkDir: dir,
	})
	if err != nil {
		return err
	}
	var tail tailBuffer
	stream := func(r io.Reader) {
		sc := bufio.NewScanner(r)
		sc.Buffer(make([]byte, 64*1024), 1024*1024)
		for sc.Scan() {
			line := sc.Text()
			tail.Add(line)
			m.emit(s.ID, KindStatus, map[string]string{"text": line, "stream": "output"})
		}
	}
	done := make(chan struct{})
	go func() { stream(p.Stderr); close(done) }()
	stream(p.Stdout)
	<-done
	code, err := p.Wait(ctx)
	if err != nil {
		return err
	}
	if code != 0 {
		return fmt.Errorf("exit code %d: %s", code, tail.String())
	}
	return nil
}

// ensureContainer makes sure the session container exists and is running,
// evicting idle containers when over the concurrency limit.
func (m *Manager) ensureContainer(ctx context.Context, s *store.Session) error {
	exists, running, err := m.rt.State(ctx, s.ContainerID)
	if err != nil {
		return fmt.Errorf("docker: %w", err)
	}
	if running {
		if s.ContainerState != store.ContainerRunning {
			m.update(s.ID, map[string]any{"container_state": store.ContainerRunning})
		}
		return nil
	}
	if err := m.makeRoom(ctx, s.ID); err != nil {
		return err
	}
	p, err := m.store.GetProject(s.ProjectID)
	if err != nil {
		return err
	}
	id := s.ContainerID
	if !exists {
		if err := m.rt.Ping(ctx); err != nil {
			return fmt.Errorf("docker is not reachable: %w", err)
		}
		if !m.rt.ImageExists(ctx, m.image) {
			return fmt.Errorf("agent image %q not found; build it with `docker compose -f deploy/docker-compose.yml --profile build build agent`", m.image)
		}
		m.status(s.ID, "Creating container…")
		lim := m.store.Limits()
		m.rt.RemoveByName(ctx, docker.ContainerName(s.ID))
		id, err = m.rt.CreateSession(ctx, docker.SessionSpec{
			SessionID: s.ID, Image: m.image, DinD: p.DockerEnabled, MemoryMB: lim.MemoryMB, CPUs: lim.CPUs,
		})
		if err != nil {
			return fmt.Errorf("create container: %w", err)
		}
		m.update(s.ID, map[string]any{"container_id": id, "container_state": store.ContainerStopped})
	} else {
		m.status(s.ID, "Starting container…")
	}
	if err := m.rt.Start(ctx, id); err != nil {
		return fmt.Errorf("start container: %w", err)
	}
	// wait for the entrypoint to finish (home dir initialised, dockerd up)
	for i := 0; i < 60; i++ {
		_, _, code, err := m.rt.Run(ctx, id, docker.ExecOpts{Cmd: []string{"test", "-f", "/tmp/orchestra-ready"}, User: "root"})
		if err == nil && code == 0 {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	m.update(s.ID, map[string]any{"container_state": store.ContainerRunning})
	return nil
}

// makeRoom stops least-recently-active idle containers until a new one fits.
func (m *Manager) makeRoom(ctx context.Context, exceptID int64) error {
	limit := m.store.Limits().MaxRunning
	running, err := m.store.SessionsWithContainer()
	if err != nil {
		return err
	}
	count := 0
	for _, r := range running {
		if r.ID != exceptID {
			count++
		}
	}
	for _, r := range running { // oldest activity first
		if count < limit {
			return nil
		}
		if r.ID == exceptID || r.Status == store.StatusWorking || r.Status == store.StatusProvisioning || m.terminalCount(r.ID) > 0 {
			continue
		}
		m.log.Info("stopping idle container to make room", "session", r.ID)
		m.stopPreviewsWithContainer(r.ID)
		m.status(r.ID, "Container stopped to free resources for another session")
		if err := m.rt.Stop(ctx, r.ContainerID); err != nil {
			return err
		}
		m.update(r.ID, map[string]any{"container_state": store.ContainerStopped})
		count--
	}
	if count >= limit {
		return ErrNoCapacity
	}
	return nil
}

var ErrNoCapacity = errors.New("all container slots are busy (see Settings → Limits)")

func (m *Manager) reapIdle(ctx context.Context) {
	m.expirePreviews()
	idle := time.Duration(m.store.Limits().IdleMinutes) * time.Minute
	running, err := m.store.SessionsWithContainer()
	if err != nil {
		return
	}
	for _, s := range running {
		if s.Status != store.StatusReady || s.QueuedPrompts > 0 || m.terminalCount(s.ID) > 0 || m.hasPreviews(s.ID) {
			continue // a published preview keeps the container alive until it expires
		}
		if time.Since(time.UnixMilli(s.LastActivityAt)) < idle {
			continue
		}
		m.log.Info("stopping idle container", "session", s.ID)
		if err := m.rt.Stop(ctx, s.ContainerID); err != nil {
			m.log.Error("stop idle", "err", err)
			continue
		}
		m.stopPreviewsWithContainer(s.ID)
		m.status(s.ID, "Container stopped after %d idle minutes; it will start again with the next prompt", int(idle.Minutes()))
		m.update(s.ID, map[string]any{"container_state": store.ContainerStopped})
	}
}

func (m *Manager) syncFiles(ctx context.Context, s *store.Session, env *sessionEnv) error {
	files, err := env.files()
	if err != nil {
		return err
	}
	// drop keys of servers and secrets detached from the project
	_, _, _, _ = m.rt.Run(ctx, s.ContainerID, docker.ExecOpts{Cmd: []string{"sh", "-c", "rm -f ~/.ssh/server_* ~/.ssh/key_* ~/.ssh/github; rm -rf ~/.orchestra/secrets"}, Env: env.execEnv()})
	if err := m.rt.WriteFiles(ctx, s.ContainerID, files); err != nil {
		return fmt.Errorf("write config files: %w", err)
	}
	// claude CLI expects onboarding to be completed for interactive use
	_, _, _, _ = m.rt.Run(ctx, s.ContainerID, docker.ExecOpts{Env: env.execEnv(), Cmd: []string{"sh", "-c",
		`test -f ~/.claude.json || echo '{"hasCompletedOnboarding":true,"bypassPermissionsModeAccepted":true}' > ~/.claude.json`}})
	return nil
}

// StartContainer / StopContainer are manual controls from the UI.
func (m *Manager) StartContainer(ctx context.Context, sessionID int64) error {
	s, err := m.store.GetSession(sessionID)
	if err != nil {
		return err
	}
	if s.Status == store.StatusProvisioning || s.Status == store.StatusFailed {
		return errors.New("session is not provisioned yet")
	}
	if _, running, err := m.rt.State(ctx, s.ContainerID); err == nil && running {
		_ = m.store.TouchSession(sessionID)
		return nil // already up; files are synced before each turn
	}
	l := m.lock(sessionID)
	l.Lock()
	defer l.Unlock()
	if err := m.ensureContainer(ctx, s); err != nil {
		return err
	}
	s, _ = m.store.GetSession(sessionID)
	env, err := m.loadEnv(s)
	if err != nil {
		return err
	}
	_ = m.store.TouchSession(sessionID)
	if err := m.syncFiles(ctx, s, env); err != nil {
		return err
	}
	return m.deliverUploads(ctx, s)
}

func (m *Manager) StopContainer(ctx context.Context, sessionID int64) error {
	s, err := m.store.GetSession(sessionID)
	if err != nil {
		return err
	}
	m.Interrupt(sessionID)
	m.stopPreviewsWithContainer(sessionID)
	if err := m.rt.Stop(ctx, s.ContainerID); err != nil {
		return err
	}
	m.update(sessionID, map[string]any{"container_state": store.ContainerStopped})
	return nil
}

// Retry re-runs provisioning for a failed session.
func (m *Manager) Retry(sessionID int64) error {
	s, err := m.store.GetSession(sessionID)
	if err != nil {
		return err
	}
	if s.Status != store.StatusFailed {
		return errors.New("session is not in failed state")
	}
	m.update(sessionID, map[string]any{"status": store.StatusProvisioning, "error": ""})
	go m.provision(sessionID)
	return nil
}

func (m *Manager) DeleteSession(ctx context.Context, sessionID int64) error {
	s, err := m.store.GetSession(sessionID)
	if err != nil {
		return err
	}
	m.Interrupt(sessionID)
	if err := m.rt.RemoveSession(ctx, s.ContainerID, s.ID); err != nil {
		return err
	}
	m.removeUploads(sessionID)
	_ = os.RemoveAll(filepath.Join(m.dataDir, "images", fmt.Sprint(sessionID)))
	return m.store.DeleteSession(sessionID)
}

// SetTelegramThread links a session to its Telegram forum topic.
func (m *Manager) SetTelegramThread(sessionID, threadID int64) {
	m.update(sessionID, map[string]any{"tg_thread_id": threadID})
}

// SetModel changes the model/effort override of a session (next turn).
func (m *Manager) SetModel(sessionID int64, model, effort string) {
	m.update(sessionID, map[string]any{"model": model, "effort": effort})
}

// ClearQueue drops queued prompts of a session.
func (m *Manager) ClearQueue(sessionID int64) (int64, error) {
	n, err := m.store.ClearQueue(sessionID)
	m.update(sessionID, map[string]any{"wait_until": 0, "wait_reason": ""}) // also cancels a pending retry / limit wait
	return n, err
}

// ---------------------------------------------------------------- turns

func (m *Manager) Enqueue(sessionID int64, text, source string) (*store.Prompt, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, errors.New("empty prompt")
	}
	p := &store.Prompt{SessionID: sessionID, Text: text, Source: source}
	if err := m.store.EnqueuePrompt(p); err != nil {
		return nil, err
	}
	_ = m.store.TouchSession(sessionID)
	m.publishSession(sessionID)
	m.kick()
	return p, nil
}

func (m *Manager) IsWorking(sessionID int64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.running[sessionID]
	return ok
}

func (m *Manager) schedule(ctx context.Context) {
	if until := m.store.GetInt64(store.KeyLimitedUntil); until > time.Now().UnixMilli() {
		return // subscription limit: the whole account waits for the reset
	}
	prompts, err := m.store.NextQueuedPrompts()
	if err != nil {
		m.log.Error("queue", "err", err)
		return
	}
	for _, p := range prompts {
		m.mu.Lock()
		_, busy := m.running[p.SessionID]
		if busy {
			m.mu.Unlock()
			continue
		}
		tctx, cancel := context.WithTimeout(context.Background(), 4*time.Hour)
		t := &turn{cancel: cancel}
		m.running[p.SessionID] = t
		m.mu.Unlock()
		go m.runTurn(tctx, t, p)
	}
}

func (m *Manager) finishTurn(sessionID int64) {
	m.mu.Lock()
	if t, ok := m.running[sessionID]; ok {
		t.cancel()
		delete(m.running, sessionID)
	}
	m.mu.Unlock()
	m.kick()
}

var prRe = regexp.MustCompile(`https://github\.com/[\w.-]+/[\w.-]+/pull/\d+`)

func (m *Manager) runTurn(ctx context.Context, t *turn, p *store.Prompt) {
	sid := p.SessionID
	defer m.finishTurn(sid)
	l := m.lock(sid)
	l.Lock()
	defer l.Unlock()

	if s, err := m.store.GetSession(sid); err == nil {
		if err := m.ensureContainer(ctx, s); errors.Is(err, ErrNoCapacity) {
			// leave the prompt queued and retry once a slot frees up
			m.mu.Lock()
			first := !m.waiting[sid]
			m.waiting[sid] = true
			m.mu.Unlock()
			if first {
				m.status(sid, "Waiting for a free container slot…")
			}
			time.Sleep(10 * time.Second)
			return
		}
	}
	m.mu.Lock()
	delete(m.waiting, sid)
	m.mu.Unlock()
	prev, _ := m.store.GetSession(sid)
	resumedAfter := ""
	if p.Resume && prev != nil {
		resumedAfter = prev.WaitReason
		if resumedAfter == "" {
			resumedAfter = "retry"
		}
	}
	_ = m.store.SetPromptStatus(p.ID, store.PromptRunning)
	m.update(sid, map[string]any{"status": store.StatusWorking, "last_activity_at": time.Now().UnixMilli(), "wait_until": 0, "wait_reason": ""})
	if p.Resume {
		m.status(sid, "Continuing the interrupted turn…")
	} else {
		m.emit(sid, KindPrompt, map[string]any{"text": p.Text, "source": p.Source, "prompt_id": p.ID})
	}
	s, _ := m.store.GetSession(sid)
	if n := m.getNotifier(); n != nil && s != nil {
		go n.TurnStarted(s, p, resumedAfter)
	}

	res, err := m.execTurn(ctx, sid, p)
	m.mu.Lock()
	res.Cancelled = t.cancelled
	m.mu.Unlock()

	switch outcome := classify(res, err); {
	case outcome == OutcomeLimit:
		m.pauseTurn(sid, p, res, err, "limit")
		return
	case outcome == OutcomeTransient && p.Attempts+1 < MaxAttempts:
		m.pauseTurn(sid, p, res, err, "retry")
		return
	}

	if err != nil {
		res.IsError = true
		if res.Text == "" {
			res.Text = err.Error()
		}
		m.emit(sid, KindError, map[string]string{"text": err.Error()})
	}
	if s, serr := m.store.GetSession(sid); serr == nil && s.ContainerID != "" {
		cctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		res.Images = m.collectOutbox(cctx, s)
		cancel()
	}
	status := store.PromptDone
	if res.IsError {
		status = store.PromptFailed
	}
	_ = m.store.SetPromptStatus(p.ID, status)
	if res.CostUSD > 0 {
		_ = m.store.AddSessionCost(sid, res.CostUSD)
	}
	fields := map[string]any{"status": store.StatusReady, "last_activity_at": time.Now().UnixMilli()}
	if res.PRURL != "" {
		fields["pr_url"] = res.PRURL
	}
	m.update(sid, fields)
	m.emit(sid, KindTurn, map[string]any{"state": "finished", "result": res})
	if n := m.getNotifier(); n != nil {
		if s, err := m.store.GetSession(sid); err == nil {
			go n.TurnFinished(s, res)
		}
	}
}

// pauseTurn requeues an interrupted turn to continue automatically later.
func (m *Manager) pauseTurn(sid int64, p *store.Prompt, res TurnResult, err error, reason string) {
	detail := strings.TrimSpace(res.Text)
	if err != nil && detail == "" {
		detail = err.Error()
	}
	if r := []rune(detail); len(r) > 300 {
		detail = string(r[:300]) + "…"
	}
	now := time.Now()
	var until time.Time
	attempt := 0
	if reason == "limit" {
		until = limitWait(detail, now)
		// the stream reports the exact reset time; prefer it over parsing the message
		if r := time.Unix(res.ResetsAt, 0); res.ResetsAt > 0 && r.After(now) && r.Sub(now) < 8*24*time.Hour {
			until = r.Add(time.Minute)
		}
		if cur := m.store.GetInt64(store.KeyLimitedUntil); cur < until.UnixMilli() {
			_ = m.store.Set(store.KeyLimitedUntil, fmt.Sprint(until.UnixMilli()))
		}
	} else {
		attempt = p.Attempts + 1
		until = now.Add(backoff(attempt))
	}
	resume := res.Started || p.Resume
	_ = m.store.RequeuePrompt(p.ID, until.UnixMilli(), resume, reason == "retry")
	m.update(sid, map[string]any{"status": store.StatusReady, "wait_until": until.UnixMilli(), "wait_reason": reason,
		"last_activity_at": now.UnixMilli()})
	text := fmt.Sprintf("Claude subscription usage limit reached. Continuing automatically at %s UTC", until.UTC().Format("15:04 Jan 2"))
	if reason == "retry" {
		text = fmt.Sprintf("Temporary error, retrying in %s (attempt %d/%d): %s", backoff(attempt), attempt, MaxAttempts-1, detail)
	}
	m.emit(sid, KindStatus, map[string]any{"text": text, "wait_until": until.UnixMilli(), "reason": reason})
	if n := m.getNotifier(); n != nil {
		if s, err := m.store.GetSession(sid); err == nil {
			go n.TurnPaused(s, reason, until, attempt, detail)
		}
	}
}

func (m *Manager) execTurn(ctx context.Context, sid int64, p *store.Prompt) (TurnResult, error) {
	var res TurnResult
	s, err := m.store.GetSession(sid)
	if err != nil {
		return res, err
	}
	if err := m.ensureContainer(ctx, s); err != nil {
		return res, err
	}
	s, _ = m.store.GetSession(sid)
	env, err := m.loadEnv(s)
	if err != nil {
		return res, err
	}
	if env.Claude == "" {
		return res, ErrNoClaudeLogin
	}
	// containers created before the session network existed: attach so the
	// agent can reach the orchestra API (orchestra-preview) and previews work
	if err := m.rt.ConnectSessionNetwork(ctx, s.ContainerID); err != nil {
		m.log.Warn("connect session network", "session", sid, "err", err)
	}
	if err := m.syncFiles(ctx, s, env); err != nil {
		return res, err
	}
	if err := m.deliverUploads(ctx, s); err != nil {
		return res, fmt.Errorf("copy uploaded files: %w", err)
	}
	note, fresh := m.uploadsNote(sid)
	promptText := p.Text + note
	if p.Resume {
		promptText = continuationPrompt("a network problem, an Orchestra restart or a usage limit") + note
	}
	// a turn interrupted by an Orchestra restart may have left claude running
	_, _, _, _ = m.rt.Run(ctx, s.ContainerID, docker.ExecOpts{Cmd: []string{"bash", "-c",
		killTreeSh + `p=$(cat ` + pidFile + ` 2>/dev/null) && kill -0 $p 2>/dev/null && { killtree $p TERM; sleep 2; killtree $p KILL; }; true`}})
	if len(fresh) > 0 {
		ids := make([]int64, len(fresh))
		for i, u := range fresh {
			ids[i] = u.ID
		}
		_ = m.store.MarkUploads(ids, "announced")
	}

	for attempt := 0; attempt < 2; attempt++ {
		claudeID := s.ClaudeSessionID
		resume := claudeID != ""
		if !resume {
			claudeID = newUUID()
		}
		args := claudeArgs(env, claudeID, resume)
		cmd := append([]string{"bash", "-c", `echo $$ > ` + pidFile + `; exec claude "$@"`, "claude"}, args...)
		proc, err := m.rt.Exec(ctx, s.ContainerID, docker.ExecOpts{
			Cmd: cmd, Env: env.execEnv(), WorkDir: docker.Workspace, Stdin: strings.NewReader(promptText),
		})
		if err != nil {
			return res, err
		}
		var stderr tailBuffer
		errDone := make(chan struct{})
		go func() {
			sc := bufio.NewScanner(proc.Stderr)
			for sc.Scan() {
				stderr.Add(sc.Text())
			}
			close(errDone)
		}()
		gotResult := false
		var lastText, longestText string
		sc := bufio.NewScanner(proc.Stdout)
		sc.Buffer(make([]byte, 1024*1024), 32*1024*1024)
		for sc.Scan() {
			line := bytes.TrimSpace(sc.Bytes())
			if len(line) == 0 || line[0] != '{' {
				continue
			}
			raw := append([]byte(nil), line...)
			var head struct {
				Type        string  `json:"type"`
				Subtype     string  `json:"subtype"`
				SessionID   string  `json:"session_id"`
				Result      string  `json:"result"`
				IsError     bool    `json:"is_error"`
				Cost        float64 `json:"total_cost_usd"`
				Duration    int64   `json:"duration_ms"`
				NumTurns    int     `json:"num_turns"`
				CompactMeta struct {
					Trigger    string `json:"trigger"`
					PreTokens  int    `json:"pre_tokens"`
					PostTokens int    `json:"post_tokens"`
				} `json:"compact_metadata"`
				RateLimit struct {
					ResetsAt int64 `json:"resetsAt"`
				} `json:"rate_limit_info"`
				Message struct {
					Content []struct {
						Type string `json:"type"`
						Text string `json:"text"`
					} `json:"content"`
				} `json:"message"`
			}
			if err := json.Unmarshal(raw, &head); err != nil {
				continue
			}
			switch head.Type {
			case "system":
				if head.Subtype == "init" && !res.Started {
					res.Started = true
					_ = m.store.MarkPromptStarted(p.ID)
				}
				if head.Subtype == "compact_boundary" {
					cm := head.CompactMeta
					m.status(sid, "Context compacted (%s): %d → %d tokens. Earlier details may be summarized.", cm.Trigger, cm.PreTokens, cm.PostTokens)
					if n := m.getNotifier(); n != nil {
						go n.ContextCompacted(s, cm.Trigger, cm.PreTokens, cm.PostTokens)
					}
				}
				if head.Subtype == "init" && head.SessionID != "" && head.SessionID != s.ClaudeSessionID {
					s.ClaudeSessionID = head.SessionID
					m.update(sid, map[string]any{"claude_session_id": head.SessionID})
				}
			case "rate_limit_event":
				if head.RateLimit.ResetsAt > 0 {
					res.ResetsAt = head.RateLimit.ResetsAt
				}
			case "assistant":
				for _, c := range head.Message.Content {
					if c.Type == "text" && strings.TrimSpace(c.Text) != "" {
						lastText = c.Text
						if len(c.Text) > len(longestText) {
							longestText = c.Text
						}
						if u := prRe.FindAllString(c.Text, -1); len(u) > 0 {
							res.PRURL = u[len(u)-1]
						}
					}
				}
			case "result":
				gotResult = true
				res.Text, res.IsError, res.CostUSD, res.Duration, res.NumTurns = head.Result, head.IsError, head.Cost, head.Duration, head.NumTurns
				if u := prRe.FindAllString(head.Result, -1); len(u) > 0 {
					res.PRURL = u[len(u)-1]
				}
			}
			m.emit(sid, KindClaude, json.RawMessage(raw))
		}
		<-errDone
		code, werr := proc.Wait(context.Background())
		if res.Text == "" {
			res.Text = lastText
		}
		res.EarlierText = earlierText(res.Text, longestText)
		if gotResult {
			return res, nil
		}
		errText := stderr.String()
		if s.ClaudeSessionID != "" && attempt == 0 && strings.Contains(errText, "No conversation found") {
			m.status(sid, "Previous Claude conversation not found, starting a new one")
			s.ClaudeSessionID = ""
			m.update(sid, map[string]any{"claude_session_id": ""})
			promptText = p.Text + note // a fresh conversation has nothing to "continue"
			continue
		}
		if ctx.Err() != nil || m.isCancelled(sid) {
			return TurnResult{Text: "Interrupted", IsError: true, Cancelled: true}, nil
		}
		if werr != nil {
			return res, werr
		}
		return res, fmt.Errorf("claude exited with code %d: %s", code, strings.TrimSpace(errText))
	}
	return res, errors.New("claude failed")
}

// claudeArgs builds the CLI arguments for one headless turn.
func claudeArgs(env *sessionEnv, claudeID string, resume bool) []string {
	args := []string{"-p", "--output-format", "stream-json", "--verbose",
		"--dangerously-skip-permissions",
		"--append-system-prompt-file", contextFile,
		"--mcp-config", mcpFile, "--strict-mcp-config"}
	if env.Model != "" {
		args = append(args, "--model", env.Model)
	}
	if env.Effort != "" {
		args = append(args, "--effort", env.Effort)
	}
	if resume {
		return append(args, "--resume", claudeID)
	}
	return append(args, "--session-id", claudeID)
}

func (m *Manager) isCancelled(sid int64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.running[sid]
	return ok && t.cancelled
}

// Interrupt stops the running turn (if any). Queued prompts stay queued.
func (m *Manager) Interrupt(sessionID int64) bool {
	m.mu.Lock()
	t, ok := m.running[sessionID]
	if ok {
		t.cancelled = true
	}
	m.mu.Unlock()
	if !ok {
		return false
	}
	s, err := m.store.GetSession(sessionID)
	if err == nil && s.ContainerID != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		_, _, _, _ = m.rt.Run(ctx, s.ContainerID, docker.ExecOpts{Cmd: []string{"bash", "-c",
			killTreeSh + `p=$(cat ` + pidFile + ` 2>/dev/null) && { kill -INT $p 2>/dev/null; sleep 3; killtree $p TERM; sleep 2; killtree $p KILL; }; true`}})
	}
	m.status(sessionID, "Interrupted by user")
	return true
}

// ---------------------------------------------------------------- terminal

func (m *Manager) terminalCount(id int64) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.terminals[id]
}

// OpenTerminal starts an interactive shell in the session container.
func (m *Manager) OpenTerminal(ctx context.Context, sessionID int64, rows, cols uint) (*docker.TTY, func(), error) {
	if err := m.StartContainer(ctx, sessionID); err != nil {
		return nil, nil, err
	}
	s, err := m.store.GetSession(sessionID)
	if err != nil {
		return nil, nil, err
	}
	env, err := m.loadEnv(s)
	if err != nil {
		return nil, nil, err
	}
	tty, err := m.rt.ExecTTY(ctx, s.ContainerID, docker.ExecOpts{
		Cmd: []string{"bash", "-l"}, Env: env.execEnv(), WorkDir: docker.Workspace,
	}, rows, cols)
	if err != nil {
		return nil, nil, err
	}
	m.mu.Lock()
	m.terminals[sessionID]++
	m.mu.Unlock()
	return tty, func() {
		m.mu.Lock()
		m.terminals[sessionID]--
		m.mu.Unlock()
		_ = m.store.TouchSession(sessionID)
	}, nil
}

// ---------------------------------------------------------------- helpers

type tailBuffer struct {
	mu    sync.Mutex
	lines []string
}

func (t *tailBuffer) Add(l string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.lines = append(t.lines, l)
	if len(t.lines) > 30 {
		t.lines = t.lines[len(t.lines)-30:]
	}
}

func (t *tailBuffer) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return strings.Join(t.lines, "\n")
}

// killTreeSh defines `killtree <pid> <signal>`: signals a process and all its
// descendants (children first), so commands the agent started don't linger.
const killTreeSh = `killtree() { local c; for c in $(pgrep -P "$1"); do killtree "$c" "$2"; done; kill -"$2" "$1" 2>/dev/null; }; `

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

func newUUID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// earlierText returns the longest assistant message of a turn when the final
// text is only a short follow-up to it, otherwise "".
func earlierText(final, longest string) string {
	const minLen = 600
	if longest == "" || longest == final || len(longest) < minLen {
		return ""
	}
	if len([]rune(final))*3 >= len([]rune(longest)) {
		return ""
	}
	return longest
}
