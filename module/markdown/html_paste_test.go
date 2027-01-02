package main

import (
	"strings"
	"testing"
)

func TestHTMLToMarkdown(t *testing.T) {
	for _, tc := range []struct{ name, html, want string }{
		{"paragraphs and inline styles", `<meta charset="utf-8"><p>One <b>bold</b>, <em>it</em> and <s>gone</s>.</p><p>Two <a href="https://a.b/c?d=e">link</a></p>`,
			"One **bold**, *it* and ~~gone~~.\n\nTwo [link](https://a.b/c?d=e)"},
		{"blanks stay outside of markers", `a<strong> b </strong>c`, "a **b** c"},
		{"styles written as css", `<span style="font-weight:700">b</span> <span style="font-style: italic">i</span>`, "**b** *i*"},
		{"google docs wrapper", `<b style="font-weight:normal;"><p>x <span style="font-weight:700">y</span></p></b>`, "x **y**"},
		{"headings and rule", `<h2>A <code>b</code></h2><hr><h3></h3>`, "## A `b`\n\n---"},
		{"nested lists", `<ul><li>a<ol><li>b</li><li>c</li></ol></li><li>d</li></ul>`, "- a\n  1. b\n  2. c\n- d"},
		{"list directly in a list", `<ul><li>a</li><ul><li>b</li></ul></ul>`, "- a\n  - b"},
		{"item paragraphs", `<ol start="3"><li><p>a</p><p>b</p></li><li>c</li></ol>`, "3. a\n\n   b\n\n4. c"},
		{"tasks", `<ul><li><input type="checkbox" checked> a</li><li><p><input type="checkbox">b</p></li></ul>`, "- [x] a\n- [ ] b"},
		{"quote", `<blockquote><p>a</p><ul><li>b</li></ul></blockquote>`, "> a\n>\n> - b"},
		{"code block", "<div class=\"highlight-source-go\"><pre>if a &lt; b {\n\t<span>x</span>\n}\n</pre></div>", "```go\nif a < b {\n\tx\n}\n```"},
		{"code block with a fence", "<pre><code class=\"language-md\">```\na\n```</code></pre>", "````md\n```\na\n```\n````"},
		{"inline code with a backtick", "<code>a`b</code>", "``a`b``"},
		{"table", `<table><thead><tr><th>A</th><th align="right">B</th></tr></thead><tbody><tr><td>1|2</td><td>x<br>y</td></tr><tr><td colspan="2">z</td></tr></tbody></table>`,
			"| A | B |\n| --- | ---: |\n| 1\\|2 | x<br>y |\n| z |   |"},
		{"layout table", `<table><tr><td><p>a</p><p><b>b</b></p></td></tr></table>`, "a\n\n**b**"},
		{"image", `<p><img src="https://a.b/c d.png" alt="pic"></p>`, "![pic](https://a.b/c%20d.png)"},
		{"line break", `<p>a<br>  b<br></p><p><b>c</b></p>`, "a\nb\n\n**c**"},
		{"text that looks like markup", `<p><b>x</b> *a* [b] 2 * 3 snake_case _y &lt;div&gt; 1 &lt; 2</p>`, `**x** \*a\* \[b\] 2 \* 3 snake_case \_y \<div> 1 < 2`},
		{"text that looks like a block", `<p># a</p><p>1. b</p><p>- <i>c</i></p>`, "\\# a\n\n1\\. b\n\n\\- *c*"},
		{"unsafe and local links", `<a href="javascript:alert(1)">a</a> <a href="#x">b</a> <i>c</i><script>d()</script><style>e</style>`, "a b *c*"},
		{"address as its own text", `<b>x</b> <a href="https://a.b/">https://a.b/</a>`, "**x** <https://a.b/>"},
	} {
		got, ok := htmlToMarkdown(tc.html)
		if !ok || got != tc.want {
			t.Errorf("%s (ok=%v)\n got %q\nwant %q", tc.name, ok, got, tc.want)
		}
	}
}

// The plain text of these is the better paste.
func TestHTMLToMarkdownLeavesPlainText(t *testing.T) {
	for _, source := range []string{
		"", "<p>a</p><div>b</div>", `<span style="color:red">a</span>`,
		`<div style="font-family: Menlo; white-space: pre;"><div><span style="font-weight: bold">func</span> main()</div></div>`,
		copyMarker + "<p><b>a</b></p>",
		strings.Repeat("x", maxHTMLPaste+1),
	} {
		if got, ok := htmlToMarkdown(source); ok {
			t.Errorf("%.40q converted to %q", source, got)
		}
	}
}

func TestHTMLToMarkdownDeepNesting(t *testing.T) {
	deep := strings.Repeat("<div><b>", 20_000) + "x"
	htmlToMarkdown(deep) // must return
	htmlToMarkdown(strings.Repeat("<ul><li>", 2_000) + "x")
	htmlToMarkdown(strings.Repeat("<table><tr><td>", 2_000) + "x")
}
