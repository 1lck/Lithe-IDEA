package term

import "testing"

// A program that enables its own input modes and is then killed cannot restore
// them: on Windows a Ctrl+C that ends the process raises no teardown, and a
// pager handed the terminal never knew about the modes the TUI armed. The
// shell's next prompt proves the program is gone, so the modes it armed there
// must not survive into the prompt that the user then types at.
func TestShellPromptReclaimsTheModesAKilledProgramLeft(t *testing.T) {
	term := newTerm(40, 10)
	term.SetPromptToken("tok")
	// The first prompt, then a command that arms a full-screen TUI's modes.
	term.Write([]byte("\x1b]133;A;motty=tok\a$ \x1b]133;B;motty=tok\a"))
	term.Write([]byte("\x1b]133;C;motty=tok\a"))
	term.Write([]byte("\x1b[?1049h\x1b[?1003h\x1b[?1006h\x1b[?1004h\x1b[?1h\x1b[?2004h\x1b[?25l"))
	term.Write([]byte("\x1b[>1u\x1b[>4;2m")) // kitty and xterm modifyOtherKeys
	if modes := term.Modes(); modes.Mouse != MouseAny || !modes.AltScreen || term.ModifyOtherKeys() != 2 {
		t.Fatalf("the program's modes were not taken: %+v mok=%d", modes, term.ModifyOtherKeys())
	}
	// The program is killed; the shell reports the command as finished and
	// draws its next prompt itself.
	term.Write([]byte("\x1b]133;D;130;motty=tok\a\x1b]133;A;motty=tok\a$ \x1b]133;B;motty=tok\a"))

	modes := term.Modes()
	if modes.AltScreen {
		t.Error("the alternate screen outlived the program that entered it")
	}
	if modes.Mouse != MouseOff {
		t.Errorf("mouse reporting is still armed: %v", modes.Mouse)
	}
	if modes.MouseEncoding != MouseEncodingX10 {
		t.Errorf("mouse encoding was left as %v", modes.MouseEncoding)
	}
	if modes.FocusReporting {
		t.Error("focus reporting outlived the program that asked for it")
	}
	if modes.AppCursorKeys {
		t.Error("application cursor keys outlived the program that asked for them")
	}
	if !modes.CursorVisible {
		t.Error("the cursor stayed hidden after the program that hid it")
	}
	if term.KeyboardFlags() != 0 {
		t.Errorf("kitty keyboard flags were left at %#x", term.KeyboardFlags())
	}
	if term.ModifyOtherKeys() != 0 {
		t.Errorf("modifyOtherKeys was left at %d", term.ModifyOtherKeys())
	}
	// The killed program armed bracketed paste and no prompt has re-armed it,
	// so it must not survive into the prompt the user types at: an old bash
	// behind a jump host would wrap every paste in "ESC [200~" … "ESC [201~"
	// and read the stray bytes as typed garbage. A shell that wants bracketed
	// paste turns it back on itself.
	if modes.BracketedPaste {
		t.Error("bracketed paste outlived the program that armed it")
	}
}

// A shell that does use bracketed paste re-arms it with DECSET 2004 as it draws
// its prompt, as readline and zle do. Reclaiming the modes the killed program
// left must not stop that prompt from getting it back.
func TestAPromptThatReArmsBracketedPasteKeepsIt(t *testing.T) {
	term := newTerm(40, 10)
	term.SetPromptToken("tok")
	term.Write([]byte("\x1b]133;A;motty=tok\a$ \x1b]133;B;motty=tok\a\x1b]133;C;motty=tok\a"))
	// The command ends and the shell draws its prompt, re-arming bracketed
	// paste between the prompt-start and prompt-end markers.
	term.Write([]byte("\x1b]133;D;0;motty=tok\a\x1b]133;A;motty=tok\a\x1b[?2004h$ \x1b]133;B;motty=tok\a"))

	if !term.Modes().BracketedPaste {
		t.Error("reclaiming the previous prompt dropped the bracketed paste the new prompt armed")
	}
}

// Only this shell's own integration proves the prompt is the user's. A marker a
// program echoed, or a marker from a nested login, says nothing about who owns
// the terminal now.
func TestAForeignPromptMarkerLeavesTheModesAlone(t *testing.T) {
	term := newTerm(40, 10)
	term.SetPromptToken("tok")
	term.Write([]byte("\x1b]133;A;motty=tok\a$ \x1b]133;B;motty=tok\a\x1b]133;C;motty=tok\a"))
	term.Write([]byte("\x1b[?1049h\x1b[?1003h\x1b[?1006h"))
	term.Write([]byte("\x1b]133;D;0;motty=other\a\x1b]133;A;motty=other\a\x1b]133;B;motty=other\a"))

	modes := term.Modes()
	if !modes.AltScreen || modes.Mouse != MouseAny {
		t.Fatalf("a foreign marker reclaimed the modes a live program may own: %+v", modes)
	}
}

// A command's end reclaims the modes only with an exit status, 0 to 255 in plain
// digits, however the marker is split.
func TestACommandEndReclaimsOnlyWithAValidStatus(t *testing.T) {
	armed := func() *Terminal {
		term := newTerm(40, 10)
		term.SetPromptToken("tok")
		term.Write([]byte("\x1b]133;C;motty=tok\a\x1b[?1049h"))
		return term
	}
	for _, status := range []string{"-1", "256", "bad", "07", ""} {
		term := armed()
		term.Write([]byte("\x1b]133;D;" + status + ";motty=tok\a"))
		if !term.Modes().AltScreen {
			t.Errorf("a command end with status %q reclaimed the modes", status)
		}
	}
	stream := []byte("\x1b]133;D;17;motty=tok\a")
	for cut := 0; cut <= len(stream); cut++ {
		term := armed()
		term.Write(stream[:cut])
		term.Write(stream[cut:])
		if term.Modes().AltScreen {
			t.Fatalf("split %d: the command end did not reclaim the modes", cut)
		}
	}
}
