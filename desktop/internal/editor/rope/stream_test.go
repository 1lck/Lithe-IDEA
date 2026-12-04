package rope

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
	"unicode/utf8"
)

// streamText is n bytes of lines of mixed length with two- to four-byte characters among
// them, so that parts cut at any byte split characters and lines.
func streamText(n int) string {
	var b strings.Builder
	words := []string{"alpha", "测试文本", "naïve", "😀", "line", "\t", "ß"}
	seed := uint64(0x9e3779b97f4a7c15)
	for b.Len() <= n {
		seed ^= seed << 13
		seed ^= seed >> 7
		seed ^= seed << 17
		b.WriteString(words[seed%uint64(len(words))])
		switch seed >> 8 % 9 {
		case 0:
			b.WriteByte('\n')
		default:
			b.WriteByte(' ')
		}
	}
	// The text is cut where a character starts and filled up to n, so that it is valid.
	text := b.String()
	at := n
	for at > 0 && !utf8.RuneStart(text[at]) {
		at--
	}
	return text[:at] + strings.Repeat("x", n-at)
}

// leavesAreWhole fails t when a leaf beside others is too short to be one, or when a leaf of
// valid text ends inside a character.
func leavesAreWhole(t *testing.T, r Rope, valid bool) {
	t.Helper()
	count := 0
	r.Chunks(0, r.Len(), func(string) bool { count++; return true })
	r.Chunks(0, r.Len(), func(chunk string) bool {
		if count > 1 && len(chunk) < minLeaf {
			t.Fatalf("leaf of %d bytes among %d leaves", len(chunk), count)
		}
		if valid && !utf8.ValidString(chunk) {
			t.Fatalf("leaf splits a character: %q", trim(chunk))
		}
		return true
	})
}

func TestBuilderMatchesBuildingTheWholeText(t *testing.T) {
	sizes := []int{0, 1, minLeaf - 1, minLeaf, maxLeaf, maxLeaf + 1, 2 * maxLeaf, 2*maxLeaf + 1, 5*maxLeaf + 7, 300_000}
	parts := []int{1, 3, 7, minLeaf - 1, minLeaf, maxLeaf - 1, maxLeaf, 2*maxLeaf - 2, 2 * maxLeaf, 2*maxLeaf + 1, 65_536, 1 << 20}
	for _, size := range sizes {
		text := streamText(size)
		for _, part := range parts {
			var b Builder
			for rest := text; rest != ""; {
				n := min(part, len(rest))
				b.Append(rest[:n])
				rest = rest[n:]
			}
			if b.Len() != len(text) {
				t.Fatalf("size %d by %d: Len %d", size, part, b.Len())
			}
			r := b.Rope()
			same(t, r, text)
			leavesAreWhole(t, r, true)
		}
	}
}

func TestBuilderRopeIsASnapshot(t *testing.T) {
	text := streamText(40 * maxLeaf)
	// The first part ends a few bytes after a leaf, so the snapshot joins its tail with the
	// leaf before it; the builder must still hold that leaf as it was.
	first := 3*maxLeaf + 10
	var b Builder
	b.Append(text[:first])
	early := b.Rope()
	b.Append(text[first:])
	late := b.Rope()
	same(t, early, text[:first])
	same(t, late, text)
	leavesAreWhole(t, late, true)
	if again := b.Rope(); !again.Equal(late) {
		t.Fatal("a second snapshot of the same text differs")
	}
}

func TestBuilderOfLongLinesAndBinaryParts(t *testing.T) {
	// Invalid UTF-8 and a text with no line break must still be cut into leaves of a legal size.
	text := strings.Repeat("\xff\xfe\x80", 30_000) + strings.Repeat("x", 30_000)
	var b Builder
	for rest := text; rest != ""; {
		n := min(4099, len(rest))
		b.Append(rest[:n])
		rest = rest[n:]
	}
	r := b.Rope()
	check(t, r)
	leavesAreWhole(t, r, false)
	if r.String() != text {
		t.Fatal("builder changed the bytes")
	}
}

func TestWriteToWritesEveryByte(t *testing.T) {
	for _, size := range []int{0, 10, 3 * maxLeaf, 200_000} {
		text := streamText(size)
		var out bytes.Buffer
		n, err := FromString(text).WriteTo(&out)
		if err != nil || n != int64(len(text)) || out.String() != text {
			t.Fatalf("size %d: wrote %d, err %v, equal %t", size, n, err, out.String() == text)
		}
	}
}

// failingWriter accepts limit bytes and then fails.
type failingWriter struct{ limit int }

var errWriter = errors.New("writer failed")

func (w *failingWriter) Write(p []byte) (int, error) {
	if len(p) > w.limit {
		n := w.limit
		w.limit = 0
		return n, errWriter
	}
	w.limit -= len(p)
	return len(p), nil
}

func TestWriteToStopsAtTheFirstError(t *testing.T) {
	text := streamText(20 * maxLeaf)
	n, err := FromString(text).WriteTo(&failingWriter{limit: 5000})
	if !errors.Is(err, errWriter) || n != 5000 {
		t.Fatalf("wrote %d, err %v", n, err)
	}
}

// failingReader gives the bytes of text and then fails.
type failingReader struct{ text io.Reader }

var errReader = errors.New("reader failed")

func (r *failingReader) Read(p []byte) (int, error) {
	n, err := r.text.Read(p)
	if errors.Is(err, io.EOF) {
		return n, errReader
	}
	return n, err
}

func TestEqualReaderComparesWithoutCopying(t *testing.T) {
	text := streamText(2*streamBuffer + 12_345)
	r := FromString(text)
	changed := []byte(text)
	changed[len(changed)/2] ^= 1
	cases := []struct {
		name string
		src  string
		want bool
	}{
		{"same", text, true},
		{"shorter", text[:len(text)-1], false},
		{"longer", text + "x", false},
		{"changed", string(changed), false},
		{"empty", "", false},
	}
	for _, c := range cases {
		got, err := r.EqualReader(strings.NewReader(c.src))
		if err != nil || got != c.want {
			t.Fatalf("%s: got %t, err %v", c.name, got, err)
		}
	}
	if got, err := (Rope{}).EqualReader(strings.NewReader("")); err != nil || !got {
		t.Fatalf("empty rope and empty reader: %t, %v", got, err)
	}
	if got, err := (Rope{}).EqualReader(strings.NewReader("x")); err != nil || got {
		t.Fatalf("empty rope and one byte: %t, %v", got, err)
	}
	// A failure to read is reported, not taken for a difference: the caller must not treat an
	// unreadable file as changed.
	if got, err := r.EqualReader(&failingReader{text: strings.NewReader(text[:1000])}); !errors.Is(err, errReader) || got {
		t.Fatalf("failing reader: %t, %v", got, err)
	}
	if got, err := r.EqualReader(&failingReader{text: strings.NewReader(text)}); !errors.Is(err, errReader) || got {
		t.Fatalf("reader failing at its end: %t, %v", got, err)
	}
}
