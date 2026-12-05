package agent

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Outcome of a turn, deciding whether Orchestra retries it on its own.
type Outcome int

const (
	OutcomeDone      Outcome = iota // finished (successfully or with a real error)
	OutcomeLimit                    // subscription usage limit: wait for the reset
	OutcomeTransient                // network / API hiccup: retry with backoff
)

const MaxAttempts = 5

var (
	limitRe = regexp.MustCompile(`(?i)(hit your .{0,30}limit|usage limit reached|limit reached.{0,20}resets|rate[_ ]limit_?error|out of (extra )?usage)`)
	// "resets 10:40pm (UTC)", "resets Dec 8, 10am (Europe/Moscow)", "resets at 3am"
	resetRe     = regexp.MustCompile(`(?i)resets?\s+(?:at\s+)?(?:([A-Z][a-z]{2})\w*\s+(\d{1,2}),?\s+(?:at\s+)?)?(\d{1,2})(?::(\d{2}))?\s*(am|pm)?(?:\s*\(([^)]+)\))?`)
	transientRe = regexp.MustCompile(`(?i)(api error: (5\d\d|429|connection)|overloaded|connection (error|reset|refused)|econnreset|etimedout|eai_again|enotfound|socket hang up|fetch failed|network|request timed out|timed? ?out|internal server error|bad gateway|service unavailable|gateway timeout|stream (closed|ended|error)|exited with code (137|143))`)
)

// classify decides what to do with a finished turn.
func classify(res TurnResult, err error) Outcome {
	if res.Cancelled {
		return OutcomeDone
	}
	text := res.Text
	if err != nil {
		text += " " + err.Error()
	}
	if (res.IsError || err != nil) && limitRe.MatchString(text) {
		return OutcomeLimit
	}
	if err != nil && err != ErrNoClaudeLogin {
		return OutcomeTransient // exec/docker failures, claude crashing without a result
	}
	if res.IsError && transientRe.MatchString(text) {
		return OutcomeTransient
	}
	return OutcomeDone
}

// parseReset extracts the limit reset time from Claude's message.
func parseReset(text string, now time.Time) (time.Time, bool) {
	m := resetRe.FindStringSubmatch(text)
	if m == nil {
		return time.Time{}, false
	}
	loc := time.UTC
	if m[6] != "" {
		if l, err := time.LoadLocation(strings.TrimSpace(m[6])); err == nil {
			loc = l
		}
	}
	hour, _ := strconv.Atoi(m[3])
	minute, _ := strconv.Atoi(m[4])
	switch strings.ToLower(m[5]) {
	case "pm":
		if hour < 12 {
			hour += 12
		}
	case "am":
		if hour == 12 {
			hour = 0
		}
	}
	if hour > 23 || minute > 59 {
		return time.Time{}, false
	}
	n := now.In(loc)
	year, month, day := n.Date()
	if m[1] != "" {
		mon, err := time.Parse("Jan", m[1][:1]+strings.ToLower(m[1][1:3]))
		if err != nil {
			return time.Time{}, false
		}
		month = mon.Month()
		day, _ = strconv.Atoi(m[2])
	}
	t := time.Date(year, month, day, hour, minute, 0, 0, loc)
	for t.Before(now) {
		if m[1] != "" {
			t = t.AddDate(1, 0, 0)
		} else {
			t = t.AddDate(0, 0, 1)
		}
	}
	if t.Sub(now) > 8*24*time.Hour {
		return time.Time{}, false
	}
	return t, true
}

// limitWait returns when to try again after hitting a usage limit.
func limitWait(text string, now time.Time) time.Time {
	if t, ok := parseReset(text, now); ok {
		return t.Add(time.Minute)
	}
	return now.Add(30 * time.Minute) // unknown reset time: probe again later
}

func backoff(attempt int) time.Duration {
	steps := []time.Duration{time.Minute, 2 * time.Minute, 5 * time.Minute, 10 * time.Minute, 15 * time.Minute}
	if attempt < 1 {
		attempt = 1
	}
	if attempt > len(steps) {
		attempt = len(steps)
	}
	return steps[attempt-1]
}

// continuationPrompt is sent (with --resume) to continue an interrupted turn.
func continuationPrompt(reason string) string {
	return "Your previous turn was interrupted before you finished (" + reason + "). " +
		"Continue working on my last request from where you left off: first check the current state of the workspace " +
		"(git status, files you were editing), then finish the task and end with the usual summary."
}
