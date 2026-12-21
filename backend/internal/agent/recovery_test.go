package agent

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestClassify(t *testing.T) {
	cases := []struct {
		res  TurnResult
		err  error
		want Outcome
	}{
		{TurnResult{Text: "You've hit your 5-hour limit · resets 10:40pm (UTC)", IsError: true}, nil, OutcomeLimit},
		{TurnResult{Text: "Claude usage limit reached. Your limit will reset at 3pm", IsError: true}, nil, OutcomeLimit},
		{TurnResult{Text: "API Error: 529 Overloaded", IsError: true}, nil, OutcomeTransient},
		{TurnResult{Text: "API Error: Connection error.", IsError: true}, nil, OutcomeTransient},
		{TurnResult{}, errors.New("claude exited with code 1: fetch failed"), OutcomeTransient},
		{TurnResult{Text: "Failed to authenticate. API Error: 401 OAuth access token is invalid.", IsError: true}, nil, OutcomeDone},
		{TurnResult{Text: "Done, PR: https://github.com/a/b/pull/1"}, nil, OutcomeDone},
		{TurnResult{Text: "Interrupted", IsError: true, Cancelled: true}, nil, OutcomeDone},
		{TurnResult{}, ErrNoClaudeLogin, OutcomeDone},
		// the agent mentioning a timeout in a successful answer is not an error
		{TurnResult{Text: "Fixed the request timed out bug"}, nil, OutcomeDone},
	}
	for i, c := range cases {
		if got := classify(c.res, c.err); got != c.want {
			t.Errorf("case %d (%q): got %v want %v", i, c.res.Text, got, c.want)
		}
	}
}

func TestParseReset(t *testing.T) {
	now := time.Date(2026, 12, 6, 18, 0, 0, 0, time.UTC)
	cases := map[string]time.Time{
		"You've hit your 5-hour limit · resets 10:40pm (UTC)": time.Date(2026, 12, 6, 22, 40, 0, 0, time.UTC),
		"limit · resets 3am (UTC)":                            time.Date(2026, 12, 7, 3, 0, 0, 0, time.UTC),
		"weekly limit · resets Dec 8, 10am (UTC)":             time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC),
		"resets 12pm": time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC),
	}
	for in, want := range cases {
		got, ok := parseReset(in, now)
		if !ok || !got.Equal(want) {
			t.Errorf("%q: got %v %v want %v", in, got, ok, want)
		}
	}
	msk, _ := time.LoadLocation("Europe/Moscow")
	got, ok := parseReset("resets 1am (Europe/Moscow)", now) // now = 21:00 MSK
	if !ok || !got.Equal(time.Date(2026, 12, 7, 1, 0, 0, 0, msk)) {
		t.Errorf("tz: %v %v", got, ok)
	}
	if _, ok := parseReset("no time here", now); ok {
		t.Error("expected no match")
	}
	if w := limitWait("garbage", now); w.Sub(now) != 30*time.Minute {
		t.Errorf("fallback wait: %v", w.Sub(now))
	}
}

func TestEarlierText(t *testing.T) {
	long := strings.Repeat("план ", 200) // 1000 chars
	cases := []struct {
		name, final, longest string
		want                 bool
	}{
		{"short follow-up after long answer", "Жду ответа.", long, true},
		{"same text", long, long, false},
		{"no earlier text", "ok", "", false},
		{"earlier text too short", "ok", "short message", false},
		{"final is comparable", strings.Repeat("x", 500), long, false},
	}
	for _, c := range cases {
		if got := earlierText(c.final, c.longest) != ""; got != c.want {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
	}
}
