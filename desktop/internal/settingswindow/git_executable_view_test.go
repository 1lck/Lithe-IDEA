package settingswindow

import (
	"context"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

func TestGitExecutableResetDiscardsDraftButBackgroundProbePreservesIt(t *testing.T) {
	const configured, detected = "/opt/git/bin/git", "/usr/bin/git"
	var saved []string
	w := newWindow(NewController(Options{
		ProbeGitExecutable: func(_ context.Context, candidate string) (core.GitExecutableInfo, error) {
			if candidate == "" {
				candidate = detected
			}
			return core.GitExecutableInfo{Executable: &candidate}, nil
		},
		SetGitExecutable: func(path string) { saved = append(saved, path) },
	}), Values{Language: "en", Theme: "dark", GitExecutable: configured})
	w.sess.page = pageGit
	d := openWindow(t, w)
	ready := func() bool { return w.gitExecutable.ready && !w.gitExecutable.busy }
	waitGitIdentity(t, d, ready)

	save := i18n.Shared(i18n.English, "desktop.git.settings.identitySave")
	d.click(i18n.Shared(i18n.English, "desktop.git.settings.executable"))
	d.typeText("-draft")
	d.pump()
	draft := w.gitExecutable.input.Text()
	if draft == configured || d.first(save).Disabled {
		t.Fatalf("edited Git path %q is not a saveable draft", draft)
	}
	w.startGitExecutableProbe(configured, false)
	waitGitIdentity(t, d, ready)
	if got := w.gitExecutable.input.Text(); got != draft || len(saved) != 0 || d.first(save).Disabled {
		t.Fatalf("background probe left input %q and saves %q, want editable %q and no saves", got, saved, draft)
	}

	d.click(i18n.Shared(i18n.English, "desktop.git.settings.executableAutoReset"))
	waitGitIdentity(t, d, ready)
	if len(saved) != 1 || saved[0] != "" || w.sess.values.GitExecutable != "" {
		t.Fatalf("reset saved %q, configured path %q, want one empty override", saved, w.sess.values.GitExecutable)
	}
	if got := w.gitExecutable.input.Text(); got != detected || !d.first(save).Disabled {
		t.Fatalf("after reset got %q, want %q with Save disabled", got, detected)
	}
}
