package settingswindow

import (
	"context"
	"slices"
	"sync"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

type fakeGitExecutionSource struct {
	mu            sync.Mutex
	local, global map[string][]string
	writes        []core.GitExecutionConfigureRequest
	err           error
}

func (f *fakeGitExecutionSource) snapshotLocked(scope core.GitIdentityScope) GitExecutionSnapshot {
	values := f.local
	if scope == core.GitIdentityGlobal {
		values = f.global
	}
	fields := []core.GitExecutionField{
		{Key: "fetch.prune", Choices: []string{"true", "false"}},
		{Key: "push.default", Choices: []string{"simple", "current", "upstream", "matching", "nothing"}},
	}
	var entries []core.GitExecutionEntry
	for i := range fields {
		fields[i].ConfiguredValues = append([]string{}, values[fields[i].Key]...)
		if v := values[fields[i].Key]; len(v) > 0 {
			entries = append(entries, core.GitExecutionEntry{Key: fields[i].Key, Value: v[len(v)-1], Effective: true, Scope: string(scope), Origin: "/repo/.git/config"})
		}
	}
	return GitExecutionSnapshot{
		Target: GitExecutionTarget{Root: "/repo", File: "/repo/" + string(scope) + ".config", IsRepository: true},
		Policy: core.GitExecutionState{Scope: scope, Fields: fields, Entries: entries},
	}
}

func (f *fakeGitExecutionSource) Inspect(_ context.Context, scope core.GitIdentityScope) (GitExecutionSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.snapshotLocked(scope), f.err
}

func (f *fakeGitExecutionSource) Configure(_ context.Context, _ GitExecutionTarget, req core.GitExecutionConfigureRequest) (GitExecutionSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.writes = append(f.writes, req)
	values := f.local
	if req.Scope == core.GitIdentityGlobal {
		values = f.global
	}
	if !slices.Equal(req.ExpectedValues, values[req.Key]) {
		return GitExecutionSnapshot{}, &core.Error{Code: core.CodeInvalidRequest, Message: "Git configuration changed; reload before saving"}
	}
	if req.Value == nil {
		delete(values, req.Key)
	} else {
		values[req.Key] = []string{*req.Value}
	}
	return f.snapshotLocked(req.Scope), f.err
}

func openGitExecution(t *testing.T, src GitExecutionSource, log func(string, error)) (*window, *windowDriver) {
	t.Helper()
	w := newWindow(NewController(Options{
		Text:     func() *i18n.Messages { return i18n.For(i18n.English) },
		Language: func() i18n.Language { return i18n.English }, SystemLanguage: i18n.English,
		GitExecution: src, SettingsError: log,
	}), Values{Language: "en-US", Theme: "dark"})
	w.sess.page = pageGit
	d := openWindow(t, w)
	waitGitIdentity(t, d, func() bool { return !w.gitExecution.busy })
	return w, d
}

func executionTestField(t *testing.T, w *window, key string) core.GitExecutionField {
	t.Helper()
	for _, field := range w.gitExecution.snapshot.Policy.Fields {
		if field.Key == key {
			return field
		}
	}
	t.Fatalf("field %s missing", key)
	return core.GitExecutionField{}
}

func TestGitExecutionCardReadsDraftsSavesConflictsAndResets(t *testing.T) {
	src := &fakeGitExecutionSource{local: map[string][]string{"fetch.prune": {"yes", "false"}}, global: map[string][]string{"push.default": {"current"}}}
	var failures []string
	w, d := openGitExecution(t, src, func(action string, _ error) { failures = append(failures, action) })
	if !w.gitExecution.ready || len(src.writes) != 0 {
		t.Fatal("opening must read without writing")
	}
	w.gitExecution.values["fetch.prune"] = "true"
	w.gitExecution.values["push.default"] = "upstream"
	d.pump()
	if len(src.writes) != 0 {
		t.Fatal("editing draft wrote configuration")
	}
	w.startGitExecutionWrite(executionTestField(t, w, "fetch.prune"), strPtr("true"))
	waitGitIdentity(t, d, func() bool { return !w.gitExecution.busy })
	if len(src.writes) != 1 || !slices.Equal(src.writes[0].ExpectedValues, []string{"yes", "false"}) {
		t.Fatalf("write baseline = %+v", src.writes)
	}
	if w.gitExecution.values["push.default"] != "upstream" {
		t.Fatal("saving one field discarded sibling draft")
	}
	src.mu.Lock()
	src.local["fetch.prune"] = []string{"false"}
	src.mu.Unlock()
	w.gitExecution.values["fetch.prune"] = "false"
	w.startGitExecutionWrite(executionTestField(t, w, "fetch.prune"), strPtr("false"))
	waitGitIdentity(t, d, func() bool { return !w.gitExecution.busy })
	if !w.gitExecution.stale || w.gitExecution.failure != i18n.Shared(i18n.English, "desktop.git.settings.identityConflict") || w.gitExecution.values["fetch.prune"] != "false" {
		t.Fatalf("conflict did not preserve draft: %+v", w.gitExecution)
	}
	if !slices.Equal(failures, []string{"git_execution"}) {
		t.Fatalf("conflict logging = %v", failures)
	}
	w.startGitExecutionWrite(executionTestField(t, w, "push.default"), strPtr("matching"))
	if w.gitExecution.busy || len(src.writes) != 2 {
		t.Fatal("stale snapshot still writable")
	}
	w.startGitExecutionInspect(core.GitIdentityLocal)
	waitGitIdentity(t, d, func() bool { return !w.gitExecution.busy })
	if w.gitExecution.values["push.default"] != gitExecutionUnset || w.gitExecution.stale {
		t.Fatal("reload did not discard stale drafts")
	}
	w.startGitExecutionWrite(executionTestField(t, w, "fetch.prune"), nil)
	waitGitIdentity(t, d, func() bool { return !w.gitExecution.busy })
	if len(src.local["fetch.prune"]) != 0 || w.gitExecution.values["fetch.prune"] != gitExecutionUnset {
		t.Fatal("reset did not remove local override")
	}
	w.startGitExecutionInspect(core.GitIdentityGlobal)
	waitGitIdentity(t, d, func() bool { return !w.gitExecution.busy })
	w.gitExecution.values["push.default"] = "simple"
	w.startGitExecutionWrite(executionTestField(t, w, "push.default"), strPtr("simple"))
	waitGitIdentity(t, d, func() bool { return !w.gitExecution.busy })
	last := src.writes[len(src.writes)-1]
	if last.Scope != core.GitIdentityGlobal || !slices.Equal(last.ExpectedValues, []string{"current"}) {
		t.Fatalf("global save = %+v", last)
	}
	writes := len(src.writes)
	reopened, reopenedDriver := openGitExecution(t, src, nil)
	if reopened.gitExecution.values["fetch.prune"] != gitExecutionUnset {
		t.Fatal("reopening did not read the reset local value")
	}
	reopened.startGitExecutionInspect(core.GitIdentityGlobal)
	waitGitIdentity(t, reopenedDriver, func() bool { return !reopened.gitExecution.busy })
	if reopened.gitExecution.values["push.default"] != "simple" || len(src.writes) != writes {
		t.Fatal("reopening did not read the saved global value without writing")
	}
}

func TestGitExecutionCardUntrustedAndEmptyConfiguredValue(t *testing.T) {
	src := &fakeGitExecutionSource{local: map[string][]string{"fetch.prune": {""}}, global: map[string][]string{}}
	w, d := openGitExecution(t, src, nil)
	if w.gitExecution.values["fetch.prune"] != "" || w.gitExecution.values["fetch.prune"] == gitExecutionUnset {
		t.Fatal("empty configured value mistaken for absence")
	}
	src.mu.Lock()
	src.err = &core.Error{Code: core.CodeGitUntrustedWorkspace, Message: "untrusted"}
	src.mu.Unlock()
	w.startGitExecutionInspect(core.GitIdentityLocal)
	waitGitIdentity(t, d, func() bool { return !w.gitExecution.busy })
	if !w.gitExecution.untrusted || !w.gitExecution.stale {
		t.Fatal("failed inspection did not block writes")
	}
}

func TestGitExecutionEffectiveValuesComeFromCore(t *testing.T) {
	state := core.GitExecutionState{
		Entries: []core.GitExecutionEntry{
			{Key: "fetch.recursesubmodules", Value: "false", Effective: false},
			{Key: "fetch.recursesubmodules", Value: "on-demand", Effective: true, Origin: "file:/repo/.git/config"},
		}, FetchOptions: &core.GitFetchOptions{Prune: true, Submodules: core.GitFetchSubmodulesInherit},
	}
	value, _ := gitExecutionEffective(i18n.English, state, "lithe.fetch.submodules")
	want := i18n.SharedFormat(i18n.English, "desktop.git.execution.followGitValue", map[string]string{"value": i18n.Shared(i18n.English, "desktop.git.execution.submodulesOnDemand")})
	if value != want {
		t.Fatalf("inherited value = %q, want %q", value, want)
	}
	value, _ = gitExecutionEffective(i18n.English, state, "pull.rebase")
	if value != i18n.Shared(i18n.English, "desktop.git.execution.gitDefault") {
		t.Fatalf("view invented implicit Git default: %s", value)
	}
}
