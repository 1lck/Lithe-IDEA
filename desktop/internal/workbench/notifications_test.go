package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/logwindow"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// The same notice again is one entry that counts: it moves to the top, is unread again,
// carries the last time it came, and its toast shows the count. Another notice stays apart.
func TestRepeatedNoticesAreOneEntryWithACount(t *testing.T) {
	h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
	h.open(t.TempDir())
	clock := time.Date(2026, 11, 11, 9, 30, 0, 0, time.Local)
	h.app.now = func() time.Time { return clock }

	h.app.notify("Build failed")
	firstID := h.app.notifications.list[0].id
	firstToast := h.app.notifications.list[0].toast
	h.app.notify("Index ready")
	clock = clock.Add(time.Minute)
	h.app.notify("Build failed")
	// The notices came outside a frame: ask for the repaint the window would make.
	h.app.invalidator.Invalidate()
	h.settle()

	list := h.app.notifications.list
	if len(list) != 2 || list[0].text != "Build failed" || list[0].count != 2 || list[1].text != "Index ready" {
		t.Fatalf("history = %+v", list)
	}
	if !list[0].at.Equal(clock) || list[0].id == 0 || list[0].id != firstID || list[0].toast == firstToast {
		t.Fatalf("the repeated notice lost its time or identity: id=%d want=%d toast=%d oldToast=%d entry=%+v", list[0].id, firstID, list[0].toast, firstToast, list[0])
	}
	if h.app.notifications.unread() != 2 || !slices.Contains(h.app.notifications.readState.UnreadIDs, list[0].id) {
		t.Fatalf("unread state = %+v count=%d, want id %d unread with count 2", h.app.notifications.readState, h.app.notifications.unread(), list[0].id)
	}
	if !h.shows("Build failed (2)") {
		t.Fatal("the toast does not show the count")
	}
	// The repeated notice replaced its toast: one for it, one for the other notice.
	if n := h.app.overlay.toaster.Len(); n != 2 {
		t.Fatalf("%d toasts are up, want 2", n)
	}
}

// The bell names the unread notices; opening the history lists them and reads them, and
// Clear empties it and takes the toasts down.
func TestNotificationBellOpensReadsAndClearsTheHistory(t *testing.T) {
	h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
	h.open(t.TempDir())
	h.app.notify("Plugin updated")
	h.app.notify("Index ready")
	h.app.invalidator.Invalidate()
	h.settle()

	h.clickNamed("Notifications, 2 unread")
	h.settle()
	if !h.shows("Plugin updated") || !h.shows("Index ready") {
		t.Fatal("the history does not list the notices")
	}
	if n := h.app.notifications.unread(); n != 0 {
		t.Fatalf("opening the history left %d unread", n)
	}
	h.clickNamed("Clear")
	h.settle()
	if len(h.app.notifications.list) != 0 || h.app.overlay.toaster.Len() != 0 {
		t.Fatalf("clear left %d notices and %d toasts", len(h.app.notifications.list), h.app.overlay.toaster.Len())
	}
	if !h.shows("No notifications") {
		t.Fatal("the emptied history does not say so")
	}
}

func TestNotificationsToolWindowSharesTheHistory(t *testing.T) {
	h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
	h.open(t.TempDir())
	toggle := func() {
		h.click(center(h.button(itemNotifications)))
		h.settle()
	}
	notify := func() {
		h.app.notifyInfo("Plugin updated")
		h.app.invalidator.Invalidate()
		h.settle()
	}
	hideToasts := func() {
		for _, entry := range h.app.notifications.list {
			h.app.overlay.toaster.Close(entry.toast)
		}
		h.app.invalidator.Invalidate()
		h.settle()
	}
	toggle()
	if !h.showsWrapped("No notifications") {
		t.Fatal("opening the tool window with an empty history did not show its empty state")
	}
	toggle()
	notify()
	hideToasts()
	if _, ok := h.findPageHit("Notifications, 1 unread"); !ok || h.showsWrapped("Plugin updated") {
		t.Fatal("the closed tool window should leave the notice unread and out of view")
	}

	toggle()
	if !h.showsWrapped("Plugin updated") {
		t.Fatal("the tool window did not show the notice after its toast closed")
	}
	if _, ok := h.findPageHit("Notifications, 1 unread"); ok {
		t.Fatal("opening the tool window did not clear the unread badge")
	}
	notify()
	if !h.shows("2 times") {
		t.Fatal("the tool window did not update the repetition count")
	}
	if _, ok := h.findPageHit("Notifications, 1 unread"); ok {
		t.Fatal("a notice received while the tool window was open showed as unread")
	}

	h.clickNamed("Clear")
	h.settle()
	if !h.showsWrapped("No notifications") || h.app.overlay.toaster.Len() != 0 {
		t.Fatal("clearing from the tool window did not empty it")
	}
	toggle()
	h.clickNamed("Notifications")
	h.settle()
	if !h.shows("No notifications") {
		t.Fatal("the status-bar history did not reflect the clear")
	}
}

// The docked list reuses a row when a repeated notice loses its actions.
// The next row must keep its own action and never inherit a pending Part.
func TestNotificationRowDropsOnlyItsOwnActions(t *testing.T) {
	h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
	h.open(t.TempDir())
	now := time.Date(2026, 11, 11, 10, 0, 0, 0, time.UTC)
	h.app.now = func() time.Time { return now }
	hideToasts := func() {
		for _, entry := range h.app.notifications.list {
			h.app.overlay.toaster.Close(entry.toast)
		}
		h.app.invalidator.Invalidate()
		h.settle()
	}

	// Fill more than one viewport so the list declares a trailing spacer.
	for i := range 24 {
		h.app.notifyInfo(fmt.Sprintf("Earlier notice %02d", i))
	}
	var opened, retried, dismissed int
	h.app.notifyAction("Report ready", ui.ToastInfo, "Open report", func(*App) { opened++ })
	h.app.notifyActions("Check complete", "", ui.ToastInfo,
		"Retry check", func(*App) { retried++ },
		"Dismiss check", func(*App) { dismissed++ })
	hideToasts()
	h.click(center(h.button(itemNotifications)))
	h.settle()
	if h.pageControls("Retry check") != 1 || h.pageControls("Dismiss check") != 1 || h.pageControls("Open report") != 1 {
		t.Fatal("expected both actions of the latest notice and the older report action")
	}

	h.app.notifyInfo("Check complete")
	hideToasts()
	if h.pageControls("Retry check") != 0 || h.pageControls("Dismiss check") != 0 || h.pageControls("Open report") != 1 {
		t.Fatal("a repeat without actions should remove only the repeated notice's buttons")
	}
	h.clickNamed("Open report")
	h.settle()
	if opened != 1 || retried != 0 || dismissed != 0 {
		t.Fatalf("clicking the older action: open=%d, retry=%d, dismiss=%d", opened, retried, dismissed)
	}
}

func TestNotificationsToolWindowScrollsToOlderNotices(t *testing.T) {
	h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
	h.open(t.TempDir())
	for i := range notificationHistoryLimit {
		h.app.notifyInfo(fmt.Sprintf("Notification %03d", i))
	}
	for _, entry := range h.app.notifications.list {
		h.app.overlay.toaster.Close(entry.toast)
	}
	h.app.invalidator.Invalidate()
	h.settle()
	h.click(center(h.button(itemNotifications)))
	h.settle()
	if !h.showsWrapped("Notification 099") || h.showsWrapped("Notification 000") {
		t.Fatal("the history should start at its newest notifications")
	}
	row, ok := h.findPageHit("Notification 099")
	if !ok {
		t.Fatal("the notification row is missing its accessible name")
	}
	at := center(row.Bounds)
	// Continue after the virtual list has measured newly revealed rows.
	for range 4 {
		if err := h.driver.Scroll(gfx.ScrollEvent{X: at.X, Y: at.Y, DeltaY: 20000, Precise: true}); err != nil {
			t.Fatalf("scroll notification history: %v", err)
		}
		h.settle()
		if h.showsWrapped("Notification 000") {
			return
		}
	}
	first, last := h.app.notifications.toolList.Visible()
	t.Fatalf("scrolling from %v did not reveal the oldest notification (rows %d to %d)", row.Bounds, first, last)
}

// pageControls counts the controls named name that the pages declared.
func (h *harness) pageControls(name string) int {
	count := 0
	for _, hit := range h.driver.Snapshot().Hits {
		if hit.Label == name && !hit.IsLabel && !hit.Backdrop && !hit.ID.IsZero() {
			count++
		}
	}
	return count
}

// A failure reported during a user action refers to the action's records: its toast and its
// history entry offer View Logs, which opens the log window on them as an action of its own.
// A failure outside an action and a notice of another kind offer none.
func TestFailureNoticeOpensTheLogsOfTheActionThatFailed(t *testing.T) {
	h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
	h.open(t.TempDir())
	logger := &opRecordingLog{}
	h.app.logSink = logger
	h.app.logs = logwindow.NewController(logwindow.WindowOptions{})
	var opened []string
	h.app.logWindowOpen = func(op string) error {
		opened = append(opened, op)
		return nil
	}
	viewLogs := i18n.Shared(h.app.language(), "desktop.notifications.viewLogs")

	h.app.performed("test.build", surfaceButton)
	failed := h.app.op.id
	h.app.notifyError("Build failed")
	h.app.notifySuccess("Build cached")
	h.app.endOperation()
	h.app.notifyError("Index broken")
	// Keep the older failure toast exposed while the pointer moves to its action.
	h.app.overlay.toaster.Expanded = true
	h.app.invalidator.Invalidate()
	h.settle()

	ops := map[string]string{}
	for _, entry := range h.app.notifications.list {
		ops[entry.text] = entry.op
	}
	if ops["Build failed"] != failed || ops["Build cached"] != "" || ops["Index broken"] != "" {
		t.Fatalf("the notices refer to %v; only the failure during action %q should", ops, failed)
	}
	if n := h.pageControls(viewLogs); n != 1 {
		t.Fatalf("%d toasts offer %s, want only the failure's", n, viewLogs)
	}

	h.clickNamed(viewLogs)
	h.settle()
	if len(opened) != 1 || opened[0] != failed {
		t.Fatalf("the toast opened the logs of %q, want %q", opened, failed)
	}
	viewed := logger.ops("app.action.performed")
	if len(viewed) != 2 || viewed[1] == "" || viewed[1] == failed {
		t.Fatalf("View Logs was recorded under %q; want an action of its own after %q", viewed, failed)
	}

	// The history offers the same once the toasts have gone.
	for _, entry := range h.app.notifications.list {
		h.app.overlay.toaster.Close(entry.toast)
	}
	h.app.invalidator.Invalidate()
	h.settle()
	h.clickNamed("Notifications, 3 unread")
	h.settle()
	if n := h.pageControls(viewLogs); n != 1 {
		t.Fatalf("%d history entries offer %s, want only the failure's", n, viewLogs)
	}
	h.clickNamed(viewLogs)
	h.settle()
	if len(opened) != 2 || opened[1] != failed {
		t.Fatalf("the history opened the logs of %q, want %q", opened, failed)
	}
	h.clickNamed("Notifications")
	h.settle()
	h.click(center(h.button(itemNotifications)))
	h.settle()
	h.clickNamed(viewLogs)
	h.settle()
	if len(opened) != 3 || opened[2] != failed {
		t.Fatalf("the tool window opened the logs of %q, want %q", opened, failed)
	}
}

// The history keeps the newest notices up to its limit.
func TestNotificationHistoryKeepsTheNewest(t *testing.T) {
	h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
	for i := range notificationHistoryLimit + 5 {
		h.app.notify(fmt.Sprintf("notice %d", i))
	}
	list := h.app.notifications.list
	if len(list) != notificationHistoryLimit || list[0].text != fmt.Sprintf("notice %d", notificationHistoryLimit+4) ||
		list[len(list)-1].text != "notice 5" {
		t.Fatalf("history holds %d, newest %q, oldest %q", len(list), list[0].text, list[len(list)-1].text)
	}
}

// A notice keeps its kind: the same words as an error and as a success are two entries.
// At most three toasts are up at once, the oldest going first, while the history keeps all.
// The welcome page, which has no status bar, still has the bell.
func TestNoticesKeepTheirKindAndShowAtMostThreeToasts(t *testing.T) {
	h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
	h.app.notifyError("Sync")
	h.app.notifySuccess("Sync")
	h.app.notifyInfo("Index ready")
	h.app.notify("Disk almost full")
	h.app.invalidator.Invalidate()
	h.settle()

	list := h.app.notifications.list
	if len(list) != 4 {
		t.Fatalf("history = %+v, want four entries", list)
	}
	kinds := map[ui.ToastKind]int{}
	for _, entry := range list {
		kinds[entry.kind]++
	}
	if kinds[ui.ToastError] != 1 || kinds[ui.ToastSuccess] != 1 || kinds[ui.ToastInfo] != 1 || kinds[ui.ToastWarning] != 1 {
		t.Fatalf("the kinds are %v", kinds)
	}
	if n := h.app.overlay.toaster.Len(); n != 3 {
		t.Fatalf("%d toasts are up, want three", n)
	}
	if !h.shows("Disk almost full") || !h.shows("Index ready") {
		t.Fatal("the newest toasts are not up")
	}
	if _, ok := h.findPageHit("Notifications, 4 unread"); !ok {
		t.Fatal("the welcome page has no bell")
	}
}

func TestNotificationSupportsPrimaryAndSecondaryActions(t *testing.T) {
	h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
	h.open(t.TempDir())
	clock := time.Date(2026, 11, 11, 10, 0, 0, 0, time.Local)
	h.app.now = func() time.Time { return clock }

	var primaryCalls, secondaryCalls int
	h.app.notifyActions(
		"Recommended plugins",
		"Suggested for this project: Demo Lang",
		ui.ToastInfo,
		"View Plugins", func(*App) { primaryCalls++ },
		"Don't Show Again", func(*App) { secondaryCalls++ },
	)
	h.app.invalidator.Invalidate()
	h.settle()

	if len(h.app.notifications.list) != 1 {
		t.Fatalf("notifications = %d, want 1", len(h.app.notifications.list))
	}
	if h.pageControls("View Plugins") != 1 {
		t.Fatalf("floating toast View Plugins count = %d, want 1", h.pageControls("View Plugins"))
	}
	h.clickNamed("View Plugins")
	h.settle()
	if primaryCalls != 1 {
		t.Fatalf("primaryCalls = %d, want 1", primaryCalls)
	}

	// Open the notification bell history where both primary and secondary actions appear.
	for _, entry := range h.app.notifications.list {
		h.app.overlay.toaster.Close(entry.toast)
	}
	h.app.invalidator.Invalidate()
	h.settle()
	h.clickNamed("Notifications, 1 unread")
	h.settle()
	if n := h.pageControls("View Plugins"); n != 1 {
		t.Fatalf("history View Plugins count = %d, want 1", n)
	}
	if n := h.pageControls("Don't Show Again"); n != 1 {
		t.Fatalf("history Don't Show Again count = %d, want 1", n)
	}
	h.clickNamed("Don't Show Again")
	h.settle()
	if secondaryCalls != 1 || h.app.notifications.open {
		t.Fatalf("secondaryCalls = %d, open = %v; want 1, false", secondaryCalls, h.app.notifications.open)
	}
}

func TestNotificationArrivingWhileToolWindowOpenIsImmediatelyRead(t *testing.T) {
	h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
	h.open(t.TempDir())
	h.click(center(h.button(itemNotifications)))
	h.settle()
	if !h.app.chrome.isOpen(catalogIndex[itemNotifications]) {
		t.Fatal("notifications tool window did not open")
	}

	// Before any subsequent paint runs, arriving while the tool window is open must be read.
	h.app.notifyInfo("Plugin updated")
	if got := h.app.notifications.unread(); got != 0 {
		t.Fatalf("unread immediately after arrival with tool window open = %d, want 0", got)
	}
}

type notificationReadCall struct {
	state  core.NotificationReadState
	action struct {
		Kind           string  `json:"kind"`
		ID             uint64  `json:"id"`
		ForgottenID    *uint64 `json:"forgottenId"`
		HistoryVisible bool    `json:"historyVisible"`
	}
}

type notificationReadKernel struct {
	*testKernel
	mu       sync.Mutex
	calls    []notificationReadCall
	reduceFn func(context.Context, core.NotificationReadState, core.NotificationReadAction) (core.NotificationReadReduction, error)
}

func (k *notificationReadKernel) ReduceNotificationReadState(ctx context.Context, state core.NotificationReadState, action core.NotificationReadAction) (core.NotificationReadReduction, error) {
	raw, err := json.Marshal(action)
	if err != nil {
		return core.NotificationReadReduction{}, err
	}
	var call notificationReadCall
	call.state = core.NotificationReadState{UnreadIDs: slices.Clone(state.UnreadIDs)}
	if err := json.Unmarshal(raw, &call.action); err != nil {
		return core.NotificationReadReduction{}, err
	}
	k.mu.Lock()
	k.calls = append(k.calls, call)
	fn := k.reduceFn
	k.mu.Unlock()
	if fn != nil {
		return fn(ctx, state, action)
	}
	return k.testKernel.ReduceNotificationReadState(ctx, state, action)
}

func (k *notificationReadKernel) takeCalls() []notificationReadCall {
	k.mu.Lock()
	defer k.mu.Unlock()
	out := slices.Clone(k.calls)
	k.calls = nil
	return out
}

type notificationReadLogEntry struct {
	level  core.LogLevel
	event  string
	fields map[string]any
}

type notificationReadLog struct {
	logwindow.Source
	mu      sync.Mutex
	entries []notificationReadLogEntry
}

func (l *notificationReadLog) Emit(level core.LogLevel, event, _ string, fields map[string]any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	copied := make(map[string]any, len(fields))
	for k, v := range fields {
		copied[k] = v
	}
	l.entries = append(l.entries, notificationReadLogEntry{level: level, event: event, fields: copied})
}

func (l *notificationReadLog) snapshot() []notificationReadLogEntry {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.entries)
}

func TestNotificationReadStateRoutesThroughCoreAndNeverCallsCoreDuringPaint(t *testing.T) {
	kernel := &notificationReadKernel{testKernel: &testKernel{Client: core.NewClient()}}
	h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
	h.open(t.TempDir())
	h.settle()
	if calls := kernel.takeCalls(); len(calls) != 0 {
		t.Fatalf("idle open/settle called reducer %d times: %+v", len(calls), calls)
	}

	// Arrival and repeat keep the original stable id even though the toast is replaced.
	h.app.notifyInfo("Sync done")
	firstID := h.app.notifications.list[0].id
	h.app.notifyInfo("Sync done")
	h.app.invalidator.Invalidate()
	h.settle()
	calls := kernel.takeCalls()
	if len(calls) != 2 || calls[0].action.Kind != "arrived" || calls[1].action.Kind != "arrived" {
		t.Fatalf("arrival calls = %+v, want 2 arrived calls", calls)
	}
	if calls[0].action.ID != firstID || calls[1].action.ID != firstID || calls[0].action.HistoryVisible || calls[1].action.HistoryVisible {
		t.Fatalf("arrival ids/visibility = %+v, want id %d and historyVisible=false", calls, firstID)
	}
	if h.app.notifications.unread() != 1 {
		t.Fatalf("unread = %d, want 1", h.app.notifications.unread())
	}

	// Steady-state repaint does not call Core.
	h.app.invalidator.Invalidate()
	h.settle()
	if calls := kernel.takeCalls(); len(calls) != 0 {
		t.Fatalf("repaint called reducer %d times: %+v", len(calls), calls)
	}

	// Opening the tool window calls markAllRead once; closing and painting call it zero times.
	h.click(center(h.button(itemNotifications)))
	h.settle()
	calls = kernel.takeCalls()
	if len(calls) != 1 || calls[0].action.Kind != "markAllRead" {
		t.Fatalf("open tool window calls = %+v, want 1 markAllRead", calls)
	}
	if h.app.notifications.unread() != 0 {
		t.Fatalf("unread after opening tool window = %d, want 0", h.app.notifications.unread())
	}
	h.app.invalidator.Invalidate()
	h.settle()
	if calls := kernel.takeCalls(); len(calls) != 0 {
		t.Fatalf("tool window repaint called reducer %d times: %+v", len(calls), calls)
	}
	h.click(center(h.button(itemNotifications)))
	h.settle()
	if calls := kernel.takeCalls(); len(calls) != 0 {
		t.Fatalf("closing tool window called reducer %d times: %+v", len(calls), calls)
	}

	// Repeat after reading makes the original id unread again.
	h.app.notifyInfo("Sync done")
	h.app.invalidator.Invalidate()
	h.settle()
	calls = kernel.takeCalls()
	if len(calls) != 1 || calls[0].action.Kind != "arrived" || calls[0].action.ID != firstID || calls[0].action.HistoryVisible {
		t.Fatalf("repeat after read calls = %+v, want 1 hidden arrived for id %d", calls, firstID)
	}
	if h.app.notifications.unread() != 1 || !slices.Equal(h.app.notifications.readState.UnreadIDs, []uint64{firstID}) {
		t.Fatalf("unread after repeat = count %d ids %v, want 1 [%d]", h.app.notifications.unread(), h.app.notifications.readState.UnreadIDs, firstID)
	}

	// Opening the bell popover calls markAllRead once; closing and repainting call zero times.
	for _, entry := range h.app.notifications.list {
		h.app.overlay.toaster.Close(entry.toast)
	}
	h.app.invalidator.Invalidate()
	h.settle()
	kernel.takeCalls()
	h.clickNamed("Notifications, 1 unread")
	h.settle()
	calls = kernel.takeCalls()
	if len(calls) != 1 || calls[0].action.Kind != "markAllRead" {
		t.Fatalf("open bell popover calls = %+v, want 1 markAllRead", calls)
	}
	if h.app.notifications.unread() != 0 {
		t.Fatalf("unread after opening bell popover = %d, want 0", h.app.notifications.unread())
	}
	h.clickNamed("Clear")
	h.settle()
	calls = kernel.takeCalls()
	if len(calls) != 1 || calls[0].action.Kind != "markAllRead" {
		t.Fatalf("clear calls = %+v, want 1 markAllRead", calls)
	}
	h.clickNamed("Notifications")
	h.settle()
	if calls := kernel.takeCalls(); len(calls) != 0 {
		t.Fatalf("closing bell popover called reducer %d times: %+v", len(calls), calls)
	}
}

func TestNotificationEvictionForwardsForgottenIDToCore(t *testing.T) {
	kernel := &notificationReadKernel{testKernel: &testKernel{Client: core.NewClient()}}
	h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
	const extra = 5
	for i := range notificationHistoryLimit + extra {
		h.app.notify(fmt.Sprintf("notice %d", i))
	}
	calls := kernel.takeCalls()
	if len(calls) != notificationHistoryLimit+extra {
		t.Fatalf("calls = %d, want %d", len(calls), notificationHistoryLimit+extra)
	}
	var forgotten []uint64
	for _, call := range calls {
		if call.action.ForgottenID != nil {
			forgotten = append(forgotten, *call.action.ForgottenID)
		}
	}
	wantForgotten := []uint64{1, 2, 3, 4, 5}
	if !slices.Equal(forgotten, wantForgotten) {
		t.Fatalf("forgottenIDs = %v, want %v", forgotten, wantForgotten)
	}
	if h.app.notifications.unread() != notificationHistoryLimit || len(h.app.notifications.readState.UnreadIDs) != notificationHistoryLimit {
		t.Fatalf("unread=%d ids=%d, want %d", h.app.notifications.unread(), len(h.app.notifications.readState.UnreadIDs), notificationHistoryLimit)
	}
}

func TestNotificationReadStateFailurePreservesLastProjectionAndLogsWithoutContent(t *testing.T) {
	failNext := false
	kernel := &notificationReadKernel{
		testKernel: &testKernel{Client: core.NewClient()},
		reduceFn: func(ctx context.Context, state core.NotificationReadState, action core.NotificationReadAction) (core.NotificationReadReduction, error) {
			if failNext {
				return core.NotificationReadReduction{}, errors.New("reducer unavailable")
			}
			return core.NewClient().ReduceNotificationReadState(ctx, state, action)
		},
	}
	h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
	logger := &notificationReadLog{}
	h.app.logSink = logger

	h.app.notifyInfo("Initial secret notice")
	if h.app.notifications.unread() != 1 || len(h.app.notifications.readState.UnreadIDs) != 1 {
		t.Fatalf("initial projection = count %d ids %v", h.app.notifications.unread(), h.app.notifications.readState.UnreadIDs)
	}
	prevIDs := slices.Clone(h.app.notifications.readState.UnreadIDs)

	failNext = true
	const secretTitle = "TopSecretToken-XYZ"
	const secretDetail = "PrivatePayload-999"
	h.app.notifyActions(secretTitle, secretDetail, ui.ToastWarning, "", nil, "", nil)
	if h.app.notifications.unread() != 1 || !slices.Equal(h.app.notifications.readState.UnreadIDs, prevIDs) {
		t.Fatalf("failure mutated projection: count=%d ids=%v, want 1 %v", h.app.notifications.unread(), h.app.notifications.readState.UnreadIDs, prevIDs)
	}
	entries := logger.snapshot()
	if len(entries) != 1 || entries[0].level != core.LevelWarn || entries[0].event != "app.background.operation_failed" {
		t.Fatalf("log entries = %+v, want 1 WARN app.background.operation_failed", entries)
	}
	if entries[0].fields["operation"] != "notification_read_state" {
		t.Fatalf("operation field = %v, want notification_read_state", entries[0].fields["operation"])
	}
	encoded, err := json.Marshal(entries[0].fields)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), secretTitle) || strings.Contains(string(encoded), secretDetail) || strings.Contains(string(encoded), "Initial secret notice") {
		t.Fatalf("notification content leaked into log fields: %s", encoded)
	}

	// Recovery on a subsequent valid call resumes Core projection cleanly.
	failNext = false
	h.app.markNotificationsRead()
	if h.app.notifications.unread() != 0 || len(h.app.notifications.readState.UnreadIDs) != 0 {
		t.Fatalf("projection after recovery = count %d ids %v, want 0 []", h.app.notifications.unread(), h.app.notifications.readState.UnreadIDs)
	}
}

func TestNotificationToolWindowOpenOnProjectOpenMarksWelcomeNoticesRead(t *testing.T) {
	dir := t.TempDir()
	prefs := store.At(dir)
	// Explicit theme keeps New from querying the system appearance on a headless macOS test run.
	if err := prefs.Save(settingsFile, map[string]string{"theme": "light"}); err != nil {
		t.Fatal(err)
	}
	if err := prefs.Save(layoutFile, core.ChromeLayout{Open: []string{itemNotifications}}); err != nil {
		t.Fatal(err)
	}
	kernel := &notificationReadKernel{testKernel: &testKernel{Client: core.NewClient()}}
	h := newHarnessWithDriver(t, Options{
		Kernel:    kernel,
		Store:     prefs,
		Languages: []string{"en-US"},
	}, func(config app.Config) (*app.Driver, func(), error) {
		driver, err := app.NewDriver(config, nil)
		if err != nil {
			return nil, nil, err
		}
		return driver, driver.Close, nil
	})
	if !h.app.chrome.isOpen(catalogIndex[itemNotifications]) {
		t.Fatal("persisted layout did not keep notifications tool window open")
	}
	h.app.trustEveryWorkspace = true

	// On the welcome screen (no project open) the tool window is not shown, so notices stay unread.
	h.app.notifyInfo("Welcome notice")
	if h.app.notifications.unread() != 1 {
		t.Fatalf("welcome screen unread = %d, want 1", h.app.notifications.unread())
	}

	// Standalone single-file mode does not display the notifications tool window either.
	file := filepath.Join(t.TempDir(), "note.txt")
	if err := os.WriteFile(file, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.app.openStandaloneFile(file)
	h.await("standalone file", func() bool { return h.app.project != nil && h.app.project.docs.byPath(file) != nil })
	h.settle()
	if h.app.project == nil || !h.app.project.standalone {
		t.Fatal("standalone project was not opened")
	}
	if h.app.notifications.unread() != 1 {
		t.Fatalf("standalone unread = %d, want 1", h.app.notifications.unread())
	}

	// Opening a normal project in this window reveals the docked notifications tool window and marks read via Core.
	h.app.openProjectHere(t.TempDir())
	h.await("normal project", func() bool { return h.app.project != nil && !h.app.project.standalone })
	h.settle()
	if h.app.notifications.unread() != 0 || len(h.app.notifications.readState.UnreadIDs) != 0 {
		t.Fatalf("unread after opening project with tool window open = %d (%v), want 0", h.app.notifications.unread(), h.app.notifications.readState.UnreadIDs)
	}
}
