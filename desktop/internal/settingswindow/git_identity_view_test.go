package settingswindow

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

type fakeGitIdentitySource struct {
	mu                   sync.Mutex
	isRepo               bool
	localName            *string
	localEmail           *string
	globalName           *string
	globalEmail          *string
	localGpgSign         *string
	globalGpgSign        *string
	localGpgFormat       *string
	globalGpgFormat      *string
	localSigningKey      *string
	globalSigningKey     *string
	availableSigningKeys []core.GitSigningKeyCandidate
	localFile            string
	globalFile           string
	err                  error
	inspectCalls         int
	writeCalls           int
}

func strPtr(s string) *string { return &s }

func (f *fakeGitIdentitySource) effectiveField(local, global *string) (*string, *core.GitConfigOrigin) {
	if f.isRepo && local != nil {
		return local, &core.GitConfigOrigin{Scope: "local", File: &f.localFile}
	}
	if global != nil {
		return global, &core.GitConfigOrigin{Scope: "global", File: &f.globalFile}
	}
	return nil, nil
}

func (f *fakeGitIdentitySource) snapshotLocked(scope core.GitIdentityScope) core.GitSetupState {
	var cfgName, cfgEmail, cfgGpgSign, cfgGpgFormat, cfgSigningKey *string
	var target *string
	if scope == core.GitIdentityLocal {
		cfgName, cfgEmail = f.localName, f.localEmail
		cfgGpgSign, cfgGpgFormat, cfgSigningKey = f.localGpgSign, f.localGpgFormat, f.localSigningKey
		if f.isRepo && f.localFile != "" {
			t := f.localFile
			target = &t
		}
	} else {
		cfgName, cfgEmail = f.globalName, f.globalEmail
		cfgGpgSign, cfgGpgFormat, cfgSigningKey = f.globalGpgSign, f.globalGpgFormat, f.globalSigningKey
		if f.globalFile != "" {
			t := f.globalFile
			target = &t
		}
	}
	effName, effNameOrigin := f.effectiveField(f.localName, f.globalName)
	effEmail, effEmailOrigin := f.effectiveField(f.localEmail, f.globalEmail)
	effGpgSign, effGpgSignOrigin := f.effectiveField(f.localGpgSign, f.globalGpgSign)
	effGpgFormat, effGpgFormatOrigin := f.effectiveField(f.localGpgFormat, f.globalGpgFormat)
	effSigningKey, effSigningKeyOrigin := f.effectiveField(f.localSigningKey, f.globalSigningKey)
	return core.GitSetupState{
		IsRepository:              f.isRepo,
		Scope:                     scope,
		ConfiguredName:            cfgName,
		ConfiguredEmail:           cfgEmail,
		EffectiveName:             effName,
		EffectiveEmail:            effEmail,
		EffectiveNameOrigin:       effNameOrigin,
		EffectiveEmailOrigin:      effEmailOrigin,
		ConfiguredGpgSign:         cfgGpgSign,
		EffectiveGpgSign:          effGpgSign,
		EffectiveGpgSignOrigin:    effGpgSignOrigin,
		ConfiguredGpgFormat:       cfgGpgFormat,
		EffectiveGpgFormat:        effGpgFormat,
		EffectiveGpgFormatOrigin:  effGpgFormatOrigin,
		ConfiguredSigningKey:      cfgSigningKey,
		EffectiveSigningKey:       effSigningKey,
		EffectiveSigningKeyOrigin: effSigningKeyOrigin,
		AvailableSigningKeys:      append([]core.GitSigningKeyCandidate(nil), f.availableSigningKeys...),
		TargetFile:                target,
	}
}

func (f *fakeGitIdentitySource) Inspect(_ context.Context, scope core.GitIdentityScope) (core.GitSetupState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return core.GitSetupState{}, f.err
	}
	f.inspectCalls++
	return f.snapshotLocked(scope), nil
}

func (f *fakeGitIdentitySource) slotLocked(scope core.GitIdentityScope, key core.GitIdentityKey) **string {
	if scope == core.GitIdentityLocal {
		switch key {
		case core.GitIdentityName:
			return &f.localName
		case core.GitIdentityEmail:
			return &f.localEmail
		case core.GitIdentityGpgSign:
			return &f.localGpgSign
		case core.GitIdentityGpgFormat:
			return &f.localGpgFormat
		case core.GitIdentitySigningKey:
			return &f.localSigningKey
		}
	}
	switch key {
	case core.GitIdentityName:
		return &f.globalName
	case core.GitIdentityEmail:
		return &f.globalEmail
	case core.GitIdentityGpgSign:
		return &f.globalGpgSign
	case core.GitIdentityGpgFormat:
		return &f.globalGpgFormat
	case core.GitIdentitySigningKey:
		return &f.globalSigningKey
	}
	return &f.globalName
}

func (f *fakeGitIdentitySource) Configure(_ context.Context, req core.GitConfigureIdentityRequest) (core.GitSetupState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.writeCalls++
	slot := f.slotLocked(req.Scope, req.Key)
	if req.Expected != nil {
		same := (*slot == nil && req.Expected.Value == nil) || (*slot != nil && req.Expected.Value != nil && **slot == *req.Expected.Value)
		if !same {
			return core.GitSetupState{}, &core.Error{Code: core.CodeGitIdentityChanged, Message: "changed externally"}
		}
	}
	if req.Value == nil {
		*slot = nil
	} else {
		v := *req.Value
		*slot = &v
	}
	return f.snapshotLocked(req.Scope), nil
}

func waitGitIdentity(t *testing.T, d *windowDriver, ready func() bool) {
	t.Helper()
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	d.pump()
	for !ready() {
		select {
		case <-d.driver.Wakes():
			d.pump()
		case <-deadline.C:
			t.Fatal("timed out waiting for git settings state")
		}
	}
	d.pump()
}

func TestGitIdentityCardReadsSavesDetectsConflictAndResets(t *testing.T) {
	src := &fakeGitIdentitySource{
		isRepo:      true,
		globalName:  strPtr("Global Alice"),
		globalEmail: strPtr("alice@example.com"),
		localFile:   "/repo/.git/config",
		globalFile:  "/home/alice/.gitconfig",
	}
	language := i18n.English
	w := newWindow(NewController(Options{
		Text:           func() *i18n.Messages { return i18n.For(language) },
		Language:       func() i18n.Language { return language },
		SystemLanguage: language,
		GitIdentity:    src,
	}), Values{Language: language.Code(), Theme: "dark"})
	w.sess.page = pageGit
	d := openWindow(t, w)
	waitGitIdentity(t, d, func() bool { return w.gitIdentity.ready && !w.gitIdentity.busy })

	// Opening the page must be strictly read-only and echo the inherited effective values.
	if src.writeCalls != 0 {
		t.Fatalf("opening git settings triggered %d writes, want 0", src.writeCalls)
	}
	if got := w.gitIdentity.name.Text(); got != "Global Alice" {
		t.Fatalf("name draft = %q, want inherited %q", got, "Global Alice")
	}
	wantInherited := i18n.SharedFormat(language, "desktop.git.settings.identityInherited", map[string]string{
		"value":  "Global Alice",
		"source": i18n.Shared(language, "desktop.git.settings.scopeGlobal"),
	})
	if got := w.gitIdentityStatusText(language, w.gitIdentity.state.ConfiguredName, w.gitIdentity.state.EffectiveName, w.gitIdentity.state.EffectiveNameOrigin); got != wantInherited {
		t.Fatalf("status badge = %q, want %q", got, wantInherited)
	}
	if !d.has(i18n.Shared(language, "desktop.git.settings.identityReload")) {
		t.Fatal("expected Reload button to be rendered")
	}

	// Edit author name and explicitly save a local override.
	w.gitIdentity.name.SetText("Local Bob")
	d.pump()
	w.startGitIdentityWrite(core.GitIdentityName, strPtr("Local Bob"), w.gitIdentity.state.ConfiguredName)
	waitGitIdentity(t, d, func() bool { return !w.gitIdentity.busy })
	if src.localName == nil || *src.localName != "Local Bob" {
		t.Fatalf("localName = %v, want Local Bob", src.localName)
	}
	wantOverride := i18n.Shared(language, "desktop.git.settings.identityLocalOverride")
	if got := w.gitIdentityStatusText(language, w.gitIdentity.state.ConfiguredName, w.gitIdentity.state.EffectiveName, w.gitIdentity.state.EffectiveNameOrigin); got != wantOverride {
		t.Fatalf("status badge after save = %q, want %q", got, wantOverride)
	}
	if !d.has(i18n.Shared(language, "desktop.git.settings.identityReset")) {
		t.Fatal("expected Reset button after saving local override")
	}

	// Simulate an external edit to .git/config and verify conflict protection keeps the draft.
	src.mu.Lock()
	src.localName = strPtr("External Carol")
	src.mu.Unlock()
	w.gitIdentity.name.SetText("Draft Dave")
	w.startGitIdentityWrite(core.GitIdentityName, strPtr("Draft Dave"), w.gitIdentity.state.ConfiguredName)
	waitGitIdentity(t, d, func() bool { return !w.gitIdentity.busy })
	if !w.gitIdentity.stale || w.gitIdentity.failure != i18n.Shared(w.marketLanguage(), "desktop.git.settings.identityConflict") {
		t.Fatalf("expected conflict error, got stale=%v failure=%q", w.gitIdentity.stale, w.gitIdentity.failure)
	}
	if got := w.gitIdentity.name.Text(); got != "Draft Dave" {
		t.Fatalf("conflict cleared user draft: got %q, want Draft Dave", got)
	}

	// Reload refreshes the baseline, and Reset removes the local override.
	w.startGitIdentityInspect(core.GitIdentityLocal)
	waitGitIdentity(t, d, func() bool { return !w.gitIdentity.busy })
	if got := w.gitIdentity.name.Text(); got != "External Carol" {
		t.Fatalf("after reload name = %q, want External Carol", got)
	}
	w.startGitIdentityWrite(core.GitIdentityName, nil, w.gitIdentity.state.ConfiguredName)
	waitGitIdentity(t, d, func() bool { return !w.gitIdentity.busy })
	if src.localName != nil {
		t.Fatalf("after reset localName = %q, want nil", *src.localName)
	}
	if got := w.gitIdentity.name.Text(); got != "Global Alice" {
		t.Fatalf("after reset name = %q, want inherited Global Alice", got)
	}
}

func TestGitExecutableCardProbesTestsSavesAndResetsToAutoDetect(t *testing.T) {
	var saved []string
	language := i18n.English
	probe := func(_ context.Context, candidate string) (core.GitExecutableInfo, error) {
		switch candidate {
		case "":
			return core.GitExecutableInfo{Executable: strPtr("/usr/bin/git"), Version: strPtr("git version 2.47.0")}, nil
		case "/opt/homebrew/bin/git":
			return core.GitExecutableInfo{Executable: strPtr("/opt/homebrew/bin/git"), Version: strPtr("git version 2.49.0")}, nil
		default:
			return core.GitExecutableInfo{}, nil
		}
	}
	w := newWindow(NewController(Options{
		Text:               func() *i18n.Messages { return i18n.For(language) },
		Language:           func() i18n.Language { return language },
		SystemLanguage:     language,
		ProbeGitExecutable: probe,
		SetGitExecutable:   func(p string) { saved = append(saved, p) },
	}), Values{Language: language.Code(), Theme: "dark"})
	w.sess.page = pageGit
	d := openWindow(t, w)
	waitGitIdentity(t, d, func() bool { return w.gitExecutable.ready && !w.gitExecutable.busy })

	if len(saved) != 0 {
		t.Fatalf("opening page saved git executable %v, want none", saved)
	}
	if got := w.gitExecutable.input.Text(); got != "/usr/bin/git" {
		t.Fatalf("auto-detected input = %q, want /usr/bin/git", got)
	}
	if status := w.gitExecutableStatusText(language); !strings.Contains(status, "/usr/bin/git") || !strings.Contains(status, "2.47.0") {
		t.Fatalf("auto status = %q, want effective path and version", status)
	}

	// Test a custom candidate without saving.
	w.gitExecutable.input.SetText("/opt/homebrew/bin/git")
	w.startGitExecutableProbe("/opt/homebrew/bin/git", true)
	waitGitIdentity(t, d, func() bool { return !w.gitExecutable.busy })
	if len(saved) != 0 {
		t.Fatalf("Test button persisted executable: %v", saved)
	}
	if w.gitExecutable.testIsError || !strings.Contains(w.gitExecutable.testNote, "2.49.0") {
		t.Fatalf("testNote = %q (err=%v), want 2.49.0 success", w.gitExecutable.testNote, w.gitExecutable.testIsError)
	}

	// Test a missing binary reports an error note without saving.
	w.startGitExecutableProbe("/nonexistent/git", true)
	waitGitIdentity(t, d, func() bool { return !w.gitExecutable.busy })
	if !w.gitExecutable.testIsError || !strings.Contains(w.gitExecutable.testNote, "/nonexistent/git") {
		t.Fatalf("missing testNote = %q (err=%v), want not-found error", w.gitExecutable.testNote, w.gitExecutable.testIsError)
	}

	// Save custom path and verify re-probe + application-setting badge.
	w.saveGitExecutable("/opt/homebrew/bin/git")
	waitGitIdentity(t, d, func() bool { return !w.gitExecutable.busy })
	if len(saved) != 1 || saved[0] != "/opt/homebrew/bin/git" {
		t.Fatalf("saved = %v, want [/opt/homebrew/bin/git]", saved)
	}
	if status := w.gitExecutableStatusText(language); !strings.Contains(status, "2.49.0") {
		t.Fatalf("custom status = %q, want 2.49.0", status)
	}

	// Reset to Auto-detect clears the custom override and re-probes PATH Git.
	w.saveGitExecutable("")
	waitGitIdentity(t, d, func() bool { return !w.gitExecutable.busy })
	if len(saved) != 2 || saved[1] != "" {
		t.Fatalf("saved after reset = %v, want trailing empty string", saved)
	}
	if got := w.gitExecutable.input.Text(); got != "/usr/bin/git" {
		t.Fatalf("input after auto-detect reset = %q, want /usr/bin/git", got)
	}
}

func TestGitSigningCardConfiguresGpgAndSshWithConflictProtection(t *testing.T) {
	src := &fakeGitIdentitySource{
		isRepo: true,
		availableSigningKeys: []core.GitSigningKeyCandidate{
			{Format: "openpgp", KeyID: "AAAABBBBCCCCDDDD", Label: "AAAABBBBCCCCDDDD · Alice <alice@example.com>"},
			{Format: "ssh", KeyID: "/home/alice/.ssh/id_ed25519.pub", Label: "id_ed25519.pub · alice@laptop"},
		},
		localFile:  "/repo/.git/config",
		globalFile: "/home/alice/.gitconfig",
	}
	language := i18n.English
	w := newWindow(NewController(Options{
		Text:           func() *i18n.Messages { return i18n.For(language) },
		Language:       func() i18n.Language { return language },
		SystemLanguage: language,
		GitIdentity:    src,
	}), Values{Language: language.Code(), Theme: "dark"})
	w.sess.page = pageGit
	d := openWindow(t, w)
	waitGitIdentity(t, d, func() bool { return w.gitIdentity.ready && !w.gitIdentity.busy })

	// Unset signing settings show Git's official defaults rather than bare "Auto".
	if got := w.gitSigningBoolStatusText(language, w.gitIdentity.state.ConfiguredGpgSign, w.gitIdentity.state.EffectiveGpgSign, w.gitIdentity.state.EffectiveGpgSignOrigin); got != i18n.Shared(language, "desktop.git.settings.signingDefaultDisabled") {
		t.Fatalf("default gpgsign status = %q", got)
	}
	if got := w.gitSigningFormatStatusText(language, w.gitIdentity.state.ConfiguredGpgFormat, w.gitIdentity.state.EffectiveGpgFormat, w.gitIdentity.state.EffectiveGpgFormatOrigin); got != i18n.Shared(language, "desktop.git.settings.signingDefaultFormat") {
		t.Fatalf("default gpg.format status = %q", got)
	}

	// Enable commit signing, switch to SSH, and set signing key.
	w.startGitIdentityWrite(core.GitIdentityGpgSign, strPtr("true"), nil)
	waitGitIdentity(t, d, func() bool { return !w.gitIdentity.busy })
	w.startGitIdentityWrite(core.GitIdentityGpgFormat, strPtr("ssh"), nil)
	waitGitIdentity(t, d, func() bool { return !w.gitIdentity.busy })
	w.startGitIdentityWrite(core.GitIdentitySigningKey, strPtr("/home/alice/.ssh/id_ed25519.pub"), nil)
	waitGitIdentity(t, d, func() bool { return !w.gitIdentity.busy })

	if !w.gitIdentity.gpgSignBase || w.gitIdentity.gpgFormatBase != "ssh" || w.gitIdentity.signingKey.Text() != "/home/alice/.ssh/id_ed25519.pub" {
		t.Fatalf("unexpected signing state after saves: sign=%v format=%q key=%q", w.gitIdentity.gpgSignBase, w.gitIdentity.gpgFormatBase, w.gitIdentity.signingKey.Text())
	}

	// External modification to user.signingkey must fail with conflict and keep draft.
	src.mu.Lock()
	src.localSigningKey = strPtr("/home/alice/.ssh/external.pub")
	src.mu.Unlock()
	w.gitIdentity.signingKey.SetText("/home/alice/.ssh/draft.pub")
	w.startGitIdentityWrite(core.GitIdentitySigningKey, strPtr("/home/alice/.ssh/draft.pub"), w.gitIdentity.state.ConfiguredSigningKey)
	waitGitIdentity(t, d, func() bool { return !w.gitIdentity.busy })
	if !w.gitIdentity.stale || w.gitIdentity.signingKey.Text() != "/home/alice/.ssh/draft.pub" {
		t.Fatalf("expected conflict preserving draft, got stale=%v key=%q", w.gitIdentity.stale, w.gitIdentity.signingKey.Text())
	}
}

func TestGitExecutableCardRejectsInvalidExecutableBeforePersisting(t *testing.T) {
	var saved []string
	language := i18n.English
	probe := func(_ context.Context, candidate string) (core.GitExecutableInfo, error) {
		switch candidate {
		case "":
			return core.GitExecutableInfo{Executable: strPtr("/usr/bin/git"), Version: strPtr("git version 2.47.0")}, nil
		case "/bad/git":
			return core.GitExecutableInfo{}, errors.New("exit status 1")
		default:
			return core.GitExecutableInfo{}, nil
		}
	}
	w := newWindow(NewController(Options{
		Text:               func() *i18n.Messages { return i18n.For(language) },
		Language:           func() i18n.Language { return language },
		SystemLanguage:     language,
		ProbeGitExecutable: probe,
		SetGitExecutable:   func(p string) { saved = append(saved, p) },
	}), Values{Language: language.Code(), Theme: "dark"})
	w.sess.page = pageGit
	d := openWindow(t, w)
	waitGitIdentity(t, d, func() bool { return w.gitExecutable.ready && !w.gitExecutable.busy })

	// Saving a failing executable must reject without persisting.
	w.gitExecutable.input.SetText("/bad/git")
	w.saveGitExecutable("/bad/git")
	waitGitIdentity(t, d, func() bool { return !w.gitExecutable.busy })
	if len(saved) != 0 || !w.gitExecutable.testIsError || w.sess.values.GitExecutable != "" {
		t.Fatalf("bad save persisted=%v testIsError=%v val=%q", saved, w.gitExecutable.testIsError, w.sess.values.GitExecutable)
	}

	// Saving an unresolvable path must reject without persisting.
	w.gitExecutable.input.SetText("/missing/git")
	w.saveGitExecutable("/missing/git")
	waitGitIdentity(t, d, func() bool { return !w.gitExecutable.busy })
	if len(saved) != 0 || !w.gitExecutable.testIsError || !strings.Contains(w.gitExecutable.testNote, "/missing/git") {
		t.Fatalf("missing save persisted=%v testIsError=%v note=%q", saved, w.gitExecutable.testIsError, w.gitExecutable.testNote)
	}
}

func TestGitSigningCardPreservesUnsavedSiblingDraftsOnSave(t *testing.T) {
	src := &fakeGitIdentitySource{
		isRepo:     true,
		localFile:  "/repo/.git/config",
		globalFile: "/home/alice/.gitconfig",
	}
	language := i18n.English
	w := newWindow(NewController(Options{
		Text:           func() *i18n.Messages { return i18n.For(language) },
		Language:       func() i18n.Language { return language },
		SystemLanguage: language,
		GitIdentity:    src,
	}), Values{Language: language.Code(), Theme: "dark"})
	w.sess.page = pageGit
	d := openWindow(t, w)
	waitGitIdentity(t, d, func() bool { return w.gitIdentity.ready && !w.gitIdentity.busy })

	// Stage edits across all three signing fields, then save only gpgSign.
	w.gitIdentity.gpgSignDraft = true
	w.gitIdentity.gpgFormatDraft = "ssh"
	w.gitIdentity.signingKey.SetText("/home/alice/.ssh/draft.pub")
	w.startGitIdentityWrite(core.GitIdentityGpgSign, strPtr("true"), w.gitIdentity.state.ConfiguredGpgSign)
	waitGitIdentity(t, d, func() bool { return !w.gitIdentity.busy })

	if !w.gitIdentity.gpgSignBase {
		t.Fatal("gpgSignBase did not update after saving gpgSign")
	}
	if w.gitIdentity.gpgFormatDraft != "ssh" {
		t.Fatalf("gpgFormatDraft = %q, want unsaved draft \"ssh\" preserved", w.gitIdentity.gpgFormatDraft)
	}
	if got := w.gitIdentity.signingKey.Text(); got != "/home/alice/.ssh/draft.pub" {
		t.Fatalf("signingKey = %q, want unsaved draft preserved", got)
	}
}

func TestGitIdentityCardShowsUntrustedNoticeInSafeMode(t *testing.T) {
	src := &fakeGitIdentitySource{
		isRepo: true,
		err:    &core.Error{Code: core.CodeGitUntrustedWorkspace, Message: "untrusted"},
	}
	language := i18n.English
	w := newWindow(NewController(Options{
		Text:           func() *i18n.Messages { return i18n.For(language) },
		Language:       func() i18n.Language { return language },
		SystemLanguage: language,
		GitIdentity:    src,
	}), Values{Language: language.Code(), Theme: "dark"})
	w.sess.page = pageGit
	d := openWindow(t, w)
	waitGitIdentity(t, d, func() bool { return w.gitIdentity.ready && !w.gitIdentity.busy })

	if !w.gitIdentity.untrusted || w.gitIdentity.stale {
		t.Fatalf("expected untrusted=true stale=false, got untrusted=%v stale=%v", w.gitIdentity.untrusted, w.gitIdentity.stale)
	}
	want := i18n.Shared(language, "desktop.git.settings.identityUntrustedWorkspace")
	if w.gitIdentity.failure != want {
		t.Fatalf("failure = %q, want %q", w.gitIdentity.failure, want)
	}
}
