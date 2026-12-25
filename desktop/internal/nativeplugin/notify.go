package nativeplugin

import (
	"bytes"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/ebitengine/purego"
)

const (
	maxNotifyTopic   = 128
	maxNotifyPayload = 4 * 1024
	maxNotifyPending = 32
)

type notice struct {
	topic   string
	payload []byte
}

// notifyQueue holds bounded, topic-coalesced backend notifications for one
// native view. Hidden views never wake repeatedly: wake is signaled only when
// the queue transitions from empty to non-empty, and delivery waits until View.
type notifyQueue struct {
	mu     sync.Mutex
	closed bool
	items  []notice
}

func (q *notifyQueue) push(topic string, payload []byte) (accepted, wake bool) {
	if len(topic) == 0 || len(topic) > maxNotifyTopic || strings.ContainsRune(topic, 0) || len(payload) > maxNotifyPayload {
		return false, false
	}
	copied := bytes.Clone(payload)
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed {
		return false, false
	}
	wasEmpty := len(q.items) == 0
	for i := range q.items {
		if q.items[i].topic == topic {
			q.items[i].payload = copied
			return true, wasEmpty
		}
	}
	if len(q.items) >= maxNotifyPending {
		q.items = slices.Delete(q.items, 0, 1)
	}
	q.items = append(q.items, notice{topic: topic, payload: copied})
	return true, wasEmpty
}

func (q *notifyQueue) drain() []notice {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed || len(q.items) == 0 {
		return nil
	}
	items := q.items
	q.items = nil
	return items
}

func (q *notifyQueue) close() {
	q.mu.Lock()
	q.closed = true
	q.items = nil
	q.mu.Unlock()
}

func deliverNotify(fn, instance uintptr, n notice) {
	topic := []byte(n.topic + "\x00")
	var pins runtime.Pinner
	defer pins.Unpin()
	pins.Pin(&topic[0])
	var payloadPtr *byte
	if len(n.payload) != 0 {
		pins.Pin(&n.payload[0])
		payloadPtr = &n.payload[0]
	}
	var notify func(uintptr, *byte, uint32, *byte, uint32)
	purego.RegisterFunc(&notify, fn)
	notify(instance, &topic[0], uint32(len(n.topic)), payloadPtr, uint32(len(n.payload)))
}
