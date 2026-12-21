package telegram

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yank0vy3rdna/orchestra/internal/agent"
	"github.com/yank0vy3rdna/orchestra/internal/store"
)

// Bot connects Telegram forum topics to Orchestra sessions: one topic per
// session, messages in a topic become prompts, turn results are posted back.
type Bot struct {
	store *store.Store
	mgr   *agent.Manager
	log   *slog.Logger

	mu      sync.Mutex
	client  *Client
	me      *User
	cancel  context.CancelFunc
	pending map[string]string // key -> prompt text awaiting project choice
	later   []func()          // run after the current batch of updates (album captions)
	lastErr string

	richOff atomic.Bool // sendRichMessage is unavailable (old Bot API / rejected): use classic HTML
}

func NewBot(st *store.Store, mgr *agent.Manager, log *slog.Logger) *Bot {
	return &Bot{store: st, mgr: mgr, log: log, pending: map[string]string{}}
}

// Reload (re)starts polling with the currently configured token.
func (b *Bot) Reload() {
	b.mu.Lock()
	if b.cancel != nil {
		b.cancel()
		b.cancel = nil
	}
	b.client, b.me = nil, nil
	token := b.store.Get(store.KeyTGBotToken)
	if token == "" {
		b.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	b.cancel = cancel
	c := NewClient(token)
	b.client = c
	b.mu.Unlock()
	go b.loop(ctx, c)
}

func (b *Bot) Stop() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.cancel != nil {
		b.cancel()
	}
}

type Status struct {
	Configured  bool   `json:"configured"`
	Running     bool   `json:"running"`
	BotUsername string `json:"bot_username"`
	ChatID      int64  `json:"chat_id"`
	ChatTitle   string `json:"chat_title"`
	Bound       bool   `json:"bound"`
	BindCode    string `json:"bind_code,omitempty"`
	Error       string `json:"error,omitempty"`
}

func (b *Bot) Status() Status {
	b.mu.Lock()
	defer b.mu.Unlock()
	s := Status{
		Configured:  b.store.Has(store.KeyTGBotToken),
		Running:     b.me != nil,
		BotUsername: b.store.Get(store.KeyTGBotUsername),
		ChatID:      b.store.GetInt64(store.KeyTGChatID),
		ChatTitle:   b.store.Get(store.KeyTGChatTitle),
		BindCode:    b.store.Get(store.KeyTGBindCode),
		Error:       b.lastErr,
	}
	s.Bound = s.ChatID != 0
	return s
}

func (b *Bot) active() (*Client, int64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.client == nil || b.me == nil {
		return nil, 0
	}
	return b.client, b.store.GetInt64(store.KeyTGChatID)
}

func (b *Bot) loop(ctx context.Context, c *Client) {
	for {
		me, err := c.GetMe(ctx)
		if err == nil {
			b.mu.Lock()
			b.me, b.lastErr = me, ""
			b.mu.Unlock()
			_ = b.store.Set(store.KeyTGBotUsername, me.Username)
			break
		}
		b.mu.Lock()
		b.lastErr = err.Error()
		b.mu.Unlock()
		b.log.Error("telegram getMe", "err", err)
		select {
		case <-ctx.Done():
			return
		case <-time.After(30 * time.Second):
		}
	}
	b.setCommands(ctx, c)
	var offset int64
	for {
		if ctx.Err() != nil {
			return
		}
		updates, err := c.GetUpdates(ctx, offset)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			var apiErr *APIError
			if errors.As(err, &apiErr) && apiErr.Code == 409 {
				b.setErr("another process is polling this bot (409 conflict)")
			}
			b.log.Warn("telegram getUpdates", "err", err)
			time.Sleep(5 * time.Second)
			continue
		}
		for _, u := range updates {
			offset = u.UpdateID + 1
			func() {
				defer func() {
					if r := recover(); r != nil {
						b.log.Error("telegram handler panic", "panic", r)
					}
				}()
				if u.Message != nil {
					b.onMessage(ctx, c, u.Message)
				} else if u.CallbackQuery != nil {
					b.onCallback(ctx, c, u.CallbackQuery)
				}
			}()
		}
		// album: files arrive as separate messages in one batch; prompts from
		// captions run after all files are stored
		later := b.later
		b.later = nil
		for _, fn := range later {
			fn()
		}
	}
}

func (b *Bot) setErr(e string) {
	b.mu.Lock()
	b.lastErr = e
	b.mu.Unlock()
}

func (b *Bot) setCommands(ctx context.Context, c *Client) {
	t := b.tr()
	_ = c.SetCommands(ctx, []BotCommand{
		{"sessions", t.cmdSessions}, {"new", t.cmdNew}, {"stop", t.cmdStop},
		{"status", t.cmdStatus}, {"clear", t.cmdClear}, {"help", t.cmdHelp},
	})
}

func (b *Bot) tr() texts {
	if b.store.Get(store.KeyLocale) == "ru" {
		return ru
	}
	return en
}

func (b *Bot) authorized(m *Message) bool {
	chatID := b.store.GetInt64(store.KeyTGChatID)
	owner := b.store.GetInt64(store.KeyTGOwnerID)
	return chatID != 0 && m.Chat.ID == chatID && m.From != nil && m.From.ID == owner
}

func parseCommand(text, botName string) (cmd, args string) {
	if !strings.HasPrefix(text, "/") {
		return "", text
	}
	parts := strings.SplitN(text, " ", 2)
	cmd = strings.TrimPrefix(parts[0], "/")
	if i := strings.Index(cmd, "@"); i >= 0 {
		if !strings.EqualFold(cmd[i+1:], botName) {
			return "", ""
		}
		cmd = cmd[:i]
	}
	if len(parts) > 1 {
		args = strings.TrimSpace(parts[1])
	}
	return strings.ToLower(cmd), args
}

func (b *Bot) onMessage(ctx context.Context, c *Client, m *Message) {
	text := m.Text
	if text == "" {
		text = m.Caption
	}
	att, attName := m.Attachment()
	if (text == "" && att == nil) || m.From == nil || m.From.IsBot {
		return
	}
	b.mu.Lock()
	botName := ""
	if b.me != nil {
		botName = b.me.Username
	}
	b.mu.Unlock()
	cmd, args := parseCommand(text, botName)
	t := b.tr()
	thread := int64(0)
	if m.IsTopicMessage {
		thread = m.MessageThreadID
	}
	reply := func(s string) { _, _ = c.Send(ctx, m.Chat.ID, s, SendOpts{ThreadID: thread, HTML: true}) }

	if cmd == "bind" {
		b.bind(ctx, c, m, args, reply)
		return
	}
	if !b.authorized(m) {
		if m.Chat.Type == "private" {
			reply(t.notAuthorized)
		}
		return
	}

	var sess *store.Session
	if thread > 0 {
		if s, err := b.store.SessionByThread(thread); err == nil {
			sess = s
		}
	}

	if att != nil {
		if sess == nil {
			reply(t.filesInTopic)
			return
		}
		if att.FileSize > MaxDownload {
			reply(fmt.Sprintf(t.fileTooLarge, html.EscapeString(attName)))
			return
		}
		body, err := c.Download(ctx, att.FileID)
		if err != nil {
			reply("❌ " + html.EscapeString(err.Error()))
			return
		}
		u, err := b.mgr.AddUpload(sess.ID, attName, "telegram", body, MaxDownload)
		body.Close()
		if err != nil {
			reply("❌ " + html.EscapeString(err.Error()))
			return
		}
		if strings.TrimSpace(text) == "" {
			if m.MediaGroupID == "" {
				reply(fmt.Sprintf(t.fileSaved, html.EscapeString(agent.UploadsDir+"/"+u.Name)))
			} else {
				_ = c.React(ctx, m.Chat.ID, m.MessageID, "👌")
			}
			return
		}
		if m.MediaGroupID != "" {
			msg, caption, sid := *m, text, sess.ID
			b.later = append(b.later, func() { b.enqueueFromTelegram(ctx, c, &msg, sid, caption, reply) })
			return
		}
		b.enqueueFromTelegram(ctx, c, m, sess.ID, text, reply)
		return
	}

	switch cmd {
	case "start", "help":
		reply(t.help)
	case "sessions":
		b.listSessions(ctx, c, m.Chat.ID, thread)
	case "new":
		b.askProject(ctx, c, m.Chat.ID, thread, args)
	case "stop":
		if sess == nil {
			reply(t.notInSession)
		} else if b.mgr.Interrupt(sess.ID) {
			reply(t.interrupted)
		} else {
			reply(t.nothingRunning)
		}
	case "clear":
		if sess == nil {
			reply(t.notInSession)
		} else {
			n, _ := b.mgr.ClearQueue(sess.ID)
			reply(fmt.Sprintf(t.queueCleared, n))
		}
	case "status":
		if sess == nil {
			reply(t.notInSession)
		} else {
			reply(b.sessionLine(sess, false))
		}
	case "":
		if sess == nil {
			if thread == 0 {
				reply(t.useTopics)
			}
			return
		}
		b.enqueueFromTelegram(ctx, c, m, sess.ID, args, reply)
	default:
		reply(t.unknownCommand)
	}
}

func (b *Bot) bind(ctx context.Context, c *Client, m *Message, code string, reply func(string)) {
	t := b.tr()
	want := b.store.Get(store.KeyTGBindCode)
	if want == "" || !strings.EqualFold(strings.TrimSpace(code), want) {
		reply(t.bindBadCode)
		return
	}
	if m.Chat.Type != "supergroup" || !m.Chat.IsForum {
		reply(t.bindNeedForum)
		return
	}
	_ = b.store.Set(store.KeyTGChatID, strconv.FormatInt(m.Chat.ID, 10))
	_ = b.store.Set(store.KeyTGChatTitle, m.Chat.Title)
	_ = b.store.Set(store.KeyTGOwnerID, strconv.FormatInt(m.From.ID, 10))
	_ = b.store.Set(store.KeyTGBindCode, "")
	reply(t.bindOK)
	// probe topic permissions right away
	if id, err := c.CreateTopic(ctx, m.Chat.ID, "Orchestra ✓"); err != nil {
		reply(t.bindNoTopicRights + "\n<code>" + html.EscapeString(err.Error()) + "</code>")
	} else {
		_ = c.DeleteTopic(ctx, m.Chat.ID, id)
	}
}

func (b *Bot) topicLink(chatID, thread int64) string {
	s := strconv.FormatInt(chatID, 10)
	s = strings.TrimPrefix(s, "-100")
	return fmt.Sprintf("https://t.me/c/%s/%d", s, thread)
}

func (b *Bot) webLink(sessionID int64) string {
	u := strings.TrimRight(b.store.Get(store.KeyPublicURL), "/")
	if u == "" {
		return ""
	}
	return fmt.Sprintf("%s/session/?id=%d", u, sessionID)
}

func statusEmoji(s *store.Session) string {
	switch s.Status {
	case store.StatusWorking:
		return "⏳"
	case store.StatusProvisioning:
		return "🛠"
	case store.StatusFailed:
		return "❌"
	}
	if s.ContainerState == store.ContainerRunning {
		return "🟢"
	}
	return "💤"
}

func (b *Bot) sessionLine(s *store.Session, link bool) string {
	t := b.tr()
	title := html.EscapeString(s.Title)
	if link && s.TGThreadID > 0 {
		title = `<a href="` + b.topicLink(b.store.GetInt64(store.KeyTGChatID), s.TGThreadID) + `">` + title + "</a>"
	}
	line := fmt.Sprintf("%s <b>#%d</b> %s · <i>%s</i>", statusEmoji(s), s.ID, title, html.EscapeString(s.ProjectName))
	if s.QueuedPrompts > 0 {
		line += fmt.Sprintf(" · 📥%d", s.QueuedPrompts)
	}
	if !link {
		line += "\n" + t.statusNames[s.Status]
		if s.PRURL != "" {
			line += "\nPR: " + html.EscapeString(s.PRURL)
		}
	}
	return line
}

func (b *Bot) listSessions(ctx context.Context, c *Client, chatID, thread int64) {
	t := b.tr()
	sessions, err := b.store.ListSessions(0)
	if err != nil {
		return
	}
	if len(sessions) == 0 {
		_, _ = c.Send(ctx, chatID, t.noSessions, SendOpts{ThreadID: thread, HTML: true})
		return
	}
	var lines []string
	for i, s := range sessions {
		if i >= 30 {
			break
		}
		lines = append(lines, b.sessionLine(s, true))
	}
	_, _ = c.Send(ctx, chatID, "<b>"+t.sessionsTitle+"</b>\n\n"+strings.Join(lines, "\n"), SendOpts{ThreadID: thread, HTML: true})
}

func (b *Bot) askProject(ctx context.Context, c *Client, chatID, thread int64, prompt string) {
	t := b.tr()
	projects, err := b.store.ListProjects()
	if err != nil || len(projects) == 0 {
		_, _ = c.Send(ctx, chatID, t.noProjects, SendOpts{ThreadID: thread, HTML: true})
		return
	}
	key := strconv.FormatInt(time.Now().UnixNano()%1e9, 36)
	b.mu.Lock()
	b.pending[key] = prompt
	b.mu.Unlock()
	kb := &Keyboard{}
	for _, p := range projects {
		kb.InlineKeyboard = append(kb.InlineKeyboard, []InlineButton{{Text: p.Name, CallbackData: fmt.Sprintf("new:%d:%s", p.ID, key)}})
	}
	_, _ = c.Send(ctx, chatID, t.chooseProject, SendOpts{ThreadID: thread, HTML: true, Keyboard: kb})
}

func (b *Bot) onCallback(ctx context.Context, c *Client, q *CallbackQuery) {
	if q.Message == nil {
		return
	}
	fake := &Message{Chat: q.Message.Chat, From: &q.From}
	if !b.authorized(fake) {
		_ = c.AnswerCallback(ctx, q.ID, "⛔")
		return
	}
	t := b.tr()
	parts := strings.Split(q.Data, ":")
	if len(parts) == 3 && parts[0] == "new" {
		pid, _ := strconv.ParseInt(parts[1], 10, 64)
		b.mu.Lock()
		prompt, ok := b.pending[parts[2]]
		delete(b.pending, parts[2])
		b.mu.Unlock()
		if !ok {
			_ = c.AnswerCallback(ctx, q.ID, t.expired)
			return
		}
		s, err := b.mgr.CreateSession(pid, "", prompt, "telegram")
		if err != nil {
			_ = c.AnswerCallback(ctx, q.ID, err.Error())
			return
		}
		_ = c.AnswerCallback(ctx, q.ID, "✅")
		_ = c.EditText(ctx, q.Message.Chat.ID, q.Message.MessageID, fmt.Sprintf(t.sessionCreated, s.ID, html.EscapeString(s.ProjectName)), true, nil)
	}
}

// ---------------------------------------------------------------- agent.Notifier

func (b *Bot) SessionCreated(s *store.Session) {
	c, chatID := b.active()
	if c == nil || chatID == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	name := fmt.Sprintf("#%d %s · %s", s.ID, s.ProjectName, s.Title)
	if r := []rune(name); len(r) > 120 {
		name = string(r[:117]) + "…"
	}
	thread, err := c.CreateTopic(ctx, chatID, name)
	if err != nil {
		b.log.Error("telegram create topic", "err", err)
		b.setErr("create topic: " + err.Error())
		return
	}
	b.mgr.SetTelegramThread(s.ID, thread)
	t := b.tr()
	text := fmt.Sprintf(t.topicIntro, s.ID, html.EscapeString(s.ProjectName), html.EscapeString(s.Title))
	var kb *Keyboard
	if u := b.webLink(s.ID); u != "" {
		kb = &Keyboard{InlineKeyboard: [][]InlineButton{{{Text: t.openWeb, URL: u}}}}
	}
	_, _ = c.Send(ctx, chatID, text, SendOpts{ThreadID: thread, HTML: true, Keyboard: kb})
}

func (b *Bot) TurnStarted(s *store.Session, p *store.Prompt, resumedAfter string) {
	c, chatID := b.activeWait(time.Minute)
	if c == nil || chatID == 0 || s.TGThreadID == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if p.Resume {
		t := b.tr()
		msg := t.resumed
		if resumedAfter == "limit" {
			msg = t.resumedLimit
		}
		_, _ = c.Send(ctx, chatID, msg, SendOpts{ThreadID: s.TGThreadID, HTML: true})
	} else if p.Source != "telegram" {
		// mirror prompts sent from the web so the topic has the full history
		t := b.tr()
		text := p.Text
		if r := []rune(text); len(r) > 3000 {
			text = string(r[:3000]) + "…"
		}
		_, _ = c.Send(ctx, chatID, t.fromWeb+"\n"+html.EscapeString(text), SendOpts{ThreadID: s.TGThreadID, HTML: true})
	}
	_ = c.ChatAction(ctx, chatID, s.TGThreadID, "typing")
}

func (b *Bot) TurnFinished(s *store.Session, r agent.TurnResult) {
	c, chatID := b.active()
	if c == nil || chatID == 0 || s.TGThreadID == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	t := b.tr()
	head := "✅ " + t.done
	switch {
	case r.Cancelled:
		head = "⏹ " + t.cancelled
	case r.IsError:
		head = "❌ " + t.failed
	}
	var meta []string
	if r.Duration > 0 {
		meta = append(meta, (time.Duration(r.Duration) * time.Millisecond).Round(time.Second).String())
	}
	if r.NumTurns > 0 {
		meta = append(meta, fmt.Sprintf(t.steps, r.NumTurns))
	}
	if len(meta) > 0 {
		head += " · " + strings.Join(meta, " · ")
	}
	if r.EarlierText != "" && !b.sendRich(ctx, c, chatID, s.TGThreadID, "**"+t.earlier+"**\n\n"+r.EarlierText, nil) {
		for i, ch := range MarkdownChunks(r.EarlierText) {
			if i == 0 {
				ch = "<b>" + t.earlier + "</b>\n\n" + ch
			}
			if _, err := c.Send(ctx, chatID, ch, SendOpts{ThreadID: s.TGThreadID, HTML: true}); err != nil {
				_, _ = c.Send(ctx, chatID, r.EarlierText, SendOpts{ThreadID: s.TGThreadID})
				break
			}
		}
	}
	chunks := MarkdownChunks(r.Text)
	if len(chunks) == 0 {
		chunks = []string{""}
	}
	chunks[0] = "<b>" + head + "</b>\n\n" + chunks[0]
	var rows [][]InlineButton
	for _, p := range b.mgr.Previews(s.ID) {
		label := t.openPreview
		if p.Name != "" {
			label += " · " + p.Name
		} else {
			label += fmt.Sprintf(" · :%d", p.Port)
		}
		rows = append(rows, []InlineButton{{Text: label, URL: p.URL}})
	}
	var row []InlineButton
	if r.PRURL != "" {
		row = append(row, InlineButton{Text: t.openPR, URL: r.PRURL})
	}
	if u := b.webLink(s.ID); u != "" {
		row = append(row, InlineButton{Text: t.openWeb, URL: u})
	}
	if len(row) > 0 {
		rows = append(rows, row)
	}
	// screenshots first, so the text with the buttons ends the conversation
	if len(r.Images) > 0 {
		var photos []Photo
		for _, id := range r.Images {
			if data, err := os.ReadFile(b.mgr.ImagePath(s.ID, id)); err == nil {
				photos = append(photos, Photo{Name: fmt.Sprintf("%d.png", id), Data: data})
			}
			if len(photos) == 10 {
				break
			}
		}
		if err := c.SendPhotos(ctx, chatID, s.TGThreadID, photos, ""); err != nil {
			b.log.Warn("telegram send photos", "err", err)
		}
	}
	var kb *Keyboard
	if len(rows) > 0 {
		kb = &Keyboard{InlineKeyboard: rows}
	}
	if b.sendRich(ctx, c, chatID, s.TGThreadID, "**"+head+"**\n\n"+r.Text, kb) {
		return
	}
	for i, ch := range chunks {
		o := SendOpts{ThreadID: s.TGThreadID, HTML: true}
		if i == len(chunks)-1 && len(rows) > 0 {
			o.Keyboard = &Keyboard{InlineKeyboard: rows}
		}
		if _, err := c.Send(ctx, chatID, ch, o); err != nil {
			// fall back to plain text if Telegram rejects our HTML
			o.HTML = false
			plain := strings.NewReplacer("<b>", "", "</b>", "").Replace(ch)
			if i == 0 {
				plain = head + "\n\n" + r.Text
				for j, pc := range PlainChunks(plain) {
					oo := o
					if j > 0 {
						oo.Keyboard = nil
					}
					_, _ = c.Send(ctx, chatID, pc, oo)
				}
				return
			}
			_, _ = c.Send(ctx, chatID, plain, o)
		}
	}
}

// NewBindCode generates a one-time code for /bind.
func (b *Bot) NewBindCode() string {
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	buf := make([]byte, 8)
	_, _ = rand.Read(buf)
	for i := range buf {
		buf[i] = alphabet[int(buf[i])%len(alphabet)]
	}
	code := string(buf)
	_ = b.store.Set(store.KeyTGBindCode, code)
	return code
}

// TestToken validates a bot token without saving it.
func TestToken(ctx context.Context, token string) (*User, error) {
	return NewClient(token).GetMe(ctx)
}

func (b *Bot) enqueueFromTelegram(ctx context.Context, c *Client, m *Message, sessionID int64, text string, reply func(string)) {
	t := b.tr()
	sess, err := b.store.GetSession(sessionID)
	if err != nil {
		return
	}
	wasBusy := sess.Status != store.StatusReady || sess.QueuedPrompts > 0
	if _, err := b.mgr.Enqueue(sess.ID, text, "telegram"); err != nil {
		reply("❌ " + html.EscapeString(err.Error()))
		return
	}
	if wasBusy {
		reply(fmt.Sprintf(t.queued, sess.QueuedPrompts+1))
	} else {
		_ = c.React(ctx, m.Chat.ID, m.MessageID, "👀")
	}
}

// activeWait waits for the bot to finish starting (used right after an
// Orchestra restart, when notifications fire before getMe completed).
func (b *Bot) activeWait(timeout time.Duration) (*Client, int64) {
	deadline := time.Now().Add(timeout)
	for {
		c, chat := b.active()
		if c != nil || time.Now().After(deadline) || !b.store.Has(store.KeyTGBotToken) {
			return c, chat
		}
		time.Sleep(time.Second)
	}
}

func (b *Bot) TurnPaused(s *store.Session, reason string, until time.Time, attempt int, detail string) {
	c, chatID := b.activeWait(time.Minute)
	if c == nil || chatID == 0 || s.TGThreadID == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	t := b.tr()
	wait := time.Until(until).Round(time.Minute)
	var text string
	if reason == "limit" {
		text = fmt.Sprintf(t.pausedLimit, until.UTC().Format("15:04"), fmtWait(wait, t), html.EscapeString(detail))
	} else {
		text = fmt.Sprintf(t.pausedRetry, fmtWait(wait, t), attempt, agent.MaxAttempts-1, html.EscapeString(detail))
	}
	_, _ = c.Send(ctx, chatID, text, SendOpts{ThreadID: s.TGThreadID, HTML: true})
}

func (b *Bot) TurnInterrupted(s *store.Session) {
	c, chatID := b.activeWait(time.Minute)
	if c == nil || chatID == 0 || s.TGThreadID == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_, _ = c.Send(ctx, chatID, b.tr().interrupted2, SendOpts{ThreadID: s.TGThreadID, HTML: true})
}

func (b *Bot) ContextCompacted(s *store.Session, trigger string, pre, post int) {
	c, chatID := b.active()
	if c == nil || chatID == 0 || s.TGThreadID == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	tok := func(n int) string {
		if n <= 0 {
			return "?"
		}
		return fmt.Sprintf("%dk", (n+500)/1000)
	}
	msg := fmt.Sprintf(b.tr().compacted, html.EscapeString(trigger), tok(pre), tok(post))
	_, _ = c.Send(ctx, chatID, msg, SendOpts{ThreadID: s.TGThreadID, HTML: true})
}

// sendRich posts markdown as Rich Message(s) (real tables etc.). It reports
// false when nothing was sent, so the caller can fall back to classic HTML.
func (b *Bot) sendRich(ctx context.Context, c *Client, chatID, thread int64, md string, kb *Keyboard) bool {
	if b.richOff.Load() {
		return false
	}
	chunks := RichChunks(md)
	for i, ch := range chunks {
		o := SendOpts{ThreadID: thread}
		if i == len(chunks)-1 {
			o.Keyboard = kb
		}
		if _, err := c.SendRich(ctx, chatID, ch, o); err != nil {
			b.log.Warn("telegram rich message", "err", err)
			var ae *APIError
			if errors.As(err, &ae) && (ae.Code == 404 || strings.Contains(strings.ToLower(ae.Description), "method")) {
				b.richOff.Store(true)
			}
			if i == 0 {
				return false
			}
			// part of the text is already out: finish in classic mode
			for _, rest := range chunks[i:] {
				_, _ = c.Send(ctx, chatID, rest, SendOpts{ThreadID: thread})
			}
			return true
		}
	}
	return true
}

func fmtWait(d time.Duration, t texts) string {
	if d < time.Minute {
		d = time.Minute
	}
	h, m := int(d.Hours()), int(d.Minutes())%60
	if h > 0 {
		return fmt.Sprintf(t.waitHM, h, m)
	}
	return fmt.Sprintf(t.waitM, m)
}
