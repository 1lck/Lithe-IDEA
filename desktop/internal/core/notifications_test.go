package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

func TestNotificationReadStateSharedFixture(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	data, err := os.ReadFile(contractfixture.CoreFixture("workbench/notification-read-state-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Version int    `json:"version"`
		Command string `json:"command"`
		Cases   []struct {
			Name     string          `json:"name"`
			Payload  json.RawMessage `json:"payload"`
			Expected json.RawMessage `json:"expected"`
		} `json:"cases"`
		Errors []struct {
			Name    string          `json:"name"`
			Payload json.RawMessage `json:"payload"`
			Error   string          `json:"error"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	if fixture.Version != 1 || fixture.Command != "workbench.notifications.reduceReadState" {
		t.Fatalf("unexpected fixture header: version=%d command=%q", fixture.Version, fixture.Command)
	}
	client := NewClient()
	for _, tc := range fixture.Cases {
		var actual json.RawMessage
		if err := client.Execute(ctx, fixture.Command, tc.Payload, &actual); err != nil {
			t.Fatalf("%s: Execute(%s): %v", tc.Name, fixture.Command, err)
		}
		var wantBuf, gotBuf bytes.Buffer
		if err := json.Compact(&wantBuf, tc.Expected); err != nil {
			t.Fatalf("%s: compact expected: %v", tc.Name, err)
		}
		if err := json.Compact(&gotBuf, actual); err != nil {
			t.Fatalf("%s: compact actual: %v", tc.Name, err)
		}
		if !bytes.Equal(gotBuf.Bytes(), wantBuf.Bytes()) {
			t.Fatalf("%s: got %s, want %s", tc.Name, gotBuf.String(), wantBuf.String())
		}

		var wireReq struct {
			State  NotificationReadState `json:"state"`
			Action struct {
				Kind           string  `json:"kind"`
				ID             uint64  `json:"id"`
				ForgottenID    *uint64 `json:"forgottenId"`
				HistoryVisible bool    `json:"historyVisible"`
			} `json:"action"`
		}
		if err := json.Unmarshal(tc.Payload, &wireReq); err != nil {
			t.Fatalf("%s: decode payload: %v", tc.Name, err)
		}
		var action NotificationReadAction
		switch wireReq.Action.Kind {
		case notificationActionArrived:
			action = NotificationArrived(wireReq.Action.ID, wireReq.Action.ForgottenID, wireReq.Action.HistoryVisible)
		case notificationActionMarkAllRead:
			action = MarkAllNotificationsRead()
		default:
			t.Fatalf("%s: unknown action kind %q", tc.Name, wireReq.Action.Kind)
		}
		var want NotificationReadReduction
		if err := json.Unmarshal(tc.Expected, &want); err != nil {
			t.Fatalf("%s: decode expected: %v", tc.Name, err)
		}
		got, err := client.ReduceNotificationReadState(ctx, wireReq.State, action)
		if err != nil {
			t.Fatalf("%s: ReduceNotificationReadState: %v", tc.Name, err)
		}
		if got.UnreadCount != want.UnreadCount || !slices.Equal(got.State.UnreadIDs, want.State.UnreadIDs) {
			t.Fatalf("%s: typed got %+v, want %+v", tc.Name, got, want)
		}
	}
	for _, tc := range fixture.Errors {
		var actual json.RawMessage
		err := client.Execute(ctx, fixture.Command, tc.Payload, &actual)
		var coreErr *Error
		if !errors.As(err, &coreErr) || string(coreErr.Code) != tc.Error {
			t.Fatalf("%s: got err=%v, want code %q", tc.Name, err, tc.Error)
		}
	}
}

func TestNotificationReadStateClientMethods(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	client := NewClient()

	if _, err := client.ReduceNotificationReadState(ctx, NotificationReadState{}, NotificationReadAction{}); err == nil {
		t.Fatal("zero NotificationReadAction succeeded, want error")
	}

	step, err := client.ReduceNotificationReadState(ctx, NotificationReadState{}, NotificationArrived(1, nil, false))
	if err != nil {
		t.Fatalf("first arrival: %v", err)
	}
	if step.UnreadCount != 1 || !slices.Equal(step.State.UnreadIDs, []uint64{1}) {
		t.Fatalf("first arrival = %+v", step)
	}

	// Mutating the caller's forgottenID pointer after constructing the action must not leak into it.
	evicted := uint64(1)
	action := NotificationArrived(2, &evicted, false)
	evicted = 99
	step, err = client.ReduceNotificationReadState(ctx, step.State, action)
	if err != nil {
		t.Fatalf("evicting arrival: %v", err)
	}
	if step.UnreadCount != 1 || !slices.Equal(step.State.UnreadIDs, []uint64{2}) {
		t.Fatalf("evicting arrival = %+v, want [2] count 1", step)
	}

	// Visible arrival clears all unread identities.
	step, err = client.ReduceNotificationReadState(ctx, step.State, NotificationArrived(3, nil, true))
	if err != nil {
		t.Fatalf("visible arrival: %v", err)
	}
	if step.UnreadCount != 0 || step.State.UnreadIDs == nil || len(step.State.UnreadIDs) != 0 {
		t.Fatalf("visible arrival = %+v, want non-nil empty slice", step)
	}

	// Repeat after read marks the entry unread again.
	step, err = client.ReduceNotificationReadState(ctx, step.State, NotificationArrived(2, nil, false))
	if err != nil {
		t.Fatalf("repeat after read: %v", err)
	}
	if step.UnreadCount != 1 || !slices.Equal(step.State.UnreadIDs, []uint64{2}) {
		t.Fatalf("repeat after read = %+v, want [2] count 1", step)
	}

	// MarkAllNotificationsRead clears non-empty and is idempotent on empty.
	step, err = client.ReduceNotificationReadState(ctx, step.State, MarkAllNotificationsRead())
	if err != nil {
		t.Fatalf("mark all read: %v", err)
	}
	if step.UnreadCount != 0 || len(step.State.UnreadIDs) != 0 {
		t.Fatalf("mark all read = %+v, want empty", step)
	}
	step, err = client.ReduceNotificationReadState(ctx, step.State, MarkAllNotificationsRead())
	if err != nil {
		t.Fatalf("idempotent mark all read: %v", err)
	}
	if step.UnreadCount != 0 || len(step.State.UnreadIDs) != 0 {
		t.Fatalf("idempotent mark all read = %+v, want empty", step)
	}

	var coreErr *Error
	if _, err := client.ReduceNotificationReadState(ctx, NotificationReadState{}, NotificationArrived(0, nil, false)); !errors.As(err, &coreErr) || coreErr.Code != CodeInvalidRequest {
		t.Fatalf("zero id err = %v, want %s", err, CodeInvalidRequest)
	}
	zero := uint64(0)
	if _, err := client.ReduceNotificationReadState(ctx, NotificationReadState{}, NotificationArrived(1, &zero, false)); !errors.As(err, &coreErr) || coreErr.Code != CodeInvalidRequest {
		t.Fatalf("zero forgottenId err = %v, want %s", err, CodeInvalidRequest)
	}
}
