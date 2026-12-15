package pluginview

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
)

func TestViewGrantDoesNotDispatchRevokedOrReplayFailedEvents(t *testing.T) {
	b := newBackend(t)
	s := b.session()
	show(s)
	b.answered(s)
	grant, revoke := context.WithCancel(context.Background())
	// While an ordinary call occupies the queue, revocation must dispose of
	// the answer waiting behind it without losing the stop notification.
	s.Send(Event{Name: "change", Node: "filter"})
	s.Send(Event{Name: "agentRelayReply", Node: "n1", Value: "answer", Grant: grant})
	revoke()
	s.Send(Event{Name: "agentRelayStop", Node: "r1"})
	b.answered(s)
	b.answered(s)
	if !slices.Equal(b.events(), []string{"open", "change", "agentRelayStop"}) {
		t.Fatalf("events %v", b.events())
	}
	grant2, revoke2 := context.WithCancel(context.Background())
	defer revoke2()
	b.answer = func(map[string]any) (json.RawMessage, bool, error) { return nil, false, errors.New("simulated loss") }
	s.Send(Event{Name: "agentRelayStart", Node: "n2", Grant: grant2})
	b.answered(s)
	if s.Err() == nil {
		t.Fatal("lost failed request")
	}
	s.Retry()
	b.answer = nil
	b.answered(s)
	if !slices.Equal(b.events(), []string{"open", "change", "agentRelayStop", "agentRelayStart", "refresh"}) {
		t.Fatal("replayed an authorization")
	}
}
