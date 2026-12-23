package term

// ReclaimApplicationModes puts the terminal back in the state a shell prompt
// expects. A program arms modes for itself and restores them on the way out;
// one that never got to run its teardown (a Ctrl+C that ends it, a pager handed
// the terminal while the TUI behind it had already asked for mouse reports)
// leaves them armed. The screen then keeps reporting the mouse into the shell's
// line editor and keeps sending the wheel as arrow keys, so the prompt itself
// is unusable until the terminal is reset by hand.
//
// Two things prove that no program owns the terminal any more. The shell
// drawing its own prompt is one: it is the moment the modes belong to nobody.
// A shell that has just started is the other, and the stronger one, because a
// new process never asked for any of them; that is the proof Motty has when a
// connection drops and the program's teardown goes down with it.
//
// Bracketed paste is reclaimed with the rest, not left armed for the line
// editor. A shell that wants it re-arms it with DECSET 2004 as its prompt is
// drawn, so clearing it costs nothing there; but a shell that does not (an old
// bash reached through a jump host, a restricted menu) would otherwise keep
// wrapping every paste in "ESC [200~" … "ESC [201~", read that as typed
// garbage, and ring the bell on the stray 0~ and 1~ that land in the line.
func (t *Terminal) ReclaimApplicationModes() {
	if t.onAlt {
		// Leave the buffer the program entered. A 1049 program saved the main
		// screen's cursor on the way in; without one the cursor stays where the
		// prompt would have been drawn, rather than jumping to the top corner.
		t.leaveAlt(false)
		if t.scr.saved.valid {
			t.restoreCursor()
		} else {
			t.cx, t.cy = min(t.cx, t.cols-1), min(t.cy, t.rows-1)
			t.pend = false
		}
	}
	t.view = 0
	// A synchronized update left open would hold the presentation forever.
	t.setSync(false)
	// Insert, origin, application cursor keys and the keypad, margins, pen and
	// cursor shape are the DECSTR set: a new prompt starts from these.
	t.softReset()
	t.modes.Mouse, t.modes.MouseEncoding = MouseOff, MouseEncodingX10
	t.modes.FocusReporting, t.modes.Win32Input, t.modes.ReverseVideo = false, false, false
	t.modes.BracketedPaste = false
	t.modes.AlternateScroll = true
	t.modes.Newline = false
	// Every keystroke reaches the shell as a kitty report while the flags are
	// set, and the stack would replay a program's negotiation on the next push.
	t.ResetKeyboard()
	t.version++
}

// StopMouseReports turns mouse and focus reports off and leaves everything else
// as it is. It is for a terminal whose program is gone for good, as when its
// connection drops: nothing reads the reports any more, and while they stay
// armed a drag is sent to nobody instead of selecting the text left on screen.
// The screen, the alternate one included, keeps what the program last drew, so
// that text can still be read and copied.
func (t *Terminal) StopMouseReports() {
	if t.modes.Mouse == MouseOff && !t.modes.FocusReporting {
		return
	}
	t.modes.Mouse, t.modes.MouseEncoding = MouseOff, MouseEncodingX10
	t.modes.FocusReporting = false
	t.version++
}
