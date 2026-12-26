package nativeplugin

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

func TestNotifyQueueCoalescingBoundsAndValidation(t *testing.T) {
	var q notifyQueue

	// Invalid topic, NUL byte, or oversized payload is rejected.
	if ok, wake := q.push("", nil); ok || wake {
		t.Fatal("accepted empty topic")
	}
	if ok, wake := q.push(strings.Repeat("a", maxNotifyTopic+1), nil); ok || wake {
		t.Fatal("accepted oversized topic")
	}
	if ok, wake := q.push("bad\x00topic", nil); ok || wake {
		t.Fatal("accepted NUL in topic")
	}
	if ok, wake := q.push("ok", make([]byte, maxNotifyPayload+1)); ok || wake {
		t.Fatal("accepted oversized payload")
	}

	// First push wakes; subsequent pushes while undrained coalesce without extra wakes.
	if ok, wake := q.push("account", []byte(`{"rev":1}`)); !ok || !wake {
		t.Fatalf("first push = (%v, %v), want (true, true)", ok, wake)
	}
	if ok, wake := q.push("preferences", []byte(`{"theme":"dark"}`)); !ok || wake {
		t.Fatalf("second push = (%v, %v), want (true, false)", ok, wake)
	}
	if ok, wake := q.push("account", []byte(`{"rev":2}`)); !ok || wake {
		t.Fatalf("coalesced push = (%v, %v), want (true, false)", ok, wake)
	}

	got := q.drain()
	if len(got) != 2 || got[0].topic != "account" || string(got[0].payload) != `{"rev":2}` ||
		got[1].topic != "preferences" || string(got[1].payload) != `{"theme":"dark"}` {
		t.Fatalf("drained = %+v", got)
	}
	if len(q.drain()) != 0 {
		t.Fatal("second drain was not empty")
	}

	// Overflow beyond maxNotifyPending drops the oldest topic.
	for i := range maxNotifyPending + 3 {
		ok, wake := q.push(fmt.Sprintf("topic-%02d", i), []byte(fmt.Sprintf("%d", i)))
		if !ok || wake != (i == 0) {
			t.Fatalf("push %d = (%v, %v)", i, ok, wake)
		}
	}
	got = q.drain()
	if len(got) != maxNotifyPending || got[0].topic != "topic-03" || got[len(got)-1].topic != fmt.Sprintf("topic-%02d", maxNotifyPending+2) {
		t.Fatalf("bounded drain len=%d first=%q last=%q", len(got), got[0].topic, got[len(got)-1].topic)
	}

	// Payload bytes are copied on push.
	buf := []byte(`{"rev":1}`)
	if ok, _ := q.push("copy", buf); !ok {
		t.Fatal("copy push rejected")
	}
	buf[7] = '9'
	got = q.drain()
	if len(got) != 1 || !bytes.Equal(got[0].payload, []byte(`{"rev":1}`)) {
		t.Fatalf("payload aliased caller buffer: %q", got[0].payload)
	}

	// Closing rejects new notifications and clears queued items.
	q.push("before-close", nil)
	q.close()
	if ok, wake := q.push("after-close", nil); ok || wake {
		t.Fatal("accepted push after close")
	}
	if len(q.drain()) != 0 {
		t.Fatal("closed queue still drained items")
	}
}
