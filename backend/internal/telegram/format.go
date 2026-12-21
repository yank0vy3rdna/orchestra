package telegram

import (
	"html"
	"regexp"
	"strings"
)

const maxChunk = 3500 // Telegram limit is 4096 after entity parsing; keep headroom for tags

var (
	inlineCode = regexp.MustCompile("`([^`\n]+)`")
	boldRe     = regexp.MustCompile(`\*\*([^*\n]+)\*\*`)
	italicRe   = regexp.MustCompile(`(^|[^*\w])\*([^*\n]+)\*([^*\w]|$)`)
	linkRe     = regexp.MustCompile(`\[([^\]\n]+)\]\((https?://[^)\s]+)\)`)
	headerRe   = regexp.MustCompile(`^#{1,6}\s+(.*)$`)
	bulletRe   = regexp.MustCompile(`^(\s*)[-*]\s+`)
	strikeRe   = regexp.MustCompile(`~~([^~\n]+)~~`)
	boldUnder  = regexp.MustCompile(`(^|[^\w])__([^_\n]+)__([^\w]|$)`)
	hrRe       = regexp.MustCompile(`^\s{0,3}(?:(?:-\s*){3,}|(?:\*\s*){3,}|(?:_\s*){3,})$`)
	quoteRe    = regexp.MustCompile(`^\s{0,3}>\s?(.*)$`)
)

const longLine = 2500 // single lines longer than this are split before conversion

// splitLong cuts a very long line into pieces on rune boundaries, preferring spaces.
func splitLong(line string) []string {
	if len(line) <= longLine {
		return []string{line}
	}
	var out []string
	r := []rune(line)
	for len(string(r)) > longLine {
		n := longLine / 4 // runes; shrink-safe lower bound, grow while it fits
		for n < len(r) && len(string(r[:n+1])) <= longLine {
			n++
		}
		cut := n
		for i := n; i > n-200 && i > 0; i-- {
			if r[i-1] == ' ' {
				cut = i
				break
			}
		}
		out = append(out, string(r[:cut]))
		r = r[cut:]
	}
	return append(out, string(r))
}

// MarkdownChunks converts Claude's markdown into Telegram-HTML chunks, each
// small enough for one message. Code fences are closed and reopened across
// chunk boundaries.
func MarkdownChunks(md string) []string {
	lines := strings.Split(strings.ReplaceAll(md, "\r\n", "\n"), "\n")
	var chunks []string
	var cur strings.Builder
	inCode := false
	codeLang := ""

	flush := func() {
		if inCode {
			cur.WriteString("</code></pre>")
		}
		if s := strings.TrimSpace(cur.String()); s != "" {
			chunks = append(chunks, s)
		}
		cur.Reset()
		if inCode {
			cur.WriteString(openPre(codeLang))
		}
	}

	emit := func(out string) {
		if cur.Len()+len(out) > maxChunk {
			flush()
		}
		cur.WriteString(out)
	}

	for i := 0; i < len(lines); i++ {
		line := lines[i]
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			if !inCode {
				inCode = true
				codeLang = strings.TrimSpace(strings.TrimPrefix(trimmed, "```"))
				emit(openPre(codeLang))
			} else {
				inCode = false
				emit("</code></pre>\n")
			}
			continue
		}
		if inCode {
			for _, piece := range splitLong(line) {
				emit(html.EscapeString(piece) + "\n")
			}
			continue
		}
		// table: consecutive lines starting with "|" become a monospace block
		if strings.HasPrefix(trimmed, "|") {
			j := i
			var rows []string
			for j < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[j]), "|") {
				rows = append(rows, html.EscapeString(strings.TrimSpace(lines[j])))
				j++
			}
			block := "<pre>" + strings.Join(rows, "\n") + "</pre>\n"
			if len(block) <= maxChunk {
				emit(block)
			} else {
				for _, r := range rows {
					emit("<pre>" + r + "</pre>\n")
				}
			}
			i = j - 1
			continue
		}
		// blockquote: consecutive "> " lines
		if quoteRe.MatchString(line) {
			j := i
			var rows []string
			for j < len(lines) && quoteRe.MatchString(lines[j]) {
				rows = append(rows, inlineMD(quoteRe.FindStringSubmatch(lines[j])[1]))
				j++
			}
			block := "<blockquote>" + strings.Join(rows, "\n") + "</blockquote>\n"
			if len(block) <= maxChunk {
				emit(block)
			} else {
				for _, r := range rows {
					emit("<blockquote>" + r + "</blockquote>\n")
				}
			}
			i = j - 1
			continue
		}
		if hrRe.MatchString(line) {
			emit("──────────\n")
			continue
		}
		for _, piece := range splitLong(line) {
			emit(inlineMD(piece) + "\n")
		}
	}
	if inCode {
		cur.WriteString("</code></pre>")
		inCode = false
	}
	if s := strings.TrimSpace(cur.String()); s != "" {
		chunks = append(chunks, s)
	}
	return chunks
}

func openPre(lang string) string {
	if lang != "" && regexp.MustCompile(`^[\w+-]+$`).MatchString(lang) {
		return `<pre><code class="language-` + lang + `">`
	}
	return "<pre><code>"
}

func inlineMD(line string) string {
	if m := headerRe.FindStringSubmatch(line); m != nil {
		return "<b>" + inlineMD(m[1]) + "</b>"
	}
	line = bulletRe.ReplaceAllString(line, "$1• ")
	// protect inline code from other replacements
	var codes []string
	line = inlineCode.ReplaceAllStringFunc(line, func(s string) string {
		codes = append(codes, s[1:len(s)-1])
		return "\x00" + string(rune('A'+len(codes)-1)) + "\x00"
	})
	var links [][2]string
	line = linkRe.ReplaceAllStringFunc(line, func(s string) string {
		m := linkRe.FindStringSubmatch(s)
		links = append(links, [2]string{m[1], m[2]})
		return "\x01" + string(rune('A'+len(links)-1)) + "\x01"
	})
	line = html.EscapeString(line)
	line = boldRe.ReplaceAllString(line, "<b>$1</b>")
	line = boldUnder.ReplaceAllString(line, "$1<b>$2</b>$3")
	line = strikeRe.ReplaceAllString(line, "<s>$1</s>")
	line = italicRe.ReplaceAllString(line, "$1<i>$2</i>$3")
	for i, c := range codes {
		line = strings.Replace(line, "\x00"+string(rune('A'+i))+"\x00", "<code>"+html.EscapeString(c)+"</code>", 1)
	}
	for i, l := range links {
		line = strings.Replace(line, "\x01"+string(rune('A'+i))+"\x01",
			`<a href="`+html.EscapeString(l[1])+`">`+html.EscapeString(l[0])+"</a>", 1)
	}
	return line
}

// PlainChunks splits plain text without formatting.
func PlainChunks(s string) []string {
	var out []string
	r := []rune(s)
	for len(r) > 0 {
		n := min(len(r), 4000)
		out = append(out, string(r[:n]))
		r = r[n:]
	}
	return out
}

const richChunk = 30000 // Rich Messages allow 32768 characters

// RichChunks prepares Markdown for sendRichMessage: escapes "$" (it starts
// inline math there, which would swallow prices like "$5 and $10") outside
// code, and splits very long texts on line boundaries, re-opening code fences.
func RichChunks(md string) []string {
	lines := strings.Split(strings.ReplaceAll(md, "\r\n", "\n"), "\n")
	var chunks []string
	var cur strings.Builder
	inCode := false
	fence := ""
	size := 0
	flush := func() {
		if inCode {
			cur.WriteString("```\n")
		}
		if s := strings.TrimSpace(cur.String()); s != "" {
			chunks = append(chunks, s)
		}
		cur.Reset()
		size = 0
		if inCode {
			cur.WriteString(fence + "\n")
		}
	}
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			if !inCode {
				inCode, fence = true, trimmed
			} else {
				inCode = false
			}
		} else if !inCode {
			line = escapeDollars(line)
		}
		for _, piece := range splitRunes(line, richChunk/2) {
			if size+len(piece)+1 > richChunk {
				flush()
			}
			cur.WriteString(piece + "\n")
			size += len(piece) + 1
		}
	}
	if s := strings.TrimSpace(cur.String()); s != "" {
		chunks = append(chunks, s)
	}
	return chunks
}

// escapeDollars escapes "$" outside inline code spans.
func escapeDollars(line string) string {
	if !strings.Contains(line, "$") {
		return line
	}
	parts := strings.Split(line, "`")
	for i := 0; i < len(parts); i += 2 { // even parts are outside code spans
		parts[i] = strings.ReplaceAll(strings.ReplaceAll(parts[i], `\$`, "$"), "$", `\$`)
	}
	return strings.Join(parts, "`")
}

func splitRunes(s string, max int) []string {
	if len(s) <= max {
		return []string{s}
	}
	var out []string
	r := []rune(s)
	for len(r) > 0 {
		n := min(len(r), max/4)
		for n < len(r) && len(string(r[:n+1])) <= max {
			n++
		}
		out = append(out, string(r[:n]))
		r = r[n:]
	}
	return out
}
