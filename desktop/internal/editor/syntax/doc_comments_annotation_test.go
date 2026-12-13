package syntax

import (
	"context"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/textmate"
)

func TestJavaAnnotationTypeHighlight(t *testing.T) {
	syn := testSyntax(t, "java")
	tz := syn.grammar.NewTokenizer()
	var state *textmate.StateStack
	for i, c := range []struct{ line, text, scope, name string }{
		{`@Target({ElementType.TYPE})`, "Target", "storage.type.annotation.java", "annotation"},
		{"public @interface Demo {", "Demo", "storage.type.annotation.java", "annotation"},
		{"    /** First member. */", "First", "comment.block.javadoc.java", "comment.documentation.java"},
		{"    @Deprecated", "Deprecated", "storage.type.annotation.java", "annotation"},
		{"    String[] names() default {};", "", "", ""},
		{"    @interface Nested {", "Nested", "storage.type.annotation.java", "annotation"},
		{"        /**", "/**", "comment.block.javadoc.java", "comment.documentation.java"},
		{"         * Nested member.", "Nested", "comment.block.javadoc.java", "comment.documentation.java"},
		{"         */", "", "", ""},
		{"        int value();", "", "", ""},
		{"    }", "", "", ""},
		{"    /** After nested declaration. */", "After", "comment.block.javadoc.java", "comment.documentation.java"},
		{"    int count();", "", "", ""},
		{"}", "", "", ""},
		{"@interfaceMarker", "interfaceMarker", "storage.type.annotation.java", "annotation"},
		{"class Control {", "", "", ""},
		{"    /** Control documentation. */", "Control", "comment.block.javadoc.java", "comment.documentation.java"},
		{"    /* Ordinary comment. */", "Ordinary", "comment.block.java", "comment.block.java"},
		{"}", "", "", ""},
	} {
		tokens, next, _ := tz.TokenizeLine(nil, []byte(c.line), state, 0)
		state = next
		if c.text == "" {
			continue
		}
		scopes := tokenAt(tokens, strings.Index(c.line, c.text))
		if !hasScopePrefix(scopes, c.scope) || syn.names.name(scopes).String() != c.name {
			t.Errorf("line %d %q: scopes %v, highlight %q, want %s and %s", i+1, c.text, scopes, syn.names.name(scopes), c.scope, c.name)
		}
	}
}

// Javadoc inside an annotation type body must be extracted like any other Javadoc (#2528).
func TestExtractDocCommentsJavaAnnotationType(t *testing.T) {
	r := NewRegistry()
	syn := r.Syntax("java")
	src := strings.Join([]string{
		"/** Type documentation. */",
		"public @interface Demo {",
		"    /** First member documentation. */",
		`    String staticName() default "";`,
		"    /**",
		"     * Constructor annotations.",
		"     */",
		"    AnyAnnotation[] onConstructor() default {};",
		"}",
		"",
		"class Control {",
		"    /** Control member documentation. */",
		`    String name() { return ""; }`,
		"}",
	}, "\n")
	got, truncated := ExtractDocComments(context.Background(), syn, rope.FromString(src), 1<<20)
	if truncated {
		t.Fatal("unexpected truncation")
	}
	want := []struct{ start, end int }{{0, 0}, {2, 2}, {4, 6}, {11, 11}}
	if len(got) != len(want) {
		t.Fatalf("got %d doc comments, want %d: %+v", len(got), len(want), got)
	}
	for i, w := range want {
		if got[i].StartLine != w.start || got[i].EndLine != w.end {
			t.Fatalf("range %d = lines %d-%d, want %d-%d", i, got[i].StartLine, got[i].EndLine, w.start, w.end)
		}
		if got[i].ShellKind != DocShellBlockStar || got[i].Dialect != "javadoc-html" {
			t.Fatalf("range %d = %+v", i, got[i])
		}
	}
}
