package commandinstall

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

func TestFailuresAreLocalized(t *testing.T) {
	format := func(key string, values map[string]string) string { return i18n.SharedFormat(i18n.English, key, values) }
	for _, test := range []struct {
		err  error
		want string
	}{
		{&Error{Code: FailedCode, ExitCode: 3}, format("desktop.plugins.commandInstallFailed", map[string]string{"code": "3"})},
		{&Error{Code: FailedCode, ExitCode: -1}, i18n.Shared(i18n.English, "desktop.plugins.commandInstallStopped")},
		{&Error{Code: TimedOutCode, Timeout: 5 * time.Minute}, format("desktop.plugins.commandInstallTimedOut", map[string]string{"seconds": "300"})},
		{&Error{Code: CommandsMissingCode, Commands: []string{"a", "b"}, Directory: "/d"},
			format("desktop.plugins.commandInstallCommandsMissing", map[string]string{"commands": List([]string{"a", "b"}), "directory": "/d"})},
		{&Error{Code: DownloadFailedCode, Err: errors.New("HTTP 404")},
			format("desktop.plugins.commandInstallDownloadFailed", map[string]string{"reason": "HTTP 404"})},
		{&Error{Code: ChecksumMismatchCode, Err: errors.New("digest differs")},
			i18n.Shared(i18n.English, "desktop.plugins.commandInstallChecksumMismatch")},
		{&Error{Code: ArchiveInvalidCode, Err: errors.New("entry escapes the root")},
			format("desktop.plugins.commandInstallArchiveInvalid", map[string]string{"reason": "entry escapes the root"})},
		{&coreapi.ToolUnavailableError{Tool: "dev.example:builder", Code: "notFound"}, format("desktop.plugins.commandInstallToolMissing", map[string]string{"tool": "Builder"})},
		{errors.New("disk full"), format("desktop.plugins.commandInstallError", map[string]string{"reason": "disk full"})},
	} {
		if got := FailureText(i18n.English, "Builder", test.err); got != test.want {
			t.Errorf("%v: %q, want %q", test.err, got, test.want)
		}
	}
}

func TestOutputKeepsTheLastLinesAndTheLastPhase(t *testing.T) {
	woken := 0
	output := NewOutput(func() { woken++ })
	if output.Text() != "" {
		t.Fatalf("text = %q", output.Text())
	}
	if _, ok := output.LastProgress(); ok {
		t.Fatal("a phase before any was reported")
	}
	for i := range OutputLines + 5 {
		output.Add("line " + string(rune('a'+i%26)))
	}
	lines := strings.Split(output.Text(), "\n")
	if len(lines) != OutputLines || lines[0] != "line f" {
		t.Fatalf("kept %d lines from %q", len(lines), lines[0])
	}
	output.SetProgress(Progress{ID: "sample", Phase: "extracting"})
	if progress, ok := output.LastProgress(); !ok || progress.Phase != "extracting" || woken != OutputLines+6 {
		t.Fatalf("progress = %+v, %v, woken %d", progress, ok, woken)
	}
	var none *Output
	if none.Text() != "" {
		t.Fatal("a nil output has text")
	}
}

func TestOfferPicksTheFirstTargetWithADirectory(t *testing.T) {
	offer := Offer{Targets: []Target{
		{Target: coreapi.CommandInstallManaged},
		{Target: coreapi.CommandInstallToolDefault, Directory: "/tool/bin"},
	}}
	if offer.FirstUsableTarget() != coreapi.CommandInstallToolDefault || offer.Usable(coreapi.CommandInstallManaged) || !offer.Usable(coreapi.CommandInstallToolDefault) || offer.Usable("other") {
		t.Fatalf("offer = %+v", offer)
	}
	if (Offer{}).FirstUsableTarget() != "" {
		t.Fatal("an offer without targets has a usable one")
	}
}
