// Package telegram implements the Orchestra Telegram bot (forum topics per session).
package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

type Client struct {
	token string
	http  *http.Client
}

func NewClient(token string) *Client {
	return &Client{token: token, http: &http.Client{Timeout: 70 * time.Second}}
}

type apiResp struct {
	OK          bool            `json:"ok"`
	Result      json.RawMessage `json:"result"`
	Description string          `json:"description"`
	ErrorCode   int             `json:"error_code"`
	Parameters  *struct {
		RetryAfter int `json:"retry_after"`
	} `json:"parameters"`
}

type APIError struct {
	Code        int
	Description string
}

func (e *APIError) Error() string { return fmt.Sprintf("telegram: %d %s", e.Code, e.Description) }

func (c *Client) call(ctx context.Context, method string, params any, out any) error {
	body, _ := json.Marshal(params)
	for attempt := 0; attempt < 3; attempt++ {
		req, err := http.NewRequestWithContext(ctx, "POST", "https://api.telegram.org/bot"+c.token+"/"+method, bytes.NewReader(body))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := c.http.Do(req)
		if err != nil {
			return err
		}
		var r apiResp
		err = json.NewDecoder(resp.Body).Decode(&r)
		resp.Body.Close()
		if err != nil {
			return err
		}
		if !r.OK {
			if r.ErrorCode == 429 && r.Parameters != nil && r.Parameters.RetryAfter > 0 {
				select {
				case <-time.After(time.Duration(r.Parameters.RetryAfter) * time.Second):
					continue
				case <-ctx.Done():
					return ctx.Err()
				}
			}
			return &APIError{Code: r.ErrorCode, Description: r.Description}
		}
		if out != nil {
			return json.Unmarshal(r.Result, out)
		}
		return nil
	}
	return fmt.Errorf("telegram: %s: too many retries", method)
}

type User struct {
	ID        int64  `json:"id"`
	IsBot     bool   `json:"is_bot"`
	FirstName string `json:"first_name"`
	Username  string `json:"username"`
}

type Chat struct {
	ID      int64  `json:"id"`
	Type    string `json:"type"`
	Title   string `json:"title"`
	IsForum bool   `json:"is_forum"`
}

type Message struct {
	MessageID       int64    `json:"message_id"`
	MessageThreadID int64    `json:"message_thread_id"`
	IsTopicMessage  bool     `json:"is_topic_message"`
	From            *User    `json:"from"`
	Chat            Chat     `json:"chat"`
	Text            string   `json:"text"`
	Caption         string   `json:"caption"`
	ReplyToMessage  *Message `json:"reply_to_message"`
}

type CallbackQuery struct {
	ID      string   `json:"id"`
	From    User     `json:"from"`
	Message *Message `json:"message"`
	Data    string   `json:"data"`
}

type Update struct {
	UpdateID      int64          `json:"update_id"`
	Message       *Message       `json:"message"`
	CallbackQuery *CallbackQuery `json:"callback_query"`
}

type InlineButton struct {
	Text         string `json:"text"`
	CallbackData string `json:"callback_data,omitempty"`
	URL          string `json:"url,omitempty"`
}

type Keyboard struct {
	InlineKeyboard [][]InlineButton `json:"inline_keyboard"`
}

func (c *Client) GetMe(ctx context.Context) (*User, error) {
	var u User
	return &u, c.call(ctx, "getMe", map[string]any{}, &u)
}

func (c *Client) GetUpdates(ctx context.Context, offset int64) ([]Update, error) {
	var u []Update
	err := c.call(ctx, "getUpdates", map[string]any{
		"offset": offset, "timeout": 50, "allowed_updates": []string{"message", "callback_query"},
	}, &u)
	return u, err
}

type SendOpts struct {
	ThreadID int64
	HTML     bool
	Keyboard *Keyboard
	ReplyTo  int64
}

func (c *Client) Send(ctx context.Context, chatID int64, text string, o SendOpts) (*Message, error) {
	p := map[string]any{"chat_id": chatID, "text": text, "link_preview_options": map[string]bool{"is_disabled": true}}
	if o.ThreadID > 0 {
		p["message_thread_id"] = o.ThreadID
	}
	if o.HTML {
		p["parse_mode"] = "HTML"
	}
	if o.Keyboard != nil {
		p["reply_markup"] = o.Keyboard
	}
	if o.ReplyTo > 0 {
		p["reply_parameters"] = map[string]any{"message_id": o.ReplyTo, "allow_sending_without_reply": true}
	}
	var m Message
	return &m, c.call(ctx, "sendMessage", p, &m)
}

func (c *Client) EditText(ctx context.Context, chatID, msgID int64, text string, html bool, kb *Keyboard) error {
	p := map[string]any{"chat_id": chatID, "message_id": msgID, "text": text}
	if html {
		p["parse_mode"] = "HTML"
	}
	if kb != nil {
		p["reply_markup"] = kb
	}
	return c.call(ctx, "editMessageText", p, nil)
}

func (c *Client) AnswerCallback(ctx context.Context, id, text string) error {
	return c.call(ctx, "answerCallbackQuery", map[string]any{"callback_query_id": id, "text": text}, nil)
}

func (c *Client) CreateTopic(ctx context.Context, chatID int64, name string) (int64, error) {
	var r struct {
		MessageThreadID int64 `json:"message_thread_id"`
	}
	err := c.call(ctx, "createForumTopic", map[string]any{"chat_id": chatID, "name": name}, &r)
	return r.MessageThreadID, err
}

func (c *Client) EditTopic(ctx context.Context, chatID, threadID int64, name string) error {
	return c.call(ctx, "editForumTopic", map[string]any{"chat_id": chatID, "message_thread_id": threadID, "name": name}, nil)
}

func (c *Client) DeleteTopic(ctx context.Context, chatID, threadID int64) error {
	return c.call(ctx, "deleteForumTopic", map[string]any{"chat_id": chatID, "message_thread_id": threadID}, nil)
}

func (c *Client) ChatAction(ctx context.Context, chatID, threadID int64, action string) error {
	p := map[string]any{"chat_id": chatID, "action": action}
	if threadID > 0 {
		p["message_thread_id"] = threadID
	}
	return c.call(ctx, "sendChatAction", p, nil)
}

func (c *Client) React(ctx context.Context, chatID, msgID int64, emoji string) error {
	return c.call(ctx, "setMessageReaction", map[string]any{
		"chat_id": chatID, "message_id": msgID,
		"reaction": []map[string]string{{"type": "emoji", "emoji": emoji}},
	}, nil)
}

type BotCommand struct {
	Command     string `json:"command"`
	Description string `json:"description"`
}

func (c *Client) SetCommands(ctx context.Context, cmds []BotCommand) error {
	return c.call(ctx, "setMyCommands", map[string]any{"commands": cmds}, nil)
}
