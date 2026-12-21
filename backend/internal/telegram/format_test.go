package telegram

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestMarkdownChunks(t *testing.T) {
	md := "# Title\n\nSome **bold** and `code <x>` and [link](https://example.com).\n\n```go\nfunc main() { a < b }\n```\n- item"
	chunks := MarkdownChunks(md)
	if len(chunks) != 1 {
		t.Fatalf("expected 1 chunk, got %d", len(chunks))
	}
	got := chunks[0]
	for _, want := range []string{"<b>Title</b>", "<b>bold</b>", "<code>code &lt;x&gt;</code>",
		`<a href="https://example.com">link</a>`, `<pre><code class="language-go">func main() { a &lt; b }`, "• item"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
}

func TestMarkdownChunksSplitsCodeFences(t *testing.T) {
	var b strings.Builder
	b.WriteString("```\n")
	for i := 0; i < 400; i++ {
		b.WriteString("line of code number something\n")
	}
	b.WriteString("```\n")
	chunks := MarkdownChunks(b.String())
	if len(chunks) < 2 {
		t.Fatalf("expected several chunks, got %d", len(chunks))
	}
	for i, c := range chunks {
		if len(c) > 4096 {
			t.Errorf("chunk %d too long: %d", i, len(c))
		}
		if strings.Count(c, "<pre>") != strings.Count(c, "</pre>") {
			t.Errorf("chunk %d has unbalanced pre tags", i)
		}
	}
}

func TestMarkdownExtras(t *testing.T) {
	md := "> quoted **text**\n> second\n\n| a | b |\n|---|---|\n| 1 | <2> |\n\n~~gone~~ and __strong__\n\n---\n1. one"
	got := strings.Join(MarkdownChunks(md), "\n")
	for _, want := range []string{"<blockquote>quoted <b>text</b>\nsecond</blockquote>", "<pre>| a | b |\n|---|---|\n| 1 | &lt;2&gt; |</pre>",
		"<s>gone</s>", "<b>strong</b>", "──────────", "1. one"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
}

func TestMarkdownLongLineNoBrokenTags(t *testing.T) {
	line := strings.Repeat("слово **жирное** `код` ", 400) // ~9k bytes, multibyte
	for i, c := range MarkdownChunks(line) {
		if len(c) > 4096 {
			t.Errorf("chunk %d too long: %d", i, len(c))
		}
		if !utf8.ValidString(c) {
			t.Errorf("chunk %d has invalid utf-8", i)
		}
		for _, tag := range []string{"b", "code"} {
			if strings.Count(c, "<"+tag+">") != strings.Count(c, "</"+tag+">") {
				t.Errorf("chunk %d: unbalanced <%s>", i, tag)
			}
		}
	}
}

func TestRichChunks(t *testing.T) {
	got := RichChunks("Price $5 and $10, `x=$1`\n\n```sh\necho $HOME\n```\n\n| a | b |\n|---|---|\n| 1 | 2 |")
	if len(got) != 1 {
		t.Fatalf("chunks: %d", len(got))
	}
	for _, want := range []string{`Price \$5 and \$10, ` + "`x=$1`", "echo $HOME", "| a | b |\n|---|---|"} {
		if !strings.Contains(got[0], want) {
			t.Errorf("missing %q in:\n%s", want, got[0])
		}
	}
	// long text is split without losing code fences
	var b strings.Builder
	b.WriteString("```go\n")
	for i := 0; i < 5000; i++ {
		b.WriteString("fmt.Println(\"некая строка кода\")\n")
	}
	b.WriteString("```\n")
	chunks := RichChunks(b.String())
	if len(chunks) < 2 {
		t.Fatalf("expected split, got %d", len(chunks))
	}
	for i, c := range chunks {
		if len(c) > 32768 || !utf8.ValidString(c) || strings.Count(c, "```")%2 != 0 {
			t.Errorf("chunk %d bad: len=%d fences=%d", i, len(c), strings.Count(c, "```"))
		}
	}
}
