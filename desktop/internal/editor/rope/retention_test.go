package rope

import (
	"math/rand/v2"
	"strings"
	"testing"
	"unsafe"
)

// A full traversal is deliberately confined to the oracle. Count each actual
// node and each original byte array once, independent of the incremental index.
func exclusiveBytes(roots []Rope, current, saved Rope) int64 {
	seen := make(map[*node]bool)
	backing := make(map[*byte]bool)
	var visit func(n *node) int64
	visit = func(n *node) int64 {
		if n == nil || seen[n] {
			return 0
		}
		seen[n] = true
		size := int64(unsafe.Sizeof(*n)) + int64(cap(n.children))*int64(unsafe.Sizeof(n))
		if n.children == nil {
			key := unsafe.StringData(n.source)
			if !backing[key] {
				backing[key] = true
				size += int64(len(n.source))
			}
		}
		for _, child := range n.children {
			size += visit(child)
		}
		return size
	}
	visit(current.root)
	visit(saved.root)
	var total int64
	for _, r := range roots {
		total += visit(r.root)
	}
	return total
}

func TestRetentionBackingAndFirstEdit(t *testing.T) {
	text := strings.Repeat("abc\n", 1<<20)
	r := FromString(text)
	var h Retention
	h.Move(Rope{}, r)
	h.Hold(r)
	next := r.Replace(100, 101, []byte("z"))
	h.Move(r, next)
	if len(h.nodes) > 1+maxChildren*(r.root.height+1) || len(h.blocks) > 100 {
		t.Fatalf("registered the document on first edit: %d nodes, %d blocks", len(h.nodes), len(h.blocks))
	}
	if got, want := h.Bytes(), exclusiveBytes([]Rope{r}, next, Rope{}); got != want {
		t.Fatalf("first edit: got %d, want %d", got, want)
	}
	one := r.Delete(0, r.Len()-1)
	h.Move(next, one)
	if got := h.Bytes(); got != int64(r.root.structure) {
		t.Fatalf("one byte still pins the input: charged %d instead of just %d structural bytes", got, r.root.structure)
	}
	h.Move(one, Rope{})
	if h.Bytes() != int64(r.root.structure+len(text)) {
		t.Fatal("last slice did not release the full string to history")
	}
	shared := FromString(text)
	copy := FromString(strings.Clone(text))
	h.Hold(shared)
	h.Hold(copy)
	if got, want := h.Bytes(), int64(3*r.root.structure+2*len(text)); got != want {
		t.Fatalf("same storage versus equal copies: got %d, want %d", got, want)
	}
}

func TestRetentionSwapAndEviction(t *testing.T) {
	saved := FromString(strings.Repeat("a", 300*maxLeaf))
	first := saved.Replace(40, 41, []byte("x"))
	second := first.Replace(40, 41, []byte("second"))
	current := second
	roots := []Rope{saved, first, Rope{}}
	var h Retention
	h.Move(Rope{}, saved)
	h.Move(Rope{}, current)
	for _, r := range roots {
		h.Hold(r)
	}
	check := func() {
		t.Helper()
		if got, want := h.Bytes(), exclusiveBytes(roots, current, saved); got != want {
			t.Fatalf("got %d bytes, want %d", got, want)
		}
	}
	swap := func(i int) {
		t.Helper()
		h.Swap(current, roots[i])
		current, roots[i] = roots[i], current
		check()
	}
	for range 4 {
		swap(0) // alternate with a root also pinned by the save point
	}
	h.Move(saved, first)
	saved = first
	check()
	swap(1)
	swap(1)
	swap(2) // change direction with an empty root
	swap(2)
	h.Release(roots[0])
	roots = roots[1:]
	check()
	swap(0)
	swap(0)
	for _, r := range roots {
		h.Release(r)
	}
	h.Move(current, Rope{})
	h.Move(saved, Rope{})
	if h.Bytes() != 0 || len(h.nodes)+len(h.sources)+len(h.blocks) != 0 || h.swap != (pinSwap{}) {
		t.Fatal("swap retained discarded roots")
	}
}

func TestRetentionMoveAndReleaseMatchesReachableStorage(t *testing.T) {
	saved := FromString(strings.Repeat("x", 300*maxLeaf))
	current := saved
	var h Retention
	h.Move(Rope{}, saved)
	h.Move(Rope{}, current)
	roots := []Rope{saved, saved, saved}
	for _, r := range roots {
		h.Hold(r)
	}
	for i := range 60 {
		at := (i / 8) * maxLeaf
		next := current.Replace(at, at+1, []byte("y"))
		if i%13 == 0 {
			next = current.Insert(at, []byte("split"))
		}
		h.Hold(current)
		h.MoveAndRelease(current, next, roots[0])
		roots = append(roots[1:], current)
		current = next
		if got, want := h.Bytes(), exclusiveBytes(roots, current, saved); got != want {
			t.Fatalf("eviction %d: got %d, want %d", i, got, want)
		}
	}
	for _, r := range roots {
		h.Release(r)
	}
	h.Move(current, Rope{})
	h.Move(saved, Rope{})
	if h.Bytes() != 0 || len(h.nodes)+len(h.sources)+len(h.blocks) != 0 {
		t.Fatal("eviction retained discarded roots")
	}
}

func TestRetentionMatchesReachableStorage(t *testing.T) {
	var b Builder
	part := strings.Repeat("a", 7*maxLeaf)
	b.Append(part)
	b.Append(part)
	stream := b.Rope()
	if last := stream.Delete(0, stream.Len()-1); len(last.root.source) != len(part) {
		t.Fatal("stream tail lost the original part after joining the boundary")
	}
	var current, saved Rope
	var h Retention
	var roots []Rope
	random := rand.New(rand.NewPCG(3254, 17))
	for i := range 240 {
		if i%3 != 0 {
			h.Hold(current)
			roots = append(roots, current)
		}
		next := current
		switch {
		case i%29 == 0:
			next = stream
		case i%13 == 0:
			next = FromString(part)
		case i%7 == 0:
			next = roots[random.IntN(len(roots))]
		default:
			at := random.IntN(current.Len() + 1)
			next = current.Replace(at, at+random.IntN(3000), []byte(part[:random.IntN(5000)]))
		}
		h.Move(current, next)
		current = next
		if i%9 == 0 {
			h.Move(saved, current)
			saved = current
		}
		if len(roots) > 12 {
			h.Release(roots[0])
			roots = roots[1:]
		}
		if got, want := h.Bytes(), exclusiveBytes(roots, current, saved); got != want {
			t.Fatalf("transition %d: got %d, want %d", i, got, want)
		}
	}
	for _, r := range roots {
		h.Release(r)
	}
	h.Move(current, Rope{})
	h.Move(saved, Rope{})
	if h.Bytes() != 0 || len(h.nodes)+len(h.sources)+len(h.blocks) != 0 {
		t.Fatal("accounting retained discarded roots")
	}
}
