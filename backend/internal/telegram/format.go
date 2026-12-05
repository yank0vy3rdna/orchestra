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
)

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

	for _, line := range lines {
		var out string
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			if !inCode {
				inCode = true
				codeLang = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "```"))
				out = openPre(codeLang)
			} else {
				inCode = false
				out = "</code></pre>\n"
			}
		} else if inCode {
			out = html.EscapeString(line) + "\n"
		} else {
			out = inlineMD(line) + "\n"
		}
		// hard-split very long single lines
		for len(out) > maxChunk {
			cur.WriteString(out[:maxChunk])
			out = out[maxChunk:]
			flush()
		}
		if cur.Len()+len(out) > maxChunk {
			flush()
		}
		cur.WriteString(out)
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
