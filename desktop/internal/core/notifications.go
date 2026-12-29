package core

import (
	"context"
	"encoding/json"
	"errors"
)

// NotificationReadState is a window's unread notification identity set as maintained by Core.
// Hosts retain message text, timestamps, toast handles, and display rows; only read metadata
// crosses the Core boundary.
type NotificationReadState struct {
	UnreadIDs []uint64 `json:"unreadIds"`
}

// MarshalJSON encodes an empty identity slice as [] instead of null.
func (s NotificationReadState) MarshalJSON() ([]byte, error) {
	type wire struct {
		UnreadIDs []uint64 `json:"unreadIds"`
	}
	return json.Marshal(wire{UnreadIDs: nonNil(s.UnreadIDs)})
}

const (
	notificationActionArrived     = "arrived"
	notificationActionMarkAllRead = "markAllRead"
)

// NotificationReadAction is one read-state event submitted to workbench.notifications.reduceReadState.
type NotificationReadAction struct {
	kind           string
	id             uint64
	forgottenID    *uint64
	historyVisible bool
}

// NotificationArrived records a new notification or a repeat of an existing history record.
// id must be a positive stable history record identity; forgottenID names any entry evicted
// from the host's bounded history.
func NotificationArrived(id uint64, forgottenID *uint64, historyVisible bool) NotificationReadAction {
	var forgotten *uint64
	if forgottenID != nil {
		value := *forgottenID
		forgotten = &value
	}
	return NotificationReadAction{
		kind:           notificationActionArrived,
		id:             id,
		forgottenID:    forgotten,
		historyVisible: historyVisible,
	}
}

// MarkAllNotificationsRead marks every notification record in the window read.
func MarkAllNotificationsRead() NotificationReadAction {
	return NotificationReadAction{kind: notificationActionMarkAllRead}
}

// MarshalJSON encodes NotificationReadAction in the exact wire schema required by Core.
// historyVisible has no default in Rust's arrived variant and is always emitted for arrivals.
func (a NotificationReadAction) MarshalJSON() ([]byte, error) {
	switch a.kind {
	case notificationActionArrived:
		return json.Marshal(struct {
			Kind           string  `json:"kind"`
			ID             uint64  `json:"id"`
			ForgottenID    *uint64 `json:"forgottenId,omitempty"`
			HistoryVisible bool    `json:"historyVisible"`
		}{
			Kind:           a.kind,
			ID:             a.id,
			ForgottenID:    a.forgottenID,
			HistoryVisible: a.historyVisible,
		})
	case notificationActionMarkAllRead:
		return json.Marshal(struct {
			Kind string `json:"kind"`
		}{Kind: a.kind})
	default:
		return nil, errors.New("core: zero NotificationReadAction; build one with NotificationArrived or MarkAllNotificationsRead")
	}
}

// NotificationReadReduction is Core's next read-state snapshot and ready-to-render unread count.
type NotificationReadReduction struct {
	State       NotificationReadState `json:"state"`
	UnreadCount int                   `json:"unreadCount"`
}

type notificationReadRequest struct {
	State  NotificationReadState  `json:"state"`
	Action NotificationReadAction `json:"action"`
}

// ReduceNotificationReadState applies one notification arrival or mark-all-read transition
// through Core without retaining state or performing I/O.
func (c *Client) ReduceNotificationReadState(ctx context.Context, state NotificationReadState, action NotificationReadAction) (NotificationReadReduction, error) {
	var response NotificationReadReduction
	err := c.Execute(ctx, "workbench.notifications.reduceReadState", notificationReadRequest{
		State:  state,
		Action: action,
	}, &response)
	if err != nil {
		return NotificationReadReduction{}, err
	}
	response.State.UnreadIDs = nonNil(response.State.UnreadIDs)
	return response, nil
}
