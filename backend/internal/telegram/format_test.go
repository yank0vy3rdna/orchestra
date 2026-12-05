package telegram

import (
	"strings"
	"testing"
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
