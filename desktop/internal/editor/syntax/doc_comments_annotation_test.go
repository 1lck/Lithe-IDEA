package syntax

import (
	"context"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
)

func TestJavaAnnotationTypeHighlight(t *testing.T) {
	syn := testSyntax(t, "java")
	lines := []struct{ line, text, name string }{
		{`@Target({ElementType.TYPE})`, "Target", "annotation"},
		{"public @interface Demo {", "Demo", "variable"},
		{"    /** First member. */", "First", "comment.documentation.java"},
		{"    @Deprecated", "Deprecated", "annotation"},
		{"    String[] names() default {};", "", ""},
		{"    @interface Nested {", "Nested", "variable"},
		{"        /**", "/**", "comment.documentation.java"},
		{"         * Nested member.", "Nested", "comment.documentation.java"},
		{"         */", "", ""},
		{"        int value();", "", ""},
		{"    }", "", ""},
		{"    /** After nested declaration. */", "After", "comment.documentation.java"},
		{"    int count();", "", ""},
		{"}", "", ""},
		{"@interfaceMarker", "interfaceMarker", "annotation"},
		{"class Control {", "", ""},
		{"    /** Control documentation. */", "Control", "comment.documentation.java"},
		{"    /* Ordinary comment. */", "Ordinary", "comment.block.java"},
		{"}", "", ""},
	}
	var src strings.Builder
	for _, c := range lines {
		src.WriteString(c.line)
		src.WriteByte('\n')
	}
	got := reference(syn, rope.FromString(src.String()))
	for i, c := range lines {
		if c.text == "" {
			continue
		}
		col := strings.Index(c.line, c.text)
		var name Name
		for k := 0; k+1 < len(got[i]); k += 2 {
			if int(got[i][k]) <= col {
				name = Name(got[i][k+1])
			}
		}
		if name.String() != c.name {
			t.Errorf("line %d %q: highlight %q, want %s", i+1, c.text, name, c.name)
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
