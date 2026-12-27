package sessions

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestIndexTerms(t *testing.T) {
	for text, want := range map[string]string{
		"今天去公园 ABC":              "今天 天去 去公 公园 园 abc",
		"中":                      "中",
		"こんにちは":                  "こん んに にち ちは は",
		"한국어":                    "한국 국어 어",
		"用Rust写代码":               "用 rust 写代 代码 码",
		"":                       "",
		"..., !!!":               "",
		strings.Repeat("a", 100): strings.Repeat("a", 64),
		// A long word is cut between characters.
		strings.Repeat("é", 40): strings.Repeat("é", 32),
	} {
		if got := indexTerms(text); got != want {
			t.Errorf("indexTerms(%q) = %q, want %q", text, got, want)
		}
	}
}

func TestMatchExpression(t *testing.T) {
	for query, want := range map[string]string{
		"数据库":           `"数据" "据库"`,
		"中":             `"中"*`,
		"Connect to DB": `"connect"* "to"* "db"*`,
		"db DB Db":      `"db"*`,
		"!!!":           "",
		"":              "",
		// The syntax of a query never reaches the index.
		`foo" OR bar*`:           `"foo"* "or"* "bar"*`,
		"NEAR(a b) -c ^d col:e":  `"near"* "a"* "b"* "c"* "d"* "col"* "e"*`,
		"snake_case":             `"snake"* "case"*`,
		strings.Repeat("a", 100): `"` + strings.Repeat("a", 64) + `"*`,
	} {
		if got := matchExpression(query); got != want {
			t.Errorf("matchExpression(%q) = %q, want %q", query, got, want)
		}
	}
	var words []string
	for number := range 40 {
		words = append(words, fmt.Sprintf("w%d", number))
	}
	terms := strings.Split(matchExpression(strings.Join(words, " ")), " ")
	if len(terms) != maxQueryTerms || terms[maxQueryTerms-1] != `"w31"*` {
		t.Fatalf("a long query keeps %d terms, the last %s", len(terms), terms[len(terms)-1])
	}
}

func TestSnippetMarksWhatTheIndexMatches(t *testing.T) {
	for _, test := range []struct{ text, query, want string }{
		// "db" starts no word, so "database" is not marked.
		{"Connect the database, then CONNECTION pool", "connect DB pool", "Connect|CONNECT|pool"},
		{"我们在用数据库，数据很多", "数据库", "数据库|数据"},
		{"中文和中国", "中", "中|中"},
		{"数 据", "数据", ""},
		{"connection", "con connect", "connect"},
		{"数据库存", "数据 据库 库存", "数据库存"},
		{"中文", "中 文", "中文"},
		// The second word is cut by the end of the snippet.
		{"a needle " + strings.Repeat("b", 114) + " needlework", "needle", "needle|need"},
		{"text", "!!!", ""},
	} {
		found := SnippetOf([]string{test.text}, test.query)
		var marked []string
		for _, match := range found.Matches {
			marked = append(marked, found.Text[match[0]:match[1]])
		}
		if got := strings.Join(marked, "|"); got != test.want {
			t.Errorf("%q in %q marks %q, want %q", test.query, test.text, got, test.want)
		}
	}
}

func TestSnippetIsCutAroundTheFirstMatch(t *testing.T) {
	found := SnippetOf([]string{strings.Repeat("a", 100) + " needle " + strings.Repeat("b", 300)}, "needle")
	if !strings.HasPrefix(found.Text, "…") || !strings.HasSuffix(found.Text, "…") ||
		utf8.RuneCountInString(found.Text) != 1+snippetBefore+len("needle")+snippetAfter+1 {
		t.Fatalf("snippet %q", found.Text)
	}
	if found := SnippetOf([]string{"  first\n\n  second\a\tthird  "}, "third"); found.Text != "first second third" || !slices.Equal(found.Matches, [][2]int{{13, 18}}) {
		t.Fatalf("snippet %+v", found)
	}
	if found := SnippetOf([]string{"", "nothing here", "the needle"}, "needle"); found.Text != "the needle" {
		t.Fatalf("snippet %q is not of the text with the match", found.Text)
	}
	if found := SnippetOf([]string{"", strings.Repeat("x", 500), "other"}, "needle"); len(found.Matches) != 0 || found.Text != strings.Repeat("x", snippetAfter)+"…" {
		t.Fatalf("snippet without a match %+v", found)
	}
	if found := SnippetOf([]string{"", "  "}, "needle"); found != nil {
		t.Fatalf("snippet of nothing %+v", found)
	}
}

func TestPreview(t *testing.T) {
	exact := strings.Repeat("x", previewLength)
	for _, test := range []struct {
		texts []string
		want  string
	}{
		{[]string{"", "  Fix the\n\nbuild\a  ", "[Image #1]"}, "Fix the build [Image #1]"},
		{[]string{"", " \n "}, ""},
		{[]string{strings.Repeat("修", previewLength+30)}, strings.Repeat("修", previewLength) + "…"},
		{[]string{exact}, exact},
		{[]string{exact, "z"}, exact + "…"},
	} {
		if got := PreviewOf(test.texts); got != test.want {
			t.Errorf("PreviewOf(%q) = %q, want %q", test.texts, got, test.want)
		}
	}
}
