package rope

import (
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"testing"
	"unicode/utf16"
	"unicode/utf8"
)

func TestSnapshotReadAfterEdits(t *testing.T) {
	original := strings.Repeat("row 中文😃\n", 12000)
	r := FromString(original)
	if got := testing.AllocsPerRun(10, func() { _ = r.String() }); got != 0 {
		t.Fatalf("snapshot allocated %v times", got)
	}
	cut := r.root.children[0].length
	for _, tc := range []struct {
		text Rope
		want string
	}{
		{r.Delete(cut, r.Len()), original[:cut]},
		{r.Delete(0, cut), original[cut:]},
		{r.Insert(cut, []byte("new")), original[:cut] + "new" + original[cut:]},
		{r, original},
	} {
		data := tc.text.Bytes()
		if string(data) != tc.want || tc.text.String() != tc.want {
			t.Fatal("snapshot contains bytes outside the retained subtree")
		}
		data[0] ^= 1
		if tc.text.String() != tc.want {
			t.Fatal("writable bytes shared the snapshot")
		}
		tc.text.Chunks(0, tc.text.Len(), func(s string) bool {
			if len(s) > maxLeaf {
				t.Fatal("a bounded reader got a whole subtree")
			}
			return true
		})
	}
}

func TestStreamRangesAfterAppend(t *testing.T) {
	first := strings.Repeat("abc😀\n", 65536) + "target-"
	last := "value" + strings.Repeat("中x\n", 32768)
	var b Builder
	b.Append(first)
	part := b.Rope()
	b.Append(last[:6]) // Split inside a UTF-8 character.
	b.Append(last[6:])
	full := b.Rope()
	text := first + last
	at := len(first) + 20000
	edited := full.Insert(at, []byte("!"))
	for _, tc := range []struct {
		r    Rope
		want string
	}{
		{part, first},
		{full, text},
		{edited, text[:at] + "!" + text[at:]},
	} {
		if tc.r.String() != tc.want || string(tc.r.Bytes()) != tc.want {
			t.Fatal("stream snapshot mismatch")
		}
		largest := 0
		tc.r.root.parts(0, tc.r.Len(), func(part string) bool {
			largest = max(largest, len(part))
			return true
		})
		if largest <= maxLeaf {
			t.Fatal("a large append was still read leaf by leaf")
		}
		checkMatches(t, tc.r, tc.want, 0, tc.r.Len(), "target-value")
		for i := 0; i < len(tc.want); i += 131 {
			if tc.r.ByteAt(i) != tc.want[i] {
				t.Fatalf("wrong byte at %d", i)
			}
		}
	}
}

func TestMatchesAcrossJoins(t *testing.T) {
	// Small independent pieces exercise patterns that cross several joins.
	r := Rope{root: fromNodes([]*node{newLeaf("abcab"), newLeaf("a"), newLeaf("b"), newLeaf("ababc"), newLeaf("abcababa")})}
	text := r.String()
	for _, needle := range []string{"a", "ab", "abc", "aba", "ababab", "bababc", "abcabc", "absent"} {
		for from := 0; from < len(text); from++ {
			for end := from; end <= len(text); end++ {
				checkMatches(t, r, text, from, end, needle)
			}
		}
	}
	text = strings.Repeat("ab😀你好", 3000)
	var b Builder
	for at := 0; at < len(text); at += 3501 {
		b.Append(text[at:min(at+3501, len(text))])
	}
	streamed := b.Rope()
	for _, needle := range []string{"😀你好ab", text[:maxLeaf], text[:maxLeaf+1]} {
		checkMatches(t, streamed, text, 11, len(text)-7, needle)
	}
	// A rare byte at the end of a shared prefix, followed by false hits
	// and then a match that starts in one part and ends in another.
	left := strings.Repeat("abc", 100) + strings.Repeat("zzzzz", 10) + "abczabc"
	right := "zabcz" + strings.Repeat("abc", 100)
	joined := Rope{root: fromNodes([]*node{newLeaf(left), newLeaf(right)})}
	checkMatches(t, joined, left+right, 0, joined.Len(), "abcz")
	calls := 0
	streamed.Matches(3, streamed.Len(), "a", func(at int) bool { calls++; return false })
	if calls != 1 {
		t.Fatalf("early exit after %d calls", calls)
	}
}

func checkMatches(t *testing.T, r Rope, text string, from, end int, needle string) {
	t.Helper()
	var got, want []int
	r.Matches(from, end, needle, func(at int) bool { got = append(got, at); return true })
	for at := from; at < end; {
		i := strings.Index(text[at:end], needle)
		if i < 0 {
			break
		}
		want = append(want, at+i)
		at += i + len(needle)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("[%d,%d), needle %d bytes: %d matches, want %d", from, end, len(needle), len(got), len(want))
	}
}

func TestPositionIndexAcrossEdits(t *testing.T) {
	original := strings.Repeat("a\n\r中文é😃\xff", 6000)
	r := FromString(original)
	r.UTF16Units(0, r.Len())
	edited := r.Replace(3, 9, []byte("🍓"))
	for _, text := range []Rope{edited, r, edited.Delete(0, 2)} {
		data := text.String()
		random := rand.New(rand.NewPCG(6, 5))
		for range 64 {
			from := random.IntN(len(data) / 2)
			for !utf8.RuneStart(data[from]) {
				from++
			}
			end := from + random.IntN(len(data)-from)
			at := from + random.IntN(end-from+1)
			for at < end && !utf8.RuneStart(data[at]) {
				at++
			}
			units := len(utf16.Encode([]rune(data[from:at])))
			if got := text.UTF16Units(from, at); got != units {
				t.Fatalf("[%d,%d): %d units, want %d", from, at, got, units)
			}
			if got, ok := text.UTF16Offset(from, end, units); !ok || got != at {
				t.Fatalf("%d units from %d: %d, %v, want %d", units, from, got, ok, at)
			}
			if got, ok := text.UTF16Offset(from, end, len(data)+1); ok || got != end {
				t.Fatalf("past end: %d, %v, want %d, false", got, ok, end)
			}
		}
	}
}

// Include truncated UTF-8 and surrogate halves on both sides of each
// checkpoint, comparing the cached conversions with flat string decoding.
func TestUTF16LeafBoundaries(t *testing.T) {
	// In the first token a four-byte lead lands in the last byte of
	// an eight-byte block, after seven one-unit characters.
	for _, token := range []string{"abcdefg😀xy中", "abc中😀", "中\xff😀x", "\x80\x80\x80\x80\x80"} {
		s := strings.Repeat(token, maxLeaf/len(token)+1)[:maxLeaf]
		r := FromString(s)
		r.UTF16Units(0, r.Len())
		for at := 0; at <= len(s); at++ {
			want := len(utf16.Encode([]rune(s[:at])))
			if got := r.UTF16Units(0, at); got != want {
				t.Fatalf("byte %d: %d units, want %d", at, got, want)
			}
			got, ok := r.UTF16Offset(0, len(s), at)
			pos, valid := UTF16ByteOffset(s, at)
			if got != pos || ok != valid {
				t.Fatalf("column %d: %d, %v, want %d, %v", at, got, ok, pos, valid)
			}
		}
	}
}

func TestConcurrentSnapshotPositions(t *testing.T) {
	text := FromString(strings.Repeat("abc😀", 10000))
	var wg sync.WaitGroup
	for i := 1; i <= 4; i++ {
		wg.Go(func() {
			for n := i; n <= 10000; n += 97 {
				got, ok := text.UTF16Offset(0, text.Len(), 5*n-1)
				if ok || got != 7*n-4 || text.UTF16Units(0, got) != 5*n-2 {
					t.Errorf("surrogate in group %d: %d, %v", n, got, ok)
					return
				}
			}
		})
	}
	wg.Wait()
}
