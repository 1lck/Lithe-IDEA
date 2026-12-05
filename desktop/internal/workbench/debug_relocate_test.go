package workbench

import (
	"context"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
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
// and Core is given only the lines the edit reaches and the lines with breakpoints below them.
// The text is a few short lines, so the text before any edit lies in one piece of the document's
// memory: the relocation used to be skipped for exactly such text.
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
			window:      "\n\tone()\n",
		},
		{
			name:        "a line removed above the breakpoint moves it up",
			breakpoints: []int64{6},
			edit:        editorview.Edit{StartLine: 1, EndLine: 2, Text: ""},
			want:        []int64{5},
			window:      "\nfunc main() {\n\ttwo()\n",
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

// relocateInWholeDocument is where Core puts breakpoints on lines when it is given the whole
// text and the edit in the text's own offsets: the answer the window must agree with.
func relocateInWholeDocument(t *testing.T, kernel *relocateKernel, text string, edit editorview.Edit, lines []int64) []int64 {
	t.Helper()
	before := rope.FromString(text)
	points := make([]debugBreakpoint, 0, len(lines))
	for _, line := range lines {
		points = append(points, debugBreakpoint{line: line})
	}
	ctx, cancel := context.WithTimeout(context.Background(), kernelCallTimeout)
	defer cancel()
	moved, err := kernel.testKernel.RelocateDebugBreakpoints(ctx, text, core.DebugTextEdit{
		StartUTF16Offset: int64(utf16Length(text[:before.LineStart(edit.StartLine)]) + edit.StartColumn),
		EndUTF16Offset:   int64(utf16Length(text[:before.LineStart(edit.EndLine)]) + edit.EndColumn),
		Replacement:      edit.Text,
	}, sourceBreakpoints(points))
	if err != nil {
		t.Fatalf("Core did not relocate in the whole text: %v", err)
	}
	got := make([]int64, 0, len(moved))
	for _, point := range moved {
		got = append(got, point.Line)
	}
	slices.Sort(got)
	return got
}

// The window leaves out the lines between the edit and the breakpoints below it. Whatever the
// edit and wherever the breakpoints, the breakpoints land where Core puts them when it is given
// the whole text, with line feeds and with carriage return and line feed pairs.
func TestWindowedRelocationAgreesWithTheWholeDocument(t *testing.T) {
	var lines []string
	for i := range 60 {
		switch i % 6 {
		case 0:
			lines = append(lines, "func f"+strings.Repeat("x", i%4)+"() {")
		case 1:
			lines = append(lines, "\tprintln(\"😀\")")
		case 2:
			lines = append(lines, "")
		case 3:
			lines = append(lines, "\t\t  ")
		case 4:
			lines = append(lines, "    indented := 1 // é")
		default:
			lines = append(lines, "}")
		}
	}
	replacements := []string{"", "x", "\n", "a\nb\n", "\r\n", "😀", "\t\n\tcall()"}
	for _, ending := range []struct{ name, text string }{{"LF", "\n"}, {"CRLF", "\r\n"}} {
		t.Run(ending.name, func(t *testing.T) {
			text := strings.Join(lines, ending.text) + ending.text
			h, kernel, d := relocateFixture(t, text)
			p := h.app.project
			before := rope.FromString(text)
			// column is a UTF-16 column on a line that does not split a character.
			random := rand.New(rand.NewPCG(1, 2))
			column := func(line int) int {
				content := strings.TrimRight(lines[line], "\r\n")
				runes := []rune(content)
				return utf16Length(string(runes[:random.IntN(len(runes)+1)]))
			}
			compact := 0
			for range 400 {
				edit := editorview.Edit{StartLine: random.IntN(len(lines)), Text: replacements[random.IntN(len(replacements))]}
				edit.EndLine = min(edit.StartLine+random.IntN(3), len(lines)-1)
				edit.StartColumn, edit.EndColumn = column(edit.StartLine), column(edit.EndLine)
				if edit.EndLine == edit.StartLine && edit.EndColumn < edit.StartColumn {
					edit.StartColumn, edit.EndColumn = edit.EndColumn, edit.StartColumn
				}
				var points []debugBreakpoint
				var on []int64
				for line := int64(1); line <= int64(len(lines)); line++ {
					if random.IntN(12) == 0 {
						points = append(points, debugBreakpoint{line: line})
						on = append(on, line)
					}
				}
				if len(points) == 0 {
					continue
				}
				p.debug.breakpoints = map[string][]debugBreakpoint{d.path: points}
				d.breakpointText = before
				kernel.sources = nil
				h.app.relocateDocumentBreakpoints(p, d, edit)
				want := relocateInWholeDocument(t, kernel, text, edit, on)
				if got := breakpointLines(p.debug.breakpoints[d.path]); !slices.Equal(got, want) {
					t.Fatalf("edit %+v with breakpoints on %v: breakpoints on lines %v, want %v as in the whole text", edit, on, got, want)
				}
				if len(kernel.sources) == 1 && strings.Count(kernel.sources[0], "\n") < int(on[len(on)-1])-edit.StartLine {
					compact++
				}
			}
			if compact < 50 {
				t.Fatalf("only %d of the edits were asked with lines left out; the test does not reach the window", compact)
			}
		})
	}
}

// With a breakpoint on the last line of a long file, a key near the top gives Core the edited
// line and the breakpoint's line, not the text between them.
func TestTypingFarAboveABreakpointSendsOnlyItsLineAndTheEditedOne(t *testing.T) {
	h, kernel, d := relocateFixture(t, "package main\n"+strings.Repeat("// filler\n", 4000)+"\tlast()\n")
	p := h.app.project
	h.app.toggleBreakpointAt(p, d.path, 4002)
	h.app.openFileAtPosition(p, d.path, 0, 0)
	h.settle()
	if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if got := breakpointLines(p.debug.breakpoints[d.path]); !slices.Equal(got, []int64{4003}) {
		t.Fatalf("breakpoints on lines %v, want [4003]", got)
	}
	if want := []string{"package main\n\tlast()\n"}; !slices.Equal(kernel.sources, want) {
		t.Fatalf("Core was given %d bytes, want %q", len(strings.Join(kernel.sources, "")), want)
	}
}

// A carriage return on its own ends a line for Core and not for the document, so a text that
// has one is given whole from the edit down to the last breakpoint.
func TestRelocationKeepsEveryLineWhenACarriageReturnStandsAlone(t *testing.T) {
	text := "a\nb\rb\nc\nd\ne\n"
	h, kernel, d := relocateFixture(t, text)
	p := h.app.project
	p.debug.breakpoints = map[string][]debugBreakpoint{d.path: {{line: 2}, {line: 5}}}
	d.breakpointText = rope.FromString(text)
	h.app.relocateDocumentBreakpoints(p, d, editorview.Edit{StartLine: 0, EndLine: 0, Text: "x"})
	if want := []string{"a\nb\rb\nc\nd\ne\n"}; !slices.Equal(kernel.sources, want) {
		t.Fatalf("Core was given %q, want %q", kernel.sources, want)
	}
}
