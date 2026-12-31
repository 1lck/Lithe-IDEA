package markdownhtml

import (
	"context"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/vivaui/viva/markdown"
)

// Exercise Core's actual GitHub-flavored dialect through the native adapter,
// including escaped syntax that must never be parsed for a second time.
func TestCoreHTMLRendersTasksTablesAndLiteralSyntax(t *testing.T) {
	html, err := core.NewClient().RenderMarkdown(context.Background(), "## Changes\n\n- [x] **Ready**\n- [ ] Pending\n\n| A | B |\n| - | - |\n| one | two |\n\nhttps://example.com ~~old~~ :smile:\n\n\\*\\*literal\\*\\*\n\n```go\nreturn 42\n```")
	if err != nil {
		t.Fatal(err)
	}
	var doc markdown.Document
	ApplyHTML(&doc, html)
	if len(doc.Blocks) < 8 || doc.Blocks[0].Kind != markdown.Heading || doc.Blocks[1].Kind != markdown.Rule {
		t.Fatalf("heading or separator missing: %+v", doc.Blocks)
	}
	if doc.Blocks[2].Kind != markdown.Labeled || flat(&doc, doc.LabelSpans(&doc.Blocks[2])) != "☑" ||
		flat(&doc, doc.Spans(&doc.Blocks[2])) != "Ready[B]" || flat(&doc, doc.LabelSpans(&doc.Blocks[3])) != "☐" {
		t.Fatal("task state or inline formatting was not rendered")
	}
	var table, literal, code, link, strike bool
	for i := range doc.Blocks {
		b := &doc.Blocks[i]
		table = table || b.Kind == markdown.Table
		code = code || b.Kind == markdown.Code && b.Info == "go" && b.Text == "return 42"
		for _, span := range doc.Spans(b) {
			literal = literal || span.Text == "**literal**" && span.Style == 0
			link = link || span.Link == "https://example.com"
			strike = strike || span.Style&markdown.Strike != 0
			if strings.Contains(span.Text, "<input") || strings.Contains(span.Text, ":smile:") {
				t.Fatalf("unrendered GitHub syntax: %q", span.Text)
			}
		}
	}
	if !table || !literal || !code || !link || !strike {
		t.Fatalf("lost Core formatting: table=%v literal=%v code=%v link=%v strike=%v", table, literal, code, link, strike)
	}
}

// convert parses source with Viva and converts it.
func convert(source string) *markdown.Document {
	var parsed, out markdown.Document
	Parse(&parsed, source)
	Apply(&out, &parsed, source)
	return &out
}

// flat writes the spans of b as text with their styles in brackets: B bold, I italic, S
// strike, M mono, and the link or image destination after the text.
func flat(d *markdown.Document, spans []markdown.Span) string {
	var b strings.Builder
	for _, s := range spans {
		if s.Text == markdown.Newline {
			b.WriteString("\\n")
			continue
		}
		b.WriteString(s.Text)
		var tags string
		if s.Style&markdown.Bold != 0 {
			tags += "B"
		}
		if s.Style&markdown.Italic != 0 {
			tags += "I"
		}
		if s.Style&markdown.Strike != 0 {
			tags += "S"
		}
		if s.Style&markdown.Mono != 0 {
			tags += "M"
		}
		if tags != "" {
			b.WriteString("[" + tags + "]")
		}
		if s.Link != "" {
			b.WriteString("->" + s.Link)
		}
		if s.Image != "" {
			b.WriteString("!" + s.Image)
		}
	}
	return b.String()
}

func TestInlineTagsBecomeStyles(t *testing.T) {
	d := convert("a <strong>b</strong> <em>c</em> <code>d</code> <s>e</s> <del>f</del>")
	if len(d.Blocks) != 1 || d.Blocks[0].Kind != markdown.Paragraph {
		t.Fatalf("want one paragraph, got %+v", d.Blocks)
	}
	got := flat(d, d.Spans(&d.Blocks[0]))
	want := "a b[B] c[I] d[M] e[S] f[S]"
	if got != want {
		t.Fatalf("spans = %q, want %q", got, want)
	}
}

func TestMarkdownInsideTagsAndTagsAcrossSpans(t *testing.T) {
	d := convert("<b>**x** y</b> z")
	got := flat(d, d.Spans(&d.Blocks[0]))
	if got != "x[B] y[B] z" {
		t.Fatalf("spans = %q", got)
	}
}

func TestLinksKeepOnlySafeDestinations(t *testing.T) {
	d := convert(`<a href="https://example.com">site</a> <a href="./local.md">doc</a> <a href="mailto:a@b.c">mail</a>`)
	got := flat(d, d.Spans(&d.Blocks[0]))
	want := "site->https://example.com doc mail->mailto:a@b.c"
	if got != want {
		t.Fatalf("spans = %q, want %q", got, want)
	}
}

func TestBreakAndImageInline(t *testing.T) {
	d := convert(`one<br>two <img src="logo.png" alt="Logo">`)
	got := flat(d, d.Spans(&d.Blocks[0]))
	if got != "one\\ntwo Logo!logo.png" {
		t.Fatalf("spans = %q", got)
	}
}

func TestUnknownTagKeepsSource(t *testing.T) {
	for _, source := range []string{"<video>x</video>", `<input type="text" value="x">`} {
		d := convert(source)
		got := flat(d, d.Spans(&d.Blocks[0]))
		if got != source {
			t.Fatalf("unknown tags should stay as written, got %q", got)
		}
	}
}

func TestHeadingBlock(t *testing.T) {
	d := convert(`<h2 align="center">Title</h2>`)
	if d.Blocks[0].Kind != markdown.Heading || d.Blocks[0].Level != 2 {
		t.Fatalf("want heading level 2, got %+v", d.Blocks[0])
	}
	if got := flat(d, d.Spans(&d.Blocks[0])); got != "Title" {
		t.Fatalf("heading text = %q", got)
	}
}

func TestOrderedListStartsAtAttribute(t *testing.T) {
	d := convert("<ol start=\"3\">\n<li>x</li>\n<li>y</li>\n</ol>")
	if len(d.Blocks) != 2 {
		t.Fatalf("want two items, got %d blocks", len(d.Blocks))
	}
	for i, want := range []int{3, 4} {
		b := &d.Blocks[i]
		if b.Kind != markdown.Item || b.Number != want {
			t.Fatalf("item %d = kind %v number %d, want number %d", i, b.Kind, b.Number, want)
		}
	}
}

func TestUnorderedListIsBullets(t *testing.T) {
	d := convert("<ul>\n<li>x</li>\n<li><b>y</b></li>\n</ul>")
	if len(d.Blocks) != 2 || d.Blocks[1].Number != 0 {
		t.Fatalf("want two bullet items, got %+v", d.Blocks)
	}
	if got := flat(d, d.Spans(&d.Blocks[1])); got != "y[B]" {
		t.Fatalf("item text = %q", got)
	}
}

func TestBlockquote(t *testing.T) {
	d := convert("<blockquote>\n<p>quoted</p>\n</blockquote>")
	if len(d.Blocks) != 1 || d.Blocks[0].Quote != 1 {
		t.Fatalf("want one block inside one quote, got %+v", d.Blocks)
	}
}

func TestPreformattedIsCode(t *testing.T) {
	d := convert("<pre>\na &lt; b\n</pre>")
	if len(d.Blocks) != 1 || d.Blocks[0].Kind != markdown.Code || d.Blocks[0].Text != "a < b" {
		t.Fatalf("want code block \"a < b\", got %+v", d.Blocks)
	}
}

func TestHTMLTable(t *testing.T) {
	d := convert("<table>\n<tr><th>A</th><th>B</th></tr>\n<tr><td>1</td><td align=\"right\"><code>2</code></td></tr>\n</table>")
	if len(d.Blocks) != 1 || d.Blocks[0].Kind != markdown.Table || d.Blocks[0].Columns != 2 {
		t.Fatalf("want one two-column table, got %+v", d.Blocks)
	}
	cells := d.Cells(&d.Blocks[0])
	if len(cells) != 4 {
		t.Fatalf("want four cells, got %d", len(cells))
	}
	if got := flat(d, d.CellSpans(cells[0])); got != "A" {
		t.Fatalf("first cell = %q", got)
	}
	if cells[3].Align != markdown.AlignRight || flat(d, d.CellSpans(cells[3])) != "2[M]" {
		t.Fatalf("right cell = align %v text %q", cells[3].Align, flat(d, d.CellSpans(cells[3])))
	}
}

func TestRuleAndStandaloneImage(t *testing.T) {
	d := convert("<img src=\"logo.png\" alt=\"Logo\">")
	if len(d.Blocks) != 1 || flat(d, d.Spans(&d.Blocks[0])) != "Logo!logo.png" {
		t.Fatalf("standalone image block = %+v", d.Blocks)
	}
	d = convert("<hr>")
	if len(d.Blocks) != 1 || d.Blocks[0].Kind != markdown.Rule {
		t.Fatalf("want one rule, got %+v", d.Blocks)
	}
}

func TestMarkdownOnlyPassesThrough(t *testing.T) {
	source := "# Title\n\n**bold** text\n\n- item"
	var parsed markdown.Document
	parsed.Parse(source)
	d := convert(source)
	if len(d.Blocks) != len(parsed.Blocks) {
		t.Fatalf("block count %d, want %d", len(d.Blocks), len(parsed.Blocks))
	}
	for i := range d.Blocks {
		if d.Blocks[i].Kind != parsed.Blocks[i].Kind {
			t.Fatalf("block %d kind %v, want %v", i, d.Blocks[i].Kind, parsed.Blocks[i].Kind)
		}
		if d.Blocks[i].Start != parsed.Blocks[i].Start || d.Blocks[i].End != parsed.Blocks[i].End {
			t.Fatalf("block %d range changed", i)
		}
	}
	if got := flat(d, d.Spans(&d.Blocks[1])); got != "bold[B] text" {
		t.Fatalf("paragraph = %q", got)
	}
}

func TestConvertedBlocksKeepSourceRange(t *testing.T) {
	source := "intro\n\n<h3>Head</h3>\n\nend"
	d := convert(source)
	if len(d.Blocks) != 3 {
		t.Fatalf("want three blocks, got %d", len(d.Blocks))
	}
	h := d.Blocks[1]
	if h.Kind != markdown.Heading || source[h.Start:h.End] != "<h3>Head</h3>" {
		t.Fatalf("heading range = %q (kind %v)", source[h.Start:h.End], h.Kind)
	}
}
