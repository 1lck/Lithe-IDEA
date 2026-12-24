package settingswindow

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/nativeplugin"
)

func TestTerminalSettingsRejectQueuedAndLateUpdates(t *testing.T) {
	var writes int
	w := terminalTestWindow(Options{SetTerminalScrollback: func(int) { writes++ }}, Values{})
	d := openWindow(t, w)
	first := d.terminalSession()
	if err := first.emit(`{"scrollback":2500}`); err != nil {
		t.Fatal(err)
	}
	w.pluginRegistryChanged.Store(true)
	if err := first.emit(`{"scrollback":3000}`); !errors.Is(err, context.Canceled) {
		t.Fatalf("accepted stale callback before wake: %v", err)
	}
	d.pump()
	second := d.terminalSession()
	if first == second || writes != 0 {
		t.Fatalf("reused old provider or wrote queued update: %d", writes)
	}
	if err := first.emit(`{"scrollback":3500}`); !errors.Is(err, context.Canceled) {
		t.Fatalf("old generation: %v", err)
	}
	if err := second.emit(`{"scrollback":4000}`); err != nil {
		t.Fatal(err)
	}
	d.driver.Close()
	if err := second.emit(`{"scrollback":4500}`); !errors.Is(err, context.Canceled) || writes != 0 {
		t.Fatalf("callback after close: err=%v writes=%d", err, writes)
	}
}

// Simulate a loader that cannot interrupt library mapping. Its result must
// still be released once when the owning window closes before publication.
type delayedTerminalSession struct {
	fakeTerminalSettingsSession
	done chan struct{}
}

func (s *delayedTerminalSession) Close() error {
	err := s.fakeTerminalSettingsSession.Close()
	close(s.done)
	return err
}

func TestTerminalSettingsCloseDuringLoad(t *testing.T) {
	started := make(chan struct{})
	s := &delayedTerminalSession{done: make(chan struct{})}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	w := newWindow(NewController(Options{
		TerminalProviders: func(context.Context) ([]TerminalProviderInfo, error) {
			return []TerminalProviderInfo{testTerminalProvider()}, nil
		},
		OpenTerminalSettings: func(load context.Context, _, _ string, update func(json.RawMessage) error, _ func()) (TerminalSettingsSession, error) {
			s.onUpdate = update
			close(started)
			select {
			case <-load.Done():
				return s, nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		},
	}), Values{Window: WindowState{Page: "terminal"}})
	d := openWindow(t, w)
	d.until("native loader started", func() bool {
		select {
		case <-started:
			return true
		default:
			return false
		}
	})
	d.driver.Close()
	select {
	case <-s.done:
	case <-ctx.Done():
		t.Fatal("closing window did not release late load")
	}
	if mounted, views, closed, _ := s.stats(); mounted != 0 || views != 0 || closed != 1 {
		t.Fatalf("late load: mount=%d view=%d close=%d", mounted, views, closed)
	}
	if err := s.emit(`{"scrollback":2000}`); !errors.Is(err, context.Canceled) {
		t.Fatalf("late callback: %v", err)
	}
}

type faultyTerminalSession struct {
	fakeTerminalSettingsSession
	stage string
}

func (s *faultyTerminalSession) Mount() error {
	if s.stage == "mount" {
		return errors.New(s.stage)
	}
	return s.fakeTerminalSettingsSession.Mount()
}

func (s *faultyTerminalSession) Configure(raw json.RawMessage) error {
	if s.stage == "configure" {
		return errors.New(s.stage)
	}
	return s.fakeTerminalSettingsSession.Configure(raw)
}

func (s *faultyTerminalSession) View() error { return errors.New(s.stage) }

func TestTerminalSettingsFailuresReleaseAndRetry(t *testing.T) {
	for _, stage := range []string{"catalog", "open", "mount", "configure", "view"} {
		t.Run(stage, func(t *testing.T) {
			var retried atomic.Bool
			var reports atomic.Int32
			failed := &faultyTerminalSession{stage: stage}
			w := newWindow(NewController(Options{
				SettingsError: func(_ string, err error) {
					if err.Error() == stage {
						reports.Add(1)
					}
				},
				TerminalProviders: func(context.Context) ([]TerminalProviderInfo, error) {
					if stage == "catalog" && !retried.Load() {
						return nil, errors.New(stage)
					}
					return []TerminalProviderInfo{testTerminalProvider()}, nil
				},
				OpenTerminalSettings: func(ctx context.Context, id, key string, update func(json.RawMessage) error, wake func()) (TerminalSettingsSession, error) {
					if retried.Load() {
						return openTestTerminalSettings(ctx, id, key, update, wake)
					}
					failed.onUpdate = update
					if stage == "open" {
						return failed, errors.New(stage)
					}
					return failed, nil
				},
			}), Values{Window: WindowState{Page: "terminal"}})
			d := openWindow(t, w)
			reload := i18n.Shared(w.marketLanguage(), "desktop.pluginSettings.reload")
			d.until("failure with retry", func() bool { return d.has(reload) })
			if reports.Load() != 1 {
				t.Fatalf("logged %d failures", reports.Load())
			}
			if stage != "catalog" {
				if _, _, closed, _ := failed.stats(); closed != 1 {
					t.Fatalf("failed session closed %d times", closed)
				}
				if err := failed.emit(`{"scrollback":3000}`); !errors.Is(err, context.Canceled) {
					t.Fatalf("failed session update: %v", err)
				}
			}
			retried.Store(true)
			d.click(reload)
			if stage == "catalog" {
				d.until("restored navigation", func() bool { return d.has(w.text.Settings.Terminal) })
				d.click(w.text.Settings.Terminal)
			}
			d.until("successful retry", func() bool { return d.text(testTerminalProvider().Title) && !d.has(reload) })
		})
	}
}

type restartedTerminalSession struct {
	fakeTerminalSettingsSession
	restarted bool
}

func (s *restartedTerminalSession) View() error {
	err := s.fakeTerminalSettingsSession.View()
	if err == nil && !s.restarted {
		s.restarted = true
		return &nativeplugin.TerminalRestartedError{Err: errors.New("segmentation fault")}
	}
	return err
}

// A page whose process was replaced goes on, so its owner only has to hear of it.
func TestTerminalSettingsRestartKeepsPage(t *testing.T) {
	session := &restartedTerminalSession{}
	var reports []string
	w := newWindow(NewController(Options{
		SettingsError: func(operation string, err error) { reports = append(reports, operation+": "+err.Error()) },
		TerminalProviders: func(context.Context) ([]TerminalProviderInfo, error) {
			return []TerminalProviderInfo{testTerminalProvider()}, nil
		},
		OpenTerminalSettings: func(context.Context, string, string, func(json.RawMessage) error, func()) (TerminalSettingsSession, error) {
			return session, nil
		},
	}), Values{Window: WindowState{Page: "terminal"}})
	d := openWindow(t, w)
	d.until("page after the restart", func() bool { return session.restarted && d.text(testTerminalProvider().Title) })
	if _, _, closed, _ := session.stats(); closed != 0 || d.has(i18n.Shared(w.marketLanguage(), "desktop.pluginSettings.reload")) {
		t.Fatal("the page was closed")
	}
	if len(reports) != 1 || !strings.Contains(reports[0], "segmentation fault") {
		t.Fatalf("reported %q", reports)
	}
}
