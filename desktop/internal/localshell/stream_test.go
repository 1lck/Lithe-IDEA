package localshell

import (
	"errors"
	"io"
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

func TestPromptResizeWaitsForStableSizeAndDropsRoundTrip(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var sizes []int
		shell := resizeTestShell(backend{resize: func(cols, rows int) { sizes = append(sizes, cols) }})
		shell.sawMark('B')
		go shell.resizeLoop()
		defer close(shell.resizeWake)
		for _, cols := range []int{90, 80, 92, 95} {
			shell.Resize(cols, 24)
			synctest.Wait()
			// test-stability: allow(go-real-sleep) reason: advance the synctest virtual clock by half the stability window.
			time.Sleep(promptResizeDelay / 2)
			synctest.Wait()
			if len(sizes) != 0 {
				t.Fatal(sizes)
			}
		}
		// test-stability: allow(go-real-sleep) reason: advance the synctest virtual clock past the stability window.
		time.Sleep(promptResizeDelay)
		synctest.Wait()
		shell.Resize(90, 24)
		shell.Resize(95, 24)
		synctest.Wait()
		// test-stability: allow(go-real-sleep) reason: advance the synctest virtual clock so the stable size is sent.
		time.Sleep(promptResizeDelay)
		synctest.Wait()
		if !slices.Equal(sizes, []int{95}) {
			t.Fatal(sizes)
		}
		shell.sawMark('C')
		shell.Resize(100, 24)
		synctest.Wait()
		// test-stability: allow(go-real-sleep) reason: advance the synctest virtual clock past the resize interval.
		time.Sleep(resizeInterval)
		synctest.Wait()
		if !slices.Equal(sizes, []int{95, 100}) {
			t.Fatal(sizes)
		}
	})
}

type shortWriter struct {
	resizeTestIO
	data []byte
	fail bool
}

func (w *shortWriter) Write(data []byte) (int, error) {
	if w.fail {
		return 0, io.ErrClosedPipe
	}
	w.data = append(w.data, data[0])
	return 1, nil
}
func TestWriteResumeAfterBackpressureAndPermanentFailure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		writer := &shortWriter{}
		shell := resizeTestShell(backend{io: writer})
		shell.input = make(chan []byte, 1)
		wakes := 0
		shell.notify = func() { wakes++ }
		input := []byte("abc")
		if !shell.Write(input) || shell.Write([]byte("d")) {
			t.Fatal("incorrect admission")
		}
		input[0] = 'X'
		go shell.writeLoop()
		defer close(shell.input)
		synctest.Wait()
		if string(writer.data) != "abc" || wakes != 1 {
			t.Fatalf("data %q, wakes %d", writer.data, wakes)
		}
		writer.fail = true
		if !shell.Write([]byte("d")) {
			t.Fatal("no room after dequeue")
		}
		synctest.Wait()
		if wakes != 2 || !errors.Is(shell.StreamError(), io.ErrClosedPipe) || shell.Write([]byte("e")) {
			t.Fatal("writer failure was not terminal")
		}
	})
}
