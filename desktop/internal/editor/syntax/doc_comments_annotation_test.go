package syntax

import (
	"context"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
)

// Javadoc inside an annotation type body must be extracted like any other Javadoc. The bundled
// Java grammar matches "@interface Name" as an annotation before the class pattern, so the body
// keeps the generic comment.block.java scope instead of comment.block.javadoc.java (#2528).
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
