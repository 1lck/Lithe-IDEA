package workbench

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/vivaui/viva/gfx"
)

// relocateKernel is the real Core that also keeps the text every breakpoint relocation gave it.
type relocateKernel struct {
	*testKernel
	sources []string
}

func (k *relocateKernel) RelocateDebugBreakpoints(ctx context.Context, source string, edit core.DebugTextEdit, breakpoints []core.DebugSourceBreakpoint) ([]core.DebugSourceBreakpoint, error) {
	k.sources = append(k.sources, source)
	return k.testKernel.RelocateDebugBreakpoints(ctx, source, edit, breakpoints)
}

// relocateFixture opens a file with text in a window on the real Core.
func relocateFixture(t *testing.T, text string) (*harness, *relocateKernel, *document) {
	t.Helper()
	root := t.TempDir()
	path := filepath.Join(root, "main.go")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	kernel := &relocateKernel{testKernel: &testKernel{Client: core.NewClient()}}
	h := newHarness(t, kernel)
	h.open(root)
	h.app.openFileAtPosition(h.app.project, path, 0, 0)
	h.settle()
	d := h.app.project.docs.byPath(path)
	if d == nil {
		t.Fatal("the file did not open")
	}
	return h, kernel, d
}

func breakpointLines(points []debugBreakpoint) []int64 {
	lines := make([]int64, 0, len(points))
	for _, point := range points {
		lines = append(lines, point.line)
	}
	return lines
}

// A breakpoint follows its statement across an edit above it, stays across an edit below it,
// and Core is given only the lines from the edit down to the last breakpoint. The text is a few
// short lines, so the text before any edit lies in one piece of the document's memory: the
// relocation used to be skipped for exactly such text.
func TestBreakpointsFollowTheirLinesAcrossEdits(t *testing.T) {
	// Lines 1 to 8. The fifth has a character outside the Basic Multilingual Plane, which is
	// two UTF-16 units and four bytes.
	text := "package main\n\nfunc main() {\n\tone()\n\tprintln(\"😀\")\n\ttwo()\n}\n// end\n"
	for _, test := range []struct {
		name        string
		breakpoints []int64
		edit        editorview.Edit
		want        []int64
		// window is the text Core is given, and "" when Core is not asked.
		window string
	}{
		{
			name:        "a line typed above the breakpoint moves it down",
			breakpoints: []int64{4},
			edit:        editorview.Edit{StartLine: 1, EndLine: 1, Text: "\n"},
			want:        []int64{5},
			window:      "\nfunc main() {\n\tone()\n",
		},
		{
			name:        "a line removed above the breakpoint moves it up",
			breakpoints: []int64{6},
			edit:        editorview.Edit{StartLine: 1, EndLine: 2, Text: ""},
			want:        []int64{5},
			window:      "\nfunc main() {\n\tone()\n\tprintln(\"😀\")\n\ttwo()\n",
		},
		{
			name:        "typing after the statement on the breakpoint's line keeps it",
			breakpoints: []int64{4},
			edit:        editorview.Edit{StartLine: 3, StartColumn: 6, EndLine: 3, EndColumn: 6, Text: "\n"},
			want:        []int64{4},
			window:      "\tone()\n",
		},
		{
			name:        "an edit below every breakpoint does not ask Core",
			breakpoints: []int64{1, 4},
			edit:        editorview.Edit{StartLine: 5, EndLine: 5, Text: "\n"},
			want:        []int64{1, 4},
		},
		{
			name:        "breakpoints above the edit stay and the ones below move",
			breakpoints: []int64{1, 4, 6},
			edit:        editorview.Edit{StartLine: 4, EndLine: 4, Text: "\n\n"},
			want:        []int64{1, 4, 8},
			window:      "\tprintln(\"😀\")\n\ttwo()\n",
		},
		{
			name:        "a removed range that ends after a two-unit character is measured in UTF-16",
			breakpoints: []int64{6},
			// From the start of line 5 to just after the closing quote of line 5 and on
			// to the start of line 6: the two lines become one.
			edit:   editorview.Edit{StartLine: 3, StartColumn: 6, EndLine: 5, EndColumn: 0, Text: "\n"},
			want:   []int64{5},
			window: "\tone()\n\tprintln(\"😀\")\n\ttwo()\n",
		},
		{
			name:        "removing the breakpoint's line and the one below merges onto one breakpoint",
			breakpoints: []int64{4, 6},
			edit:        editorview.Edit{StartLine: 3, EndLine: 5, Text: ""},
			want:        []int64{4},
			window:      "\tone()\n\tprintln(\"😀\")\n\ttwo()\n",
		},
		{
			name:        "an edit past the end of the text moves nothing",
			breakpoints: []int64{4},
			edit:        editorview.Edit{StartLine: 40, EndLine: 40, Text: "x"},
			want:        []int64{4},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			h, kernel, d := relocateFixture(t, text)
			p := h.app.project
			for _, line := range test.breakpoints {
				h.app.toggleBreakpointAt(p, d.path, line)
			}
			h.app.relocateDocumentBreakpoints(p, d, test.edit)
			if got := breakpointLines(p.debug.breakpoints[d.path]); !slices.Equal(got, test.want) {
				t.Errorf("breakpoints on lines %v, want %v", got, test.want)
			}
			var want []string
			if test.window != "" {
				want = []string{test.window}
			}
			if !slices.Equal(kernel.sources, want) {
				t.Errorf("Core was given %q, want %q", kernel.sources, want)
			}
		})
	}
}

// The options of a breakpoint travel with it across an edit.
func TestRelocatedBreakpointKeepsItsOptions(t *testing.T) {
	h, _, d := relocateFixture(t, "a\nb\nc\n")
	p := h.app.project
	p.debug.breakpoints = map[string][]debugBreakpoint{d.path: {
		{line: 1, logMessage: "first"},
		{line: 3, disabled: true, condition: "ready", hitCondition: "2", logMessage: "third"},
	}}
	h.app.relocateDocumentBreakpoints(p, d, editorview.Edit{StartLine: 1, EndLine: 1, Text: "\n"})
	want := []debugBreakpoint{
		{line: 1, logMessage: "first"},
		{line: 4, disabled: true, condition: "ready", hitCondition: "2", logMessage: "third"},
	}
	if got := p.debug.breakpoints[d.path]; !slices.Equal(got, want) {
		t.Fatalf("breakpoints = %+v, want %+v", got, want)
	}
}

// Enter typed in the editor above a breakpoint moves the breakpoint with its line, and what
// Core is given does not grow with the text above the edit.
func TestTypingAboveABreakpointMovesItAndSendsOnlyTheLinesBelow(t *testing.T) {
	above := strings.Repeat("// filler\n", 400)
	h, kernel, d := relocateFixture(t, above+"func main() {\n\tone()\n}\n")
	p := h.app.project
	h.app.toggleBreakpointAt(p, d.path, 402)
	h.app.openFileAtPosition(p, d.path, 400, 0)
	h.settle()
	if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if got := breakpointLines(p.debug.breakpoints[d.path]); !slices.Equal(got, []int64{403}) {
		t.Fatalf("breakpoints on lines %v, want [403]", got)
	}
	if want := []string{"func main() {\n\tone()\n"}; !slices.Equal(kernel.sources, want) {
		t.Fatalf("Core was given %q, want %q", kernel.sources, want)
	}
}
