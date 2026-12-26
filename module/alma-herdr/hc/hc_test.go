//go:build unix

package hc_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"alma-herdr/core"
	"alma-herdr/hc"
	"alma-herdr/hc/hctest"
)

var ours = map[string]string{"app": "test"}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("no %s in time", what)
}

func shell(script string) hc.Spec {
	return hc.Spec{Argv: []string{"/bin/sh", "-c", script}, Cwd: "/tmp", Labels: ours, Cols: 90, Rows: 20}
}

// echo answers every line; its first output turns on bracketed paste.
const echo = `printf '\033[?2004h\033[31mready\033[0m %s\r\n' "$FOO"; stty -echo; while read x; do echo "got <$x>"; done`

func withCores(t *testing.T, test func(t *testing.T, dial hc.Dialer)) {
	t.Run("small", func(t *testing.T) { test(t, hctest.New(t).Dial) })
	t.Run("installed", func(t *testing.T) { test(t, hctest.Real(t)) })
}

func TestProgramOutlivesTheClient(t *testing.T) {
	withCores(t, func(t *testing.T, dial hc.Dialer) {
		ctx := context.Background()
		first := hc.New(dial)
		spec := shell(echo)
		spec.Env = map[string]string{"FOO": "bar"}
		term, err := first.Run(ctx, core.AgentClaude, spec)
		if err != nil {
			t.Fatal(err)
		}
		waitFor(t, "prompt", func() bool { return strings.Contains(term.PlainText(), "ready bar") })
		if err := term.SendKeys("o", "n", "e", "enter"); err != nil {
			t.Fatal(err)
		}
		waitFor(t, "echo", func() bool { return strings.Contains(term.PlainText(), "got <one>") })
		if err := term.SetLabels(ctx, map[string]string{"conversation": "abc"}); err != nil {
			t.Fatal(err)
		}
		first.Close()
		if !term.Alive() {
			t.Fatal("letting go of a terminal must not look like its end")
		}

		second := hc.New(dial)
		defer second.Close()
		records, err := second.List(ctx, ours)
		if err != nil || len(records) != 1 || !records[0].Live() || records[0].Labels["conversation"] != "abc" {
			t.Fatalf("found %+v, %v", records, err)
		}
		if r := records[0]; r.Cwd == "" || time.Since(r.Created()) > time.Minute {
			t.Fatalf("record %+v", r)
		}
		again := second.Attach(ctx, core.AgentClaude, records[0], core.TerminalColors{}, 90, 20)
		waitFor(t, "old output", func() bool { return strings.Contains(again.PlainText(), "got <one>") })
		if s := again.Snapshot(); s.Cols != 90 || s.Rows != 20 {
			t.Fatalf("size %dx%d", s.Cols, s.Rows)
		}
		if !again.Screen().BracketedPaste() {
			t.Fatal("the modes the program set before must be known")
		}
		if err := again.SendKeys("t", "w", "o", "enter"); err != nil {
			t.Fatal(err)
		}
		waitFor(t, "echo", func() bool { return strings.Contains(again.PlainText(), "got <two>") })

		if err := again.Close(); err != nil {
			t.Fatal(err)
		}
		if again.Alive() {
			t.Fatal("a closed terminal has ended")
		}
		if records, err := second.List(ctx, ours); err != nil || len(records) != 0 {
			t.Fatalf("left behind: %+v, %v", records, err)
		}
	})
}

// above are the lines that scrolled off the screen of term.
func above(term *hc.Terminal) (lines []string) {
	snap := term.Snapshot()
	for _, row := range term.HistoryRows(snap.AboveFirst, snap.Above) {
		var line []rune
		for _, cell := range row {
			line = append(line, cell.Rune)
		}
		lines = append(lines, string(line))
	}
	return lines
}

func TestTheLinesAboveTheScreenAreFoundAgain(t *testing.T) {
	const script = `i=0; while [ $i -lt 300 ]; do echo "line $i"; i=$((i+1)); done; echo the end; exec sleep 60`
	check := func(t *testing.T, term *hc.Terminal, when string) {
		t.Helper()
		waitFor(t, "end "+when, func() bool { return strings.Contains(term.PlainText(), "the end") })
		lines := above(term)
		// herdr-core pushes one empty line up behind the ones it had by then.
		if i := slices.Index(lines, ""); i >= 0 {
			lines = slices.Delete(lines, i, i+1)
		}
		for i, line := range lines {
			if line != fmt.Sprintf("line %d", i) {
				t.Fatalf("%s: line %d is %q", when, i, line)
			}
		}
		if len(lines) < 280 || len(lines) > 283 {
			t.Fatalf("%s: %d lines above the screen", when, len(lines))
		}
	}
	withCores(t, func(t *testing.T, dial hc.Dialer) {
		ctx := context.Background()
		first := hc.New(dial)
		term, err := first.Run(ctx, core.AgentCodex, shell(script))
		if err != nil {
			t.Fatal(err)
		}
		check(t, term, "at first")
		first.Close()

		second := hc.New(dial)
		defer second.Close()
		records, err := second.List(ctx, ours)
		if err != nil || len(records) != 1 {
			t.Fatalf("found %+v, %v", records, err)
		}
		again := second.Attach(ctx, core.AgentCodex, records[0], core.TerminalColors{}, 90, 20)
		check(t, again, "attached again")
		if err := again.Close(); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("connection lost", func(t *testing.T) {
		small := hctest.New(t)
		client := hc.New(small.Dial)
		defer client.Close()
		term, err := client.Run(context.Background(), core.AgentCodex, shell(script))
		if err != nil {
			t.Fatal(err)
		}
		check(t, term, "at first")
		numbered := term.Snapshot().AboveFirst
		small.SetDown(true)
		waitFor(t, "error", func() bool { return errors.Is(term.SendKeys("x"), hc.ErrUnavailable) })
		small.SetDown(false)
		waitFor(t, "new paint", func() bool { return term.Snapshot().AboveFirst > numbered && term.Snapshot().Above > 0 })
		check(t, term, "connected again")
	})
}

func TestWhatAnEndedProgramLeft(t *testing.T) {
	withCores(t, func(t *testing.T, dial hc.Dialer) {
		client := hc.New(dial)
		defer client.Close()
		for name, script := range map[string]string{"at once": "echo no such flag", "later": "echo no such flag; sleep 0.4"} {
			term, err := client.Run(context.Background(), core.AgentCodex, shell(script))
			if err != nil {
				t.Fatal(err)
			}
			waitFor(t, name+": end", func() bool { return !term.Alive() })
			if !strings.Contains(term.PlainText(), "no such flag") {
				t.Fatalf("%s: screen %q", name, term.PlainText())
			}
			if term.SendKeys("x") == nil {
				t.Fatalf("%s: typed into an ended program", name)
			}
		}
		_, err := client.Run(context.Background(), core.AgentCodex, hc.Spec{Argv: []string{"/no/such/program"}, Cwd: "/tmp", Cols: 80, Rows: 24})
		var told *hc.Error
		if !errors.As(err, &told) || told.Kind != "spawn_failed" {
			t.Fatalf("error %v", err)
		}
	})
}

func TestSizeIsSharedWithOtherViewers(t *testing.T) {
	withCores(t, func(t *testing.T, dial hc.Dialer) {
		ctx := context.Background()
		mine, other := hc.New(dial), hc.New(dial)
		defer mine.Close()
		defer other.Close()
		term, err := mine.Run(ctx, core.AgentClaude, shell(`trap 'stty size' WINCH; echo ready; while :; do sleep 0.05; done`))
		if err != nil {
			t.Fatal(err)
		}
		waitFor(t, "output", func() bool { return strings.Contains(term.PlainText(), "ready") })
		if err := term.Resize(100, 30); err != nil {
			t.Fatal(err)
		}
		waitFor(t, "new size", func() bool { return strings.Contains(term.PlainText(), "30 100") })

		records, err := other.List(ctx, ours)
		if err != nil || len(records) != 1 {
			t.Fatalf("found %+v, %v", records, err)
		}
		theirs := other.Attach(ctx, core.AgentClaude, records[0], core.TerminalColors{}, 90, 20)
		if s := theirs.Snapshot(); s.Cols != 100 || s.Rows != 30 {
			t.Fatalf("attaching changed the size to %dx%d", s.Cols, s.Rows)
		}
		if err := theirs.Resize(70, 25); err != nil {
			t.Fatal(err)
		}
		waitFor(t, "their size here", func() bool {
			if _, err := mine.List(ctx, ours); err != nil {
				t.Fatal(err)
			}
			s := term.Snapshot()
			return s.Cols == 70 && s.Rows == 25 && strings.Contains(term.PlainText(), "25 70")
		})
	})
}

func TestLostConnection(t *testing.T) {
	small := hctest.New(t)
	client := hc.New(small.Dial)
	defer client.Close()
	term, err := client.Run(context.Background(), core.AgentClaude, shell(echo))
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "prompt", func() bool { return strings.Contains(term.PlainText(), "ready") })
	small.SetDown(true)
	waitFor(t, "error", func() bool { return errors.Is(term.SendKeys("x"), hc.ErrUnavailable) })
	if !term.Alive() || !strings.Contains(term.PlainText(), "ready") {
		t.Fatal("a lost connection says nothing about the program")
	}
	if err := term.Close(); !errors.Is(err, hc.ErrUnavailable) {
		t.Fatalf("closing without a connection: %v", err)
	}
	small.SetDown(false)
	waitFor(t, "connection", func() bool { return term.SendKeys("b", "a", "c", "k", "enter") == nil })
	waitFor(t, "echo", func() bool { return strings.Contains(term.PlainText(), "back>") })

	term.SetColors(core.TerminalColors{Foreground: core.EncodeCellRGB(1, 2, 3), Background: core.EncodeCellRGB(255, 254, 253)})
	waitFor(t, "colors", func() bool {
		return strings.Contains(strings.Join(small.Facts(term.Address()), ""), `{"bg":"#fffefd","fg":"#010203"}`)
	})
}

// More output than the first credit allows arrives only if credit is given back.
func TestLongOutput(t *testing.T) {
	withCores(t, func(t *testing.T, dial hc.Dialer) {
		client := hc.New(dial)
		defer client.Close()
		term, err := client.Run(context.Background(), core.AgentClaude, shell(`i=0; while [ $i -lt 12000 ]; do echo "$i xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"; i=$((i+1)); done; echo the end; sleep 5`))
		if err != nil {
			t.Fatal(err)
		}
		waitFor(t, "end", func() bool { return strings.Contains(term.PlainText(), "the end") })
	})
}

func TestNoCore(t *testing.T) {
	client := hc.New(hc.Command("/no/such/hc", nil))
	defer client.Close()
	if err := client.Connect(context.Background()); !errors.Is(err, hc.ErrUnavailable) {
		t.Fatalf("error %v", err)
	}
	client = hc.New(hc.Command("/bin/echo", nil))
	defer client.Close()
	if err := client.Connect(context.Background()); !errors.Is(err, hc.ErrUnavailable) {
		t.Fatalf("error %v", err)
	}
}
