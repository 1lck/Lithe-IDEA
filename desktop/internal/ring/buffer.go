// Package ring stores desktop histories that slide as new entries arrive.
package ring

// Buffer keeps values in insertion order and reuses vacated slots. Its zero
// value is empty. The caller decides which entries to drop and when.
type Buffer[T any] struct {
	slots []T
	first int
	count int
}

func (b *Buffer[T]) Len() int { return b.count }

func (b *Buffer[T]) index(i int) int {
	i += b.first
	if i >= len(b.slots) {
		i -= len(b.slots)
	}
	return i
}

// At returns the entry at i, counting from the oldest.
func (b *Buffer[T]) At(i int) T {
	if i < 0 || i >= b.count {
		panic("ring index out of bounds")
	}
	return b.slots[b.index(i)]
}

func (b *Buffer[T]) Push(value T) {
	if b.count == len(b.slots) {
		slots := make([]T, max(4, 2*b.count))
		n := copy(slots, b.slots[b.first:])
		copy(slots[n:], b.slots[:b.first])
		b.slots, b.first = slots, 0
	}
	b.slots[b.index(b.count)] = value
	b.count++
}

func (b *Buffer[T]) PopFront() T {
	value := b.At(0)
	var zero T
	b.slots[b.first] = zero
	b.first = b.index(1)
	b.count--
	return value
}

func (b *Buffer[T]) PopBack() {
	if b.count == 0 {
		panic("pop from empty ring")
	}
	b.count--
	var zero T
	b.slots[b.index(b.count)] = zero
}
