package syntax

import (
	"io/fs"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/textmate"
)

func TestForPath(t *testing.T) {
	r := NewRegistry()
	for path, want := range map[string]string{
		"src/Main.java":            "java",
		"X.JAVA":                   "java",
		"build.gradle":             "groovy",
		"build.gradle.kts":         "kotlin",
		"Jenkinsfile":              "groovy",
		"Makefile":                 "makefile",
		"makefile.inc":             "makefile",
		"rules.mk":                 "makefile",
		`C:\x\CMakeLists.txt`:      "cmake",
		"notes.txt":                "plaintext",
		"toolchain.cmake":          "cmake",
		".env":                     "dotenv",
		".env.local":               "dotenv",
		"Dockerfile":               "dockerfile",
		"Dockerfile.dev":           "dockerfile",
		"/home/me/.zshrc":          "shell",
		"script.PS1":               "powershell",
		"lib/a.d/index.tsx":        "typescriptreact",
		"index.d.ts":               "typescript",
		"App.jsx":                  "javascriptreact",
		"vite.config.mjs":          "javascript",
		"package.json":             "json",
		"tsconfig.json":            "jsonc",
		"tsconfig.base.json":       "jsonc",
		".eslintrc":                "jsonc",
		"main.go":                  "go",
		"lib.rs":                   "rust",
		"a.h":                      "c",
		"a.hpp":                    "cpp",
		"index.html":               "html",
		"site.css":                 "css",
		"README.md":                "markdown",
		"app.properties":           "ini",
		"Cargo.toml":               "toml",
		"pom.xml":                  "xml",
		"settings/application.yml": "yaml",
	} {
		language, ok := r.ForPath(path)
		if !ok || language.ID != want {
			id := "none"
			if ok {
				id = language.ID
			}
			t.Errorf("ForPath(%q) = %s, want %s", path, id, want)
		}
	}
	for _, path := range []string{"", "dir/", "unknown.zzz", "README"} {
		if language, ok := r.ForPath(path); ok {
			t.Errorf("ForPath(%q) = %s, want none", path, language.ID)
		}
	}
}

func TestBundledLanguages(t *testing.T) {
	ids := map[string]bool{}
	for _, language := range bundledLanguages {
		if ids[language.ID] {
			t.Errorf("language %s listed twice", language.ID)
		}
		ids[language.ID] = true
		for _, list := range [][]string{language.Extensions, language.FileNames, language.FilePrefixes} {
			for _, s := range list {
				if s != strings.ToLower(s) || s == "" {
					t.Errorf("%s: association %q is not lower case", language.ID, s)
				}
			}
		}
		for _, extension := range language.Extensions {
			if extension[0] != '.' {
				t.Errorf("%s: extension %q has no dot", language.ID, extension)
			}
		}
		if language.Scope != "" {
			if _, ok := bundledGrammars[language.Scope]; !ok {
				t.Errorf("%s: no bundled grammar for scope %s", language.ID, language.Scope)
			}
		}
	}
	for alias, id := range languageAliases {
		if !ids[id] {
			t.Errorf("alias %s maps to unknown language %s", alias, id)
		}
		if ids[alias] {
			t.Errorf("alias %s is also a bundled language", alias)
		}
	}
}

func TestBundledGrammars(t *testing.T) {
	r := NewRegistry()
	files, err := fs.Glob(grammarFiles, "grammars/*.tmLanguage.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if !slices.Contains(slices.Collect(maps.Values(bundledGrammars)), file) {
			t.Errorf("%s is embedded but has no scope in bundledGrammars", file)
		}
	}
	for scope := range bundledGrammars {
		raw := loadBundledGrammar(scope)
		if raw == nil || raw.ScopeName != scope {
			t.Fatalf("grammar for %s has scope %v", scope, raw)
		}
	}
	for _, language := range bundledLanguages {
		if !language.hasGrammar() {
			if r.Syntax(language.ID) != nil {
				t.Errorf("%s has no grammar but a Syntax", language.ID)
			}
			continue
		}
		s := r.Syntax(language.ID)
		if s == nil {
			t.Fatalf("no Syntax for %s", language.ID)
		}
		if s.Engine() != "limn" {
			t.Errorf("%s uses engine %q, want limn", language.ID, s.Engine())
		}
		if r.Syntax(language.ID) != s {
			t.Errorf("Syntax for %s compiled twice", language.ID)
		}
		h := testHighlighter(s, rope.FromString("# x\n"), 0, nil)
		h.Prepare(0, 0)
		drain(t, h)
		if len(h.Line(nil, 0)) == 0 {
			t.Errorf("%s: no tokens", language.ID)
		}
	}
}

func TestCanonicalID(t *testing.T) {
	for id, want := range map[string]string{
		"java": "java", "typescriptreact": "typescriptreact", "jsonc": "jsonc", "vue": "vue", "svelte": "svelte", "bash": "shell",
		"make": "makefile", "text": "plaintext", "terraform": "hcl", "unknown": "unknown",
	} {
		if got := CanonicalID(id); got != want {
			t.Errorf("CanonicalID(%q) = %q, want %q", id, got, want)
		}
	}
	r := NewRegistry()
	if language, ok := r.Language("make"); !ok || language.ID != "makefile" {
		t.Fatalf("Language(make) = %v, %v", language, ok)
	}
}

const demoGrammar = `{
	"scopeName": "source.demo",
	"patterns": [
		{"match": "\\bfoo\\b", "name": "keyword.control.demo"},
		{"match": "#.*$", "name": "comment.line.number-sign.demo"}
	]
}`

func TestPluginLanguages(t *testing.T) {
	r := NewRegistry()
	version := r.Version()
	demo := PluginLanguage{ID: "demo", Extensions: []string{"DEMO", ".dm"}, FileNames: []string{"Demofile"},
		Grammar: []byte(demoGrammar), Comments: Comments{Line: "#"}}
	failed, removed := r.SetPluginLanguages([]PluginLanguage{demo})
	if len(failed) != 0 || len(removed) != 0 || r.Version() == version {
		t.Fatalf("add: failed %v, removed %v, version %d after %d", failed, removed, r.Version(), version)
	}
	for _, path := range []string{"a.demo", "b.DM", "x/demofile"} {
		if language, ok := r.ForPath(path); !ok || language.ID != "demo" {
			t.Fatalf("ForPath(%q) = %v, %v", path, language, ok)
		}
	}
	s := r.Syntax("demo")
	if s == nil {
		t.Fatal("no Syntax for the plugin language")
	}
	h := testHighlighter(s, rope.FromString("foo bar # c"), 0, nil)
	h.Prepare(0, 0)
	drain(t, h)
	want := []Token{{0, Intern("keyword")}, {3, 0}, {8, Intern("comment.line")}}
	if got := h.Line(nil, 0); !slices.Equal(got, want) {
		t.Fatalf("plugin grammar tokens %v, want %v", got, want)
	}

	// The same list changes nothing and keeps the compiled syntax.
	version = r.Version()
	r.SetPluginLanguages([]PluginLanguage{demo})
	if r.Version() != version || r.Syntax("demo") != s {
		t.Fatal("setting the same languages again changed the registry")
	}

	// A plugin language for a bundled one inherits what it does not set.
	java := PluginLanguage{ID: "java", Extensions: []string{"jsh"}}
	broken := PluginLanguage{ID: "broken", Grammar: []byte("{")}
	clash := PluginLanguage{ID: "clash", Grammar: []byte(demoGrammar)}
	failed, _ = r.SetPluginLanguages([]PluginLanguage{demo, java, broken, clash})
	if len(failed) != 2 || failed[0].ID != "broken" || failed[1].ID != "clash" {
		t.Fatalf("failed %v, want broken and clash", failed)
	}
	language, ok := r.ForPath("Script.jsh")
	if !ok || language.ID != "java" || language.Scope != "source.java" || language.Comments.Line != "//" {
		t.Fatalf("ForPath(Script.jsh) = %+v, %v", language, ok)
	}
	if language, ok := r.ForPath("Main.java"); !ok || language.ID != "java" || slices.Contains(language.Extensions, ".java") {
		t.Fatalf("ForPath(Main.java) = %+v, %v, want the plugin's java", language, ok)
	}

	// A plugin grammar of a bundled scope replaces it until the plugin goes.
	override := PluginLanguage{ID: "java", Grammar: []byte(strings.Replace(demoGrammar, "source.demo", "source.java", 1))}
	r.SetPluginLanguages([]PluginLanguage{override})
	h = testHighlighter(r.Syntax("java"), rope.FromString("foo"), 0, nil)
	h.Prepare(0, 0)
	drain(t, h)
	if got := h.Line(nil, 0); !slices.Equal(got, []Token{{0, Intern("keyword")}}) {
		t.Fatalf("plugin Java grammar tokens %v", got)
	}
	_, removed = r.SetPluginLanguages(nil)
	if !slices.Equal(removed, []string{"java"}) {
		t.Fatalf("removed %v, want java", removed)
	}
	h = testHighlighter(r.Syntax("java"), rope.FromString("class A {}"), 0, nil)
	h.Prepare(0, 0)
	drain(t, h)
	if got := h.Line(nil, 0); len(got) == 0 || got[0].Name != Intern("keyword.java") {
		t.Fatalf("bundled Java grammar not restored: tokens %v", got)
	}
	if _, ok := r.ForPath("a.demo"); ok {
		t.Fatal("a removed plugin language still matches files")
	}
}

func TestLanguageLookupHelpersAndKnownIDs(t *testing.T) {
	r := NewRegistry()
	if lang, ok := r.BundledForPath("Cargo.toml"); !ok || lang.ID != "toml" {
		t.Fatalf("BundledForPath(Cargo.toml) = %v, %v", lang, ok)
	}
	if _, ok := r.PluginForPath("Cargo.toml"); ok {
		t.Fatal("PluginForPath(Cargo.toml) unexpectedly matched without plugins")
	}
	r.SetPluginLanguages([]PluginLanguage{{ID: "customlang", Extensions: []string{".cust"}}})
	if lang, ok := r.PluginForPath("foo.cust"); !ok || lang.ID != "customlang" {
		t.Fatalf("PluginForPath(foo.cust) = %v, %v", lang, ok)
	}
	if s := r.SyntaxForLanguage("toml", "uv.lock"); s == nil || s.Language().ID != "toml" {
		t.Fatalf("SyntaxForLanguage(toml, uv.lock) = %v", s)
	}
	if c := r.CommentsForLanguage("toml", "uv.lock"); c.Line != "#" {
		t.Fatalf("CommentsForLanguage(toml, uv.lock) = %+v", c)
	}
	ids := r.KnownLanguageIDs()
	if !slices.Contains(ids, "toml") || !slices.Contains(ids, "customlang") || !slices.IsSorted(ids) {
		t.Fatalf("KnownLanguageIDs missing expected entries or unsorted: %v", ids)
	}
}

func TestSyntaxAndCommentsForLanguageFallbackRules(t *testing.T) {
	r := NewRegistry()

	// Explicit plaintext and aliases that resolve to plaintext must never fall back to fallbackPath.
	for _, id := range []string{"plaintext", "text", "systemrdl", "tla"} {
		if s := r.SyntaxForLanguage(id, "Main.java"); s != nil {
			t.Errorf("SyntaxForLanguage(%q, Main.java) = %v, want nil", id, s.Language().ID)
		}
		if c := r.CommentsForLanguage(id, "Main.java"); c != (Comments{}) {
			t.Errorf("CommentsForLanguage(%q, Main.java) = %+v, want empty", id, c)
		}
	}

	// Any bundled language without a grammar must not borrow fallbackPath's bundled grammar.
	for _, lang := range bundledLanguages {
		if lang.hasGrammar() {
			continue
		}
		if s := r.SyntaxForLanguage(lang.ID, "Main.java"); s != nil {
			t.Errorf("SyntaxForLanguage(%q, Main.java) = %v, want nil", lang.ID, s.Language().ID)
		}
		if c := r.CommentsForLanguage(lang.ID, "Main.java"); c != lang.Comments {
			t.Errorf("CommentsForLanguage(%q, Main.java) = %+v, want %+v", lang.ID, c, lang.Comments)
		}
	}

	// Unknown language IDs must not fall back to fallbackPath.
	if s := r.SyntaxForLanguage("no_such_lang", "Main.java"); s != nil {
		t.Errorf("SyntaxForLanguage(no_such_lang, Main.java) = %v, want nil", s.Language().ID)
	}
	if c := r.CommentsForLanguage("no_such_lang", "Main.java"); c != (Comments{}) {
		t.Errorf("CommentsForLanguage(no_such_lang, Main.java) = %+v, want empty", c)
	}

	// Grammarless non-bundled plugin wrapper languages still inherit the fallbackPath grammar and comments.
	own := strings.Replace(demoGrammar, "source.demo", "source.own", 1)
	if failed, _ := r.SetPluginLanguages([]PluginLanguage{
		{ID: "clangd", Extensions: []string{"c", "lua"}},
		{ID: "plaintext", Extensions: []string{"log"}},
		{ID: "own", Extensions: []string{"own"}, Grammar: []byte(own)},
		{ID: "commented", Extensions: []string{"cmt"}, Comments: Comments{Line: ";"}},
	}); len(failed) != 0 {
		t.Fatalf("SetPluginLanguages failed: %v", failed)
	}
	if s := r.SyntaxForLanguage("clangd", "main.c"); s == nil || s.Language().ID != "c" {
		t.Errorf("SyntaxForLanguage(clangd, main.c) = %v, want c", s)
	}
	if c := r.CommentsForLanguage("clangd", "main.c"); c.Line != "//" {
		t.Errorf("CommentsForLanguage(clangd, main.c) = %+v, want line //", c)
	}
	if c := r.CommentsForLanguage("clangd", "init.lua"); c.Line != "--" {
		t.Errorf("CommentsForLanguage(clangd, init.lua) = %+v, want line --", c)
	}
	if s := r.SyntaxForLanguage("plaintext", "Main.java"); s != nil {
		t.Errorf("SyntaxForLanguage(plaintext override, Main.java) = %v, want nil", s.Language().ID)
	}
	if c := r.CommentsForLanguage("plaintext", "Main.java"); c != (Comments{}) {
		t.Errorf("CommentsForLanguage(plaintext override, Main.java) = %+v, want empty", c)
	}
	if s := r.SyntaxForLanguage("own", "Main.java"); s == nil || s.Language().ID != "own" {
		t.Errorf("SyntaxForLanguage(own, Main.java) = %v, want own", s)
	}
	if c := r.CommentsForLanguage("own", "Main.java"); c != (Comments{}) {
		t.Errorf("CommentsForLanguage(own, Main.java) = %+v, want empty", c)
	}
	if s := r.SyntaxForLanguage("commented", "main.c"); s == nil || s.Language().ID != "c" {
		t.Errorf("SyntaxForLanguage(commented, main.c) = %v, want c", s)
	}
	if c := r.CommentsForLanguage("commented", "main.c"); c.Line != ";" {
		t.Errorf("CommentsForLanguage(commented, main.c) = %+v, want line ;", c)
	}
}

// tokenNames returns, for each text in want, the name of the token text starts in, at its first
// occurrence in source.
func tokenNames(t *testing.T, s *Syntax, source string, want map[string]string) map[string]string {
	t.Helper()
	lines := reference(s, rope.FromString(source))
	got := map[string]string{}
	for text := range want {
		at := strings.Index(source, text)
		if at < 0 {
			t.Fatalf("%q is not in the source", text)
		}
		line := strings.Count(source[:at], "\n")
		column := at - (strings.LastIndex(source[:at], "\n") + 1)
		name := Name(0)
		for i := 0; i+1 < len(lines[line]); i += 2 {
			if int(lines[line][i]) <= column {
				name = Name(lines[line][i+1])
			}
		}
		got[text] = name.String()
	}
	return got
}

// TestLanguageTokenNames checks that the bundled languages name their tokens as the previous
// editor did, the names color schemes style, and that embedded languages are named by their
// own rules.
func TestLanguageTokenNames(t *testing.T) {
	for _, c := range []struct {
		language, source string
		want             map[string]string
	}{
		{"html", "<!DOCTYPE html>\n<div class=\"a\">&amp; <!-- c --></div>\n" +
			"<style>\n.p { color: #fff; }\n</style>\n<script>let x = 1;</script>\n", map[string]string{
			"<!DOCTYPE": "metatag.html", "<div": "delimiter.html", "div": "tag.html", "class": "attribute.name.html",
			"=": "delimiter.html", `"a"`: "attribute.value.html", "&amp;": "string.escape.html", "<!--": "comment.html",
			".p": "tag.css", "</style": "delimiter.html", "color": "attribute.name.css", "#fff": "attribute.value.hex.css",
			"let": "keyword", "1;": "number",
		}},
		{"xml", "<?xml version=\"1.0\"?>\n<a:b x=\"1\">&lt;<!-- c --></a:b>\n", map[string]string{
			"<?xml": "metatag.xml", "<a:b": "delimiter.xml", "a:b": "tag.xml",
			"x=": "attribute.name.xml", `"1"`: "attribute.value.xml", "&lt;": "string.escape.xml", "<!--": "comment.xml",
		}},
		{"css", "@media screen {\n  .a > #b { margin: 10px auto; color: red; }\n}\n/* c */\n", map[string]string{
			"@media": "keyword.css", ".a": "tag.css", "#b": "tag.css", "margin": "attribute.name.css",
			"10px": "attribute.value.number.css", "auto": "attribute.value.css",
			"/* c": "comment.css", "{\n": "delimiter.bracket.css",
		}},
		{"json", "{\"a\": [1, true, \"s\"]}\n", map[string]string{
			`"a"`: "string.key.json", "1,": "number.json", "true": "keyword.json", `"s"`: "string.value.json",
			"{": "delimiter.bracket.json", "[": "delimiter.array.json", ":": "delimiter.colon.json", ",": "delimiter.comma.json",
		}},
		{"jsonc", "// c\n{\"a\": 1}\n", map[string]string{"// c": "comment.line.json", `"a"`: "string.key.json"}},
		{"yaml", "%YAML 1.2\n---\nkey: value\nq: \"s\"\nn: 1\nb: true\na: &x 1\nr: *x\nt: !!str v\n# c\nl:\n  - i\n", map[string]string{
			"%YAML": "meta.directive.yaml", "---": "operators.directivesEnd.yaml", "key": "type.yaml", ": value": "operators.yaml",
			"value": "string.yaml.plain", `"s"`: "string.yaml", "1\n": "number.yaml", "true": "keyword.yaml",
			"&x": "namespace.yaml", "*x": "namespace.yaml", "!!str": "tag.yaml", "# c": "comment.yaml", "- i": "operators.yaml",
		}},
		{"markdown", "---\ntitle: x\n---\n# Head\n> quote\n- item `code` **b** *i* [text](http://x)\n```go\nfunc main() {}\n```\n```objc\n@interface A\n@end\n```\n", map[string]string{
			"title": "type.yaml", "# Head": "keyword.md.heading", "> ": "comment.md", "- ": "keyword.md",
			"`code`": "variable.md", "**b**": "strong", "*i*": "emphasis", "text": "md.link", "http": "string.link.md",
			"```": "keyword.md", "go\n": "string.md", "func": "keyword", "@interface": "keyword",
		}},
		{"ini", "; c\n[section]\nkey = \"v\"\n", map[string]string{
			"; c": "comment.ini", "[": "metatag.ini", "section": "metatag.ini", "key": "key.ini", "=": "delimiter.ini", `"v"`: "string.ini",
		}},
		{"toml", "# c\n[server.http]\nport = 80\nname = \"x\"\non = true\n[[items]]\n", map[string]string{
			"# c": "comment.toml", "[server": "type.toml", "server": "type.toml", "port": "key.toml", "80": "number.toml",
			`"x"`: "string.toml", "true": "keyword.toml", "[[": "type.toml", "items": "type.toml",
		}},
		{"dotenv", "# c\nexport KEY=\"v $X\"\nB=plain\n", map[string]string{
			"# c": "comment.dotenv", "export": "keyword.dotenv", "KEY": "key.dotenv", "=\"": "delimiter.dotenv",
			`"v`: "string.dotenv", "plain": "string.dotenv",
		}},
		{"typescript", "const r = 1; // c\nlet s = `a${b(1)}`;\nif (typeof s === \"x\") {}\nconst f = () => 1;\n", map[string]string{
			"const": "keyword", "// c": "comment.line", "= 1": "delimiter",
			"`a": "string", "b(": "function", "(1)": "delimiter.parenthesis", "typeof": "keyword", "===": "delimiter", "=>": "delimiter",
		}},
		{"go", "package main\n\nfunc main() { _ = \"s\"; x := 0x1F + 1e-5 }\n", map[string]string{
			"package": "keyword", "func": "keyword", `"s"`: "string", ":=": "delimiter", "0x1F": "number", "-5": "number", "+ 1": "delimiter",
		}},
		{"rust", "fn main() { let x = 1; std::mem::drop(x); }\n", map[string]string{
			"fn": "keyword", "let": "keyword", "1;": "number", "= 1": "delimiter", "::": "delimiter",
		}},
		{"cpp", "#include <x>\nint main() { return not 0 && sizeof(int); }\n", map[string]string{
			"#include": "keyword", "int": "type.identifier", "return": "keyword", "0 ": "number", "not": "keyword", "&&": "delimiter",
			"sizeof": "keyword",
		}},
		{"python", "class A(Base):\n    def f(self):\n        return self is not None and r'\\d+'\n", map[string]string{
			"class": "keyword", "def": "keyword", "self": "variable", "is": "keyword", "not": "keyword",
			"and": "keyword", "r'": "string",
		}},
		{"shell", "N=\"${1:-x}\"\necho \"$N\" | grep 'a' && exit 2\n", map[string]string{
			"N=": "variable", "${1": "variable", "echo": "function", "$N": "variable", "|": "delimiter",
			"'a'": "string", "&&": "delimiter", "2\n": "number",
		}},
		{"kotlin", "fun f(x: Int) = \"n: ${x.inc()} $x\"\n", map[string]string{
			"fun": "keyword", "Int": "type.identifier", "\"n": "string", "${": "delimiter", "x.inc()": "variable", "} ": "delimiter",
			"$x": "variable",
		}},
		{"groovy", "class T extends Base {\n  def s = \"${x.y}\"\n}\n", map[string]string{
			"class": "keyword", "Base": "type.identifier", "${": "delimiter", "x.y": "variable",
		}},
		{"php", "<p title=\"x\"><?php if ($b instanceof C) echo 'x'; ?></p>\n", map[string]string{
			"<p": "delimiter.html", "p ": "tag.html", "title": "attribute.name.html", `"x"`: "attribute.value.html",
			"<?php": "metatag.php", "if": "keyword", "instanceof": "keyword", "'x'": "string", "?>": "metatag.php", "</": "delimiter.html",
		}},
		{"ruby", "class P < Base\n  attr_reader :name\n  @x = \"#{y}\" && nil\nend\n", map[string]string{
			"class": "keyword", "Base": "type.identifier", ":name": "constant", "@x": "variable", "#{": "delimiter",
			"y}": "variable", "&&": "delimiter", "nil": "keyword",
		}},
		{"powershell", "if ($_ -gt 1 -and $true) { Write-Host \"a $b\" }\n", map[string]string{
			"if": "keyword", "$_": "variable", "-gt": "delimiter", "-and": "delimiter", "$true": "keyword",
			"Write-Host": "function", "\"a": "string", "$b": "variable",
		}},
		{"objective-c", "#import <x.h>\n@interface P : NSObject\n@end\n", map[string]string{
			"#import": "keyword", "<x.h>": "string", "@interface": "keyword", "P ": "type.identifier",
			"NSObject": "type.identifier", "@end": "keyword",
		}},
		{"csharp", "var s = $\"a {x}\" + @\"b\";\nif (o is string) {}\n", map[string]string{
			"var": "keyword", "$\"a": "string", "{x": "delimiter", "x}": "variable", "@\"b\"": "string", "is": "keyword",
		}},
	} {
		t.Run(c.language, func(t *testing.T) {
			got := tokenNames(t, testSyntax(t, c.language), c.source, c.want)
			for text, want := range c.want {
				if got[text] != want {
					t.Errorf("%q is %q, want %q", text, got[text], want)
				}
			}
		})
	}
}

func TestIncludedGrammarsLoadWhenReached(t *testing.T) {
	r := NewRegistry()
	var loaded []string
	r.grammars = textmate.NewLazyRegistry(hasBundledGrammar, func(scope string) *textmate.RawGrammar {
		loaded = append(loaded, scope)
		return loadBundledGrammar(scope)
	})
	// Bundled languages use Limn and never load TextMate grammars.
	if md := r.Syntax("markdown"); md == nil || md.Engine() != "limn" || len(loaded) != 0 {
		t.Fatalf("bundled markdown syntax = %v (engine %q), loaded TextMate grammars %v", md, md.Engine(), loaded)
	}
	// A plugin TextMate grammar uses the secondary TextMate engine and lazy-loads included scopes on demand.
	embedder := `{
		"scopeName": "source.embeddemo",
		"patterns": [
			{"begin": "<<<go", "end": ">>>", "patterns": [{"include": "source.go"}]}
		]
	}`
	if failed, _ := r.SetPluginLanguages([]PluginLanguage{{ID: "embeddemo", Grammar: []byte(embedder)}}); len(failed) != 0 {
		t.Fatalf("failed %v", failed)
	}
	syntax := r.Syntax("embeddemo")
	if syntax == nil || syntax.Engine() != "textmate" {
		t.Fatalf("plugin syntax = %v, want textmate engine", syntax)
	}
	if len(loaded) != 0 {
		t.Fatalf("opening plugin grammar eagerly loaded bundled scopes %v", loaded)
	}
	tokenizer := syntax.Grammar().NewTokenizer()
	var state *textmate.StateStack
	for _, line := range []string{"plain", "<<<go", "package main", ">>>"} {
		_, state, _ = tokenizer.TokenizeLine(nil, []byte(line+"\n"), state, 0)
	}
	if !slices.Contains(loaded, "source.go") || slices.Contains(loaded, "source.rust") {
		t.Fatalf("a go embed loaded %v", loaded)
	}
}

// A plugin language without a grammar that no bundled language has the ID of, as a debugger
// plugin declares for the C family, names the files for its servers while each file keeps the
// colors of the bundled language its name selects.
func TestPluginLanguageWithoutGrammarKeepsBundledColors(t *testing.T) {
	r := NewRegistry()
	family := PluginLanguage{ID: "clangd", Extensions: []string{"c", "h", "cpp", "m", "unknownext"}}
	dart := PluginLanguage{ID: "dartls", Extensions: []string{"dart"}}
	if failed, _ := r.SetPluginLanguages([]PluginLanguage{family, dart}); len(failed) != 0 {
		t.Fatalf("failed %v", failed)
	}
	for path, want := range map[string]string{"src/main.c": "c", `inc\Util.H`: "c", "app.cpp": "cpp", "view.m": "objective-c"} {
		language, ok := r.ForPath(path)
		if !ok || language.ID != "clangd" {
			t.Fatalf("ForPath(%q) = %+v, %v, want the plugin's clangd", path, language, ok)
		}
		s := r.SyntaxForPath(path)
		if s == nil || s.Language().ID != want {
			t.Fatalf("SyntaxForPath(%q) = %v, want the bundled %s grammar", path, s, want)
		}
	}
	h := testHighlighter(r.SyntaxForPath("main.c"), rope.FromString("int main(void) { return 0; }"), 0, nil)
	h.Prepare(0, 0)
	drain(t, h)
	if got := h.Line(nil, 0); len(got) == 0 || got[0].Name == 0 {
		t.Fatalf("main.c under the plugin language is not colored: tokens %v", got)
	}
	// Neither a bundled language without a grammar (plaintext) nor a name no bundled language
	// takes is colored.
	for _, path := range []string{"notes.txt", "file.unknownext"} {
		if s := r.SyntaxForPath(path); s != nil {
			t.Fatalf("SyntaxForPath(%q) = %v, want none", path, s)
		}
	}
	// Bundled languages previously without a TextMate grammar (such as Dart) are now colored by Limn.
	if s := r.SyntaxForPath("main.dart"); s == nil || s.Engine() != "limn" {
		t.Fatalf("SyntaxForPath(main.dart) = %v, want limn syntax", s)
	}
	// A plugin language with its own grammar keeps it.
	demo := PluginLanguage{ID: "demo", Extensions: []string{"c"}, Grammar: []byte(demoGrammar)}
	r.SetPluginLanguages([]PluginLanguage{demo})
	if s := r.SyntaxForPath("main.c"); s == nil || s.Language().ID != "demo" {
		t.Fatalf("SyntaxForPath(main.c) = %v, want the plugin's demo grammar", s)
	}
	if s := r.SyntaxForPath(""); s != nil {
		t.Fatalf("SyntaxForPath of an empty path = %v", s)
	}
}

func TestCommentsForPath(t *testing.T) {
	r := NewRegistry()
	// Every file the line comment toggle took while Core kept its own table keeps its token.
	for token, names := range map[string][]string{
		"//": {"a.c", "a.h", "a.cpp", "a.cc", "a.cxx", "a.hpp", "a.hxx", "a.kt", "build.kts", "a.swift", "a.js",
			"a.jsx", "a.mjs", "a.cjs", "a.ts", "a.tsx", "main.go", "lib.rs", "a.cs", "a.php", "a.dart", "a.scala",
			"a.groovy", "a.m", "a.mm", "a.zig"},
		"#": {"a.py", "a.rb", "a.sh", "a.bash", "a.zsh", "a.yml", "a.yaml", "Cargo.toml", "a.ini", "setup.cfg",
			"nginx.conf", "app.properties", ".env", "prod.env", "a.r", "a.rmd", "a.pl", "a.ex"},
		"--": {"a.sql", "a.lua", "Main.hs"},
	} {
		for _, name := range names {
			if got := r.CommentsForPath("src/" + name).Line; got != token {
				t.Errorf("CommentsForPath(%q).Line = %q, want %q", name, got, token)
			}
		}
	}
	// A language with block comments only, or a file no language takes, has no line token.
	for _, path := range []string{"README.md", "site.css", "unknown.zzz", ""} {
		if got := r.CommentsForPath(path).Line; got != "" {
			t.Errorf("CommentsForPath(%q).Line = %q, want none", path, got)
		}
	}

	own := strings.Replace(demoGrammar, "source.demo", "source.own", 1)
	if failed, _ := r.SetPluginLanguages([]PluginLanguage{
		// A plugin declares its language's comments.
		{ID: "demo", Extensions: []string{"demo"}, Grammar: []byte(demoGrammar), Comments: Comments{Line: ";;"}},
		// A plugin language for a bundled one inherits the comments it does not set.
		{ID: "go", Extensions: []string{"go"}},
		// A plugin language that only names files keeps the bundled language's comments.
		{ID: "clangd", Extensions: []string{"c", "lua"}},
		// A plugin language with a grammar of its own has only the comments it declares.
		{ID: "own", Extensions: []string{"py"}, Grammar: []byte(own)},
	}); len(failed) != 0 {
		t.Fatalf("failed %v", failed)
	}
	for path, want := range map[string]string{"a.demo": ";;", "main.go": "//", "main.c": "//", "init.lua": "--", "a.py": ""} {
		if got := r.CommentsForPath(path).Line; got != want {
			t.Errorf("with plugins, CommentsForPath(%q).Line = %q, want %q", path, got, want)
		}
	}
}
