package main

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestStudioTOCDuplicateSkippedCodeFenceAndFoldIndependence(t *testing.T) {
	store, err := loadSettingsStore(filepath.Join(t.TempDir(), "state"))
	if err != nil {
		t.Fatal(err)
	}
	w := &previewWindow{
		m: &module{settings: store},
	}
	w.toc.pendingJump = -1
	w.toc.pendingFoldLine = -1
	w.toc.pendingFoldBlk = -1
	defer w.closeTOC()

	src := strings.Join([]string{
		"---",
		"title: '# Ignored Front Matter'",
		"---",
		"",
		"# Guide",
		"",
		"Intro text.",
		"",
		"```md",
		"## Not a heading",
		"```",
		"",
		"### Install",
		"",
		"First install paragraph.",
		"",
		"## Advanced",
		"",
		"Advanced paragraph.",
		"",
		"### Install",
		"",
		"Second install paragraph.",
		"",
	}, "\n")
	w.setSource(src)
	w.outlinePinned = true
	w.ensureTOCSync()

	if len(w.toc.nodes) != 4 {
		t.Fatalf("nodes = %d, want 4: %+v", len(w.toc.nodes), w.toc.nodes)
	}
	wantNums := []string{"1", "1.1", "1.2", "1.2.1"}
	for i, want := range wantNums {
		if w.toc.nodes[i].Number != want {
			t.Fatalf("node %d number = %q, want %q", i, w.toc.nodes[i].Number, want)
		}
	}
	if w.toc.nodes[1].Key == w.toc.nodes[3].Key {
		t.Fatalf("duplicate headings shared key %q", w.toc.nodes[1].Key)
	}

	// TOC collapse does not fold body blocks.
	w.toggleTOCBranch(w.toc.nodes[0].Key)
	w.ensureTOCSync()
	if len(w.toc.rows) != 1 {
		t.Fatalf("rows after TOC collapse = %d, want 1", len(w.toc.rows))
	}
	if len(w.toc.hidden) != 0 {
		t.Fatalf("TOC collapse unexpectedly hid body blocks: %v", w.toc.hidden)
	}

	// Body fold does not collapse TOC rows.
	w.toggleTOCBranch(w.toc.nodes[0].Key)
	w.toggleBodySectionFold(2) // fold "## Advanced" (and its child "### Install")
	w.ensureTOCSync()
	if len(w.toc.rows) != 4 {
		t.Fatalf("body fold unexpectedly hid TOC rows: %d", len(w.toc.rows))
	}
	if !w.blockHidden(w.toc.nodes[3].BlockIndex) {
		t.Fatal("folding parent section did not hide child heading block in body")
	}

	// Jumping to child inside folded parent unfolds parent section.
	if !w.unfoldBodyForJump(3) {
		t.Fatal("unfoldBodyForJump did not unfold folded ancestor")
	}
	w.ensureTOCSync()
	if len(w.toc.hidden) != 0 {
		t.Fatalf("hidden blocks remain after jump unfold: %v", w.toc.hidden)
	}
	if w.rawSource != src {
		t.Fatal("TOC operations mutated rawSource")
	}
}

func TestStudioSettingsUpdateAsyncSerializesAndDoesNotBlockGet(t *testing.T) {
	store, err := loadSettingsStore(filepath.Join(t.TempDir(), "state"))
	if err != nil {
		t.Fatal(err)
	}
	firstStarted := make(chan struct{}, 1)
	releaseFirst := make(chan struct{})
	var (
		mu         sync.Mutex
		written    []bool
		failWrites bool
	)
	store.writeFile = func(_ string, raw []byte) error {
		var parsed moduleSettings
		if err := json.Unmarshal(raw, &parsed); err != nil {
			return err
		}
		mu.Lock()
		n := len(written)
		fail := failWrites
		mu.Unlock()
		if n == 0 {
			select {
			case firstStarted <- struct{}{}:
			default:
			}
			<-releaseFirst
		}
		if fail {
			return errors.New("disk full")
		}
		mu.Lock()
		written = append(written, parsed.ShowHeadingNumbers)
		mu.Unlock()
		return nil
	}

	done1 := make(chan error, 1)
	store.updateAsync(func(s *moduleSettings) { s.ShowHeadingNumbers = true }, func(err error) { done1 <- err })

	select {
	case <-firstStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for first background write to start")
	}

	// While disk write is blocked, get() must return immediately without stalling on write I/O.
	gotCh := make(chan bool, 1)
	go func() { gotCh <- store.get().ShowHeadingNumbers }()
	select {
	case got := <-gotCh:
		if !got {
			t.Fatal("get() did not reflect updated in-memory ShowHeadingNumbers while write was in flight")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("get() blocked while background disk write was stalled")
	}

	// Rapid consecutive toggles while write 1 is blocked: false -> true; final persisted state must be true.
	done2 := make(chan error, 1)
	done3 := make(chan error, 1)
	store.updateAsync(func(s *moduleSettings) { s.ShowHeadingNumbers = false }, func(err error) { done2 <- err })
	store.updateAsync(func(s *moduleSettings) { s.ShowHeadingNumbers = true }, func(err error) { done3 <- err })
	close(releaseFirst)
	store.flush()

	for i, ch := range []chan error{done1, done2, done3} {
		select {
		case err := <-ch:
			if err != nil {
				t.Fatalf("callback %d returned error: %v", i+1, err)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("timed out waiting for callback %d", i+1)
		}
	}
	mu.Lock()
	if len(written) == 0 || !written[len(written)-1] {
		t.Fatalf("final persisted value = %v, want last=true", written)
	}
	failWrites = true
	mu.Unlock()

	// Failing write reverts in-memory setting back to last persisted value (true) and delivers error.
	errDone := make(chan error, 1)
	store.updateAsync(func(s *moduleSettings) { s.ShowHeadingNumbers = false }, func(err error) { errDone <- err })
	store.flush()
	select {
	case err := <-errDone:
		if err == nil {
			t.Fatal("expected disk failure error")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for error callback")
	}
	if !store.get().ShowHeadingNumbers {
		t.Fatal("failed async write did not revert unpersisted ShowHeadingNumbers")
	}
}
