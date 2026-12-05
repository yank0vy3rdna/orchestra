// Package claudeauth drives `claude setup-token` inside a throwaway container
// so the user can log in with their Claude subscription from the web UI.
package claudeauth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yank0vy3rdna/orchestra/internal/docker"
)

const utilityName = "orchestra-claude-login"

var (
	ansiRe  = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(\x07|\x1b\\)|\x1b[()][A-Za-z0-9]|\x1b[=>]`)
	urlRe   = regexp.MustCompile(`https://[^\s"'<>]*(?:claude\.ai|anthropic\.com)[^\s"'<>]*oauth[^\s"'<>]*`)
	tokenRe = regexp.MustCompile(`sk-ant-oat01-[A-Za-z0-9_\-]{20,}`)
)

type State struct {
	Phase  string `json:"phase"` // idle | starting | awaiting_code | verifying | done | error
	URL    string `json:"url,omitempty"`
	Error  string `json:"error,omitempty"`
	Output string `json:"output,omitempty"` // tail of terminal output for troubleshooting
}

type Flow struct {
	rt    *docker.Runtime
	image string

	mu     sync.Mutex
	state  State
	tty    *docker.TTY
	out    strings.Builder
	token  string
	cancel context.CancelFunc
}

func New(rt *docker.Runtime, image string) *Flow {
	return &Flow{rt: rt, image: image, state: State{Phase: "idle"}}
}

// cursorFwd is how Ink renders runs of spaces ("\x1b[3C" = 3 spaces).
var cursorFwd = regexp.MustCompile(`\x1b\[(\d*)C`)

func cleanOutput(raw string) string {
	raw = cursorFwd.ReplaceAllStringFunc(raw, func(m string) string {
		n, _ := strconv.Atoi(cursorFwd.FindStringSubmatch(m)[1])
		if n < 1 {
			n = 1
		}
		return strings.Repeat(" ", min(n, 200))
	})
	return ansiRe.ReplaceAllString(raw, "")
}

func (f *Flow) State() State {
	f.mu.Lock()
	defer f.mu.Unlock()
	s := f.state
	out := cleanOutput(f.out.String())
	if len(out) > 2000 {
		out = out[len(out)-2000:]
	}
	s.Output = out
	return s
}

func (f *Flow) set(fn func(s *State)) {
	f.mu.Lock()
	fn(&f.state)
	f.mu.Unlock()
}

// Start launches setup-token and waits until the login URL appears.
func (f *Flow) Start(ctx context.Context) (State, error) {
	f.Cancel()
	f.mu.Lock()
	f.state = State{Phase: "starting"}
	f.out.Reset()
	f.token = ""
	f.mu.Unlock()

	if !f.rt.ImageExists(ctx, f.image) {
		err := fmt.Errorf("agent image %q is not built yet", f.image)
		f.set(func(s *State) { s.Phase, s.Error = "error", err.Error() })
		return f.State(), err
	}
	bg, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	f.mu.Lock()
	f.cancel = cancel
	f.mu.Unlock()

	cid, err := f.rt.CreateUtility(bg, f.image, utilityName)
	if err != nil {
		cancel()
		f.set(func(s *State) { s.Phase, s.Error = "error", err.Error() })
		return f.State(), err
	}
	// wait for the entrypoint
	for i := 0; i < 20; i++ {
		if _, _, code, err := f.rt.Run(bg, cid, docker.ExecOpts{Cmd: []string{"test", "-f", "/tmp/orchestra-ready"}, User: "root"}); err == nil && code == 0 {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	tty, err := f.rt.ExecTTY(bg, cid, docker.ExecOpts{
		Cmd: []string{"claude", "setup-token"},
		Env: []string{"HOME=" + docker.AgentHome, "TERM=xterm-256color", "LANG=C.UTF-8", "BROWSER=/bin/true", "DISABLE_AUTOUPDATER=1"},
	}, 50, 1000) // very wide terminal so the URL and token are never wrapped
	if err != nil {
		cancel()
		f.set(func(s *State) { s.Phase, s.Error = "error", err.Error() })
		return f.State(), err
	}
	f.mu.Lock()
	f.tty = tty
	f.mu.Unlock()

	go func() {
		buf := make([]byte, 8192)
		for {
			n, err := tty.Reader.Read(buf)
			if n > 0 {
				f.mu.Lock()
				f.out.Write(buf[:n])
				clean := cleanOutput(f.out.String())
				if f.state.URL == "" {
					if u := urlRe.FindString(clean); u != "" {
						f.state.URL = u
						f.state.Phase = "awaiting_code"
					}
				}
				if t := tokenRe.FindString(clean); t != "" && f.token == "" {
					f.token = t
					f.state.Phase = "done"
				}
				f.mu.Unlock()
			}
			if err != nil {
				f.mu.Lock()
				if f.state.Phase != "done" && f.state.Phase != "error" {
					f.state.Phase = "error"
					f.state.Error = "claude setup-token exited unexpectedly"
				}
				f.mu.Unlock()
				return
			}
		}
	}()

	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		st := f.State()
		if st.Phase == "awaiting_code" || st.Phase == "error" {
			return st, nil
		}
		// some CLI versions ask to press Enter before printing the URL
		if strings.Contains(strings.ToLower(st.Output), "press enter") {
			_, _ = tty.Conn.Write([]byte("\r"))
		}
		time.Sleep(time.Second)
	}
	f.set(func(s *State) { s.Phase, s.Error = "error", "timed out waiting for the login URL" })
	return f.State(), errors.New("timeout")
}

// SubmitCode sends the authorization code and waits for the token.
func (f *Flow) SubmitCode(code string) (string, error) {
	f.mu.Lock()
	tty := f.tty
	f.mu.Unlock()
	if tty == nil {
		return "", errors.New("login flow is not running")
	}
	f.set(func(s *State) { s.Phase = "verifying" })
	code = strings.TrimSpace(code)
	_, _ = tty.Conn.Write([]byte(code))
	time.Sleep(300 * time.Millisecond)
	_, _ = tty.Conn.Write([]byte("\r"))
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		f.mu.Lock()
		tok := f.token
		phase := f.state.Phase
		f.mu.Unlock()
		if tok != "" {
			f.Cancel()
			f.set(func(s *State) { s.Phase = "done" })
			return tok, nil
		}
		if phase == "error" {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	st := f.State()
	f.set(func(s *State) { s.Phase, s.Error = "error", "no token received; check the code and try again" })
	return "", fmt.Errorf("no token received: %s", lastLines(st.Output, 5))
}

// Cancel stops the flow and removes the helper container.
func (f *Flow) Cancel() {
	f.mu.Lock()
	tty, cancel := f.tty, f.cancel
	f.tty, f.cancel = nil, nil
	f.mu.Unlock()
	if tty != nil {
		_ = tty.Conn.Close()
	}
	if cancel != nil {
		cancel()
	}
	ctx, c := context.WithTimeout(context.Background(), 20*time.Second)
	defer c()
	f.rt.RemoveByName(ctx, utilityName)
}

// Test runs a tiny prompt with the token to verify it works.
func (f *Flow) Test(ctx context.Context, token string) error {
	if !f.rt.ImageExists(ctx, f.image) {
		return fmt.Errorf("agent image %q is not built yet", f.image)
	}
	name := utilityName + "-test"
	cid, err := f.rt.CreateUtility(ctx, f.image, name)
	if err != nil {
		return err
	}
	defer f.rt.RemoveByName(context.Background(), name)
	for i := 0; i < 20; i++ {
		if _, _, code, err := f.rt.Run(ctx, cid, docker.ExecOpts{Cmd: []string{"test", "-f", "/tmp/orchestra-ready"}, User: "root"}); err == nil && code == 0 {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	out, stderr, code, err := f.rt.Run(ctx, cid, docker.ExecOpts{
		Cmd: []string{"claude", "-p", "Reply with exactly: OK", "--output-format", "json", "--max-turns", "1"},
		Env: []string{"HOME=" + docker.AgentHome, "CLAUDE_CODE_OAUTH_TOKEN=" + token, "DISABLE_AUTOUPDATER=1"},
	})
	if err != nil {
		return err
	}
	var res struct {
		IsError bool   `json:"is_error"`
		Result  string `json:"result"`
	}
	if jerr := json.Unmarshal([]byte(strings.TrimSpace(out)), &res); jerr != nil || code != 0 || res.IsError {
		msg := strings.TrimSpace(res.Result)
		if msg == "" {
			msg = strings.TrimSpace(stderr + "\n" + out)
		}
		return fmt.Errorf("token check failed: %s", lastLines(msg, 5))
	}
	return nil
}

func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}
