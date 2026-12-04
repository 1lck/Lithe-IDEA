package syntax

import (
	"math/rand/v2"
	"slices"
	"testing"
)

// requestRange leaves the cache as asking for the lines one by one does: the same lines in
// order, the ones it had with their tokens, the new ones readable and pending.
func TestTokenCacheRequestRangeIsRequestOfEachLine(t *testing.T) {
	r := rand.New(rand.NewPCG(7, 8))
	for range 300 {
		batch, single := newTokenCache(4096), newTokenCache(4096)
		for range r.IntN(40) {
			line := r.IntN(300)
			tokens := []uint32{0, uint32(1 + r.IntN(9)), uint32(3 + r.IntN(5)), uint32(r.IntN(9))}
			batch.put(line, tokens)
			single.put(line, tokens)
		}
		for range 1 + r.IntN(4) {
			first := r.IntN(300)
			last := first + r.IntN(120) - 10
			batch.requestRange(first, last)
			for line := first; line <= last; line++ {
				single.request(line)
			}
		}
		if len(batch.entries) != len(single.entries) || batch.pending != single.pending || batch.live != single.live {
			t.Fatalf("%d lines, %d pending, %d live; one by one %d, %d, %d",
				len(batch.entries), batch.pending, batch.live, len(single.entries), single.pending, single.live)
		}
		for i, e := range batch.entries {
			want := single.entries[i]
			if e.line != want.line || e.pending != want.pending {
				t.Fatalf("entry %d is line %d pending %t, want line %d pending %t", i, e.line, e.pending, want.line, want.pending)
			}
			got, _ := batch.get(int(e.line))
			tokens, _ := single.get(int(e.line))
			if !slices.Equal(got, tokens) {
				t.Fatalf("line %d has tokens %v, want %v", e.line, got, tokens)
			}
		}
	}
}
