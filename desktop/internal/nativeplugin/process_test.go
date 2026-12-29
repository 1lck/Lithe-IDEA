//go:build cgo

package nativeplugin

import (
	"errors"
	"os"
	"testing"
	"time"
)

// processFixture is a library and the executable whose process can open it.
func processFixture(t *testing.T) (Options, string) {
	t.Helper()
	o := terminalFixture(t, "terminal_process")
	executable, err := os.Executable()
	checkTerminal(t, err)
	return Options{Package: o.Package, Library: o.Library, SHA256: o.SHA256}, executable
}

// An update may replace the executable while the desktop runs. The new one may not know
// what this desktop asks for.
func TestProcessRefusesAnUnknownSurface(t *testing.T) {
	o, executable := processFixture(t)
	surface := terminalSurface
	surface.entry = "lithe_native_terminal_bind_v0"
	link, err := startProcess(t.Context(), o, executable, func() {}, &surface, nil)
	if link != nil || !errors.Is(err, errProcessUpdated) {
		t.Fatal(link, err)
	}
}

// A surface can be closed while the process that takes over is still starting.
func TestProcessInstanceEndsALateProcess(t *testing.T) {
	o, executable := processFixture(t)
	open := make(chan struct{})
	started := make(chan *terminalLink, 1)
	p := processInstance[terminalInbox]{wake: func() {}, start: func() (*terminalLink, error) {
		<-open
		link, err := startProcess(t.Context(), o, executable, func() {}, &terminalSurface, appendWords(nil, uint32(terminalStream), 0))
		started <- link
		return link, err
	}}
	p.replace()
	if resumed, err := p.resumed(); resumed || err != nil {
		t.Fatal(resumed, err)
	}
	p.end()
	close(open)
	link := <-started
	if link == nil {
		t.Fatal("no process")
	}
	waitClosed(t, "the process to end", link.dead)
	if resumed, err := p.resumed(); resumed || err != nil || p.link != nil {
		t.Fatal("the closed surface got a process: ", err)
	}
}

func TestProcessCrashesCountOnlyWithinTheirSpan(t *testing.T) {
	var c processCrashes
	for i := range processMaxCrashes {
		if c.another() != (i < processMaxCrashes-1) {
			t.Fatalf("crash %d", i+1)
		}
	}
	c.since = c.since.Add(-processCrashSpan - time.Second)
	if !c.another() || c.count != 1 {
		t.Fatalf("a crash long after the others is number %d", c.count)
	}
}
