package buildconfig

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/installedpackage"
	"github.com/1lck/Lithe-IDEA/desktop/internal/installedpackagetest"
)

func fileURI(path string) string {
	slash := filepath.ToSlash(path)
	if runtime.GOOS == "windows" && len(slash) >= 2 && slash[1] == ':' {
		slash = "/" + slash
	}
	return (&url.URL{Scheme: "file", Path: slash}).String()
}

func sha256Revision(data []byte) string {
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func TestFileURIPathAndRejection(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "my settings.xml")
	got, err := FileURIPath(fileURI(target))
	if err != nil {
		t.Fatalf("FileURIPath valid = %v", err)
	}
	if got != filepath.Clean(target) {
		t.Fatalf("FileURIPath = %q, want %q", got, filepath.Clean(target))
	}
	for _, invalid := range []string{
		"",
		"http://example.com/settings.xml",
		"file://example.com/settings.xml",
		"file:///settings.xml?a=1",
		"file:///settings.xml#frag",
		"file://user@/settings.xml",
		"relative/path.xml",
	} {
		if _, err := FileURIPath(invalid); !errors.Is(err, ErrUnreadable) {
			t.Fatalf("FileURIPath(%q) = %v, want ErrUnreadable", invalid, err)
		}
	}
}

func TestAllowSourcePathRejectsProtectedAndSymlinkTargets(t *testing.T) {
	root := t.TempDir()
	protected := filepath.Join(root, "protected")
	if err := os.MkdirAll(protected, 0o700); err != nil {
		t.Fatal(err)
	}
	inside := filepath.Join(protected, "config.xml")
	if _, err := AllowSourcePath(inside, []string{protected}); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("inside protected root = %v, want ErrReadOnly", err)
	}

	link := filepath.Join(root, "link-dir")
	if err := os.Symlink(protected, link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	throughLink := filepath.Join(link, "missing", "config.xml")
	if _, err := AllowSourcePath(throughLink, []string{protected}); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("symlink into protected root = %v, want ErrReadOnly", err)
	}
}

func TestCapturePrepareCompleteCommitRoundTrip(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	stateDir := filepath.Join(root, "state")
	protectedDir := filepath.Join(root, "plugins")
	sourcePath := filepath.Join(root, "settings.xml")
	original := []byte("<settings>\n  <secret>keep-me</secret>\n  <offline>false</offline>\n</settings>\n")
	if err := os.WriteFile(sourcePath, original, 0o640); err != nil {
		t.Fatal(err)
	}
	origRev := sha256Revision(original)
	snap := core.BuildConfigurationSnapshot{
		Format:  core.BuildConfigurationFormat,
		Version: core.BuildConfigurationVersion,
		Sources: []core.BuildConfigurationSource{{
			ID:       "user",
			Scope:    core.BuildConfigurationScopeUser,
			URI:      fileURI(sourcePath),
			Revision: origRev,
			Writable: true,
			Fields: []core.BuildConfigurationField{{
				ID:              "offline",
				Kind:            core.BuildConfigurationFieldBoolean,
				Value:           json.RawMessage("false"),
				EffectiveValue:  json.RawMessage("false"),
				EffectiveSource: "user",
			}},
		}},
	}
	captured, err := CaptureSnapshot(ctx, snap, []string{protectedDir})
	if err != nil {
		t.Fatal(err)
	}
	if !captured.Sources[0].Editable {
		t.Fatal("expected editable source")
	}

	// No-op edit skips staging.
	noOp, err := Prepare(ctx, captured, core.BuildConfigurationEdits{
		SourceID: "user",
		Revision: origRev,
		Values:   map[string]json.RawMessage{"offline": json.RawMessage("false")},
	}, stateDir, []string{protectedDir})
	if err != nil || noOp != nil {
		t.Fatalf("no-op Prepare = %v, %v, want nil, nil", noOp, err)
	}

	// Real edit creates private staging file inside canonical stateDir/outputs.
	edits := core.BuildConfigurationEdits{
		SourceID: "user",
		Revision: origRev,
		Values:   map[string]json.RawMessage{"offline": json.RawMessage("true")},
	}
	staging, err := Prepare(ctx, captured, edits, stateDir, []string{protectedDir})
	if err != nil {
		t.Fatal(err)
	}
	defer Discard(staging)
	if _, err := os.Stat(staging.OutputFile); err != nil {
		t.Fatalf("staging file missing: %v", err)
	}

	updatedBytes := []byte("<settings>\n  <secret>keep-me</secret>\n  <offline>true</offline>\n</settings>\n")
	if err := os.WriteFile(staging.OutputFile, updatedBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	newRev := sha256Revision(updatedBytes)
	write, err := Complete(ctx, staging, core.BuildConfigurationEdit{
		SourceID: "user",
		Revision: newRev,
		Changed:  true,
	})
	if err != nil {
		t.Fatal(err)
	}
	committed, err := Commit(ctx, write, nil)
	if err != nil || !committed {
		t.Fatalf("Commit = %v, %v, want true, nil", committed, err)
	}
	after, err := os.ReadFile(sourcePath)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(updatedBytes) {
		t.Fatalf("saved bytes = %q, want %q", after, updatedBytes)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(sourcePath)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o640 {
			t.Fatalf("mode = %o, want 0640", info.Mode().Perm())
		}
	}
	Discard(staging)
	if _, err := os.Stat(staging.OutputFile); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("staging file still present after Discard: %v", err)
	}
}

func TestMissingSourceDoesNotCreateParentUntilCommit(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	stateDir := filepath.Join(root, "state")
	missingDir := filepath.Join(root, "nested", "dir")
	missingFile := filepath.Join(missingDir, "settings.xml")
	snap := core.BuildConfigurationSnapshot{
		Format:  core.BuildConfigurationFormat,
		Version: core.BuildConfigurationVersion,
		Sources: []core.BuildConfigurationSource{{
			ID:       "workspace",
			Scope:    core.BuildConfigurationScopeWorkspace,
			URI:      fileURI(missingFile),
			Revision: core.BuildConfigurationRevisionMissing,
			Writable: true,
			Fields: []core.BuildConfigurationField{{
				ID:              "offline",
				Kind:            core.BuildConfigurationFieldBoolean,
				Value:           json.RawMessage("null"),
				EffectiveValue:  json.RawMessage("false"),
				EffectiveSource: "default",
			}},
		}},
	}
	captured, err := CaptureSnapshot(ctx, snap, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(missingDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("CaptureSnapshot created parent dir: %v", err)
	}
	staging, err := Prepare(ctx, captured, core.BuildConfigurationEdits{
		SourceID: "workspace",
		Revision: core.BuildConfigurationRevisionMissing,
		Values:   map[string]json.RawMessage{"offline": json.RawMessage("true")},
	}, stateDir, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer Discard(staging)
	if _, err := os.Stat(missingDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Prepare created parent dir: %v", err)
	}
	content := []byte("offline=true\n")
	if err := os.WriteFile(staging.OutputFile, content, 0o600); err != nil {
		t.Fatal(err)
	}
	write, err := Complete(ctx, staging, core.BuildConfigurationEdit{
		SourceID: "workspace",
		Revision: sha256Revision(content),
		Changed:  true,
	})
	if err != nil {
		t.Fatal(err)
	}
	committed, err := Commit(ctx, write, nil)
	if err != nil || !committed {
		t.Fatalf("Commit = %v, %v", committed, err)
	}
	after, err := os.ReadFile(missingFile)
	if err != nil || string(after) != string(content) {
		t.Fatalf("created file = %q, %v", after, err)
	}
}

func TestConflictAndSymlinkAliasing(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	stateDir := filepath.Join(root, "state")
	sourcePath := filepath.Join(root, "settings.xml")
	original := []byte("a=1\n")
	if err := os.WriteFile(sourcePath, original, 0o600); err != nil {
		t.Fatal(err)
	}
	linkPath := filepath.Join(root, "alias.xml")
	if err := os.Symlink(sourcePath, linkPath); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}

	aliasedSnap := core.BuildConfigurationSnapshot{
		Format:  core.BuildConfigurationFormat,
		Version: core.BuildConfigurationVersion,
		Sources: []core.BuildConfigurationSource{
			{ID: "user", Scope: core.BuildConfigurationScopeUser, URI: fileURI(sourcePath), Revision: sha256Revision(original), Writable: true},
			{ID: "workspace", Scope: core.BuildConfigurationScopeWorkspace, URI: fileURI(linkPath), Revision: sha256Revision(original), Writable: false},
		},
	}
	aliased, err := CaptureSnapshot(ctx, aliasedSnap, nil)
	if err != nil {
		t.Fatal(err)
	}
	if aliased.Sources[0].Editable || aliased.Sources[1].Editable {
		t.Fatalf("expected symlink-aliased writable source to be read-only: %+v", aliased.Sources)
	}

	snap := core.BuildConfigurationSnapshot{
		Format:  core.BuildConfigurationFormat,
		Version: core.BuildConfigurationVersion,
		Sources: []core.BuildConfigurationSource{{
			ID:       "user",
			Scope:    core.BuildConfigurationScopeUser,
			URI:      fileURI(sourcePath),
			Revision: sha256Revision(original),
			Writable: true,
			Fields: []core.BuildConfigurationField{{
				ID: "flag", Kind: core.BuildConfigurationFieldBoolean,
				Value: json.RawMessage("false"), EffectiveValue: json.RawMessage("false"), EffectiveSource: "user",
			}},
		}},
	}
	captured, err := CaptureSnapshot(ctx, snap, nil)
	if err != nil {
		t.Fatal(err)
	}
	staging, err := Prepare(ctx, captured, core.BuildConfigurationEdits{
		SourceID: "user", Revision: sha256Revision(original),
		Values: map[string]json.RawMessage{"flag": json.RawMessage("true")},
	}, stateDir, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer Discard(staging)
	staged := []byte("a=2\n")
	if err := os.WriteFile(staging.OutputFile, staged, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Complete(ctx, staging, core.BuildConfigurationEdit{
		SourceID: "user", Revision: sha256Revision([]byte("wrong")), Changed: true,
	}); !errors.Is(err, ErrConflict) {
		t.Fatalf("Complete digest mismatch = %v, want ErrConflict", err)
	}
	write, err := Complete(ctx, staging, core.BuildConfigurationEdit{
		SourceID: "user", Revision: sha256Revision(staged), Changed: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	// External modification before Commit fails with ErrConflict and preserves external bytes.
	external := []byte("a=external\n")
	if err := os.WriteFile(sourcePath, external, 0o600); err != nil {
		t.Fatal(err)
	}
	if committed, err := Commit(ctx, write, nil); committed || !errors.Is(err, ErrConflict) {
		t.Fatalf("Commit after external change = %v, %v, want false, ErrConflict", committed, err)
	}
	after, err := os.ReadFile(sourcePath)
	if err != nil || string(after) != string(external) {
		t.Fatalf("external bytes lost: %q, %v", after, err)
	}
}

func TestBuildNativeConfigurationLeavesInstalledPackageUnchanged(t *testing.T) {
	installedpackagetest.Run(t)
	ctx := context.Background()
	pkgRoot, err := installedpackage.Root()
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	stateDir := filepath.Join(root, "state")
	insidePkg := filepath.Join(pkgRoot, "settings.xml")
	userFile := filepath.Join(root, "settings.xml")
	original := []byte("k=v\n")
	if err := os.WriteFile(userFile, original, 0o600); err != nil {
		t.Fatal(err)
	}
	snap := core.BuildConfigurationSnapshot{
		Format:  core.BuildConfigurationFormat,
		Version: core.BuildConfigurationVersion,
		Sources: []core.BuildConfigurationSource{
			{
				ID:       "pkg",
				Scope:    core.BuildConfigurationScopeUser,
				URI:      fileURI(insidePkg),
				Revision: core.BuildConfigurationRevisionMissing,
				Writable: true,
			},
			{
				ID:       "user",
				Scope:    core.BuildConfigurationScopeUser,
				URI:      fileURI(userFile),
				Revision: sha256Revision(original),
				Writable: true,
				Fields: []core.BuildConfigurationField{{
					ID: "mode", Kind: core.BuildConfigurationFieldText,
					Value: json.RawMessage(`"a"`), EffectiveValue: json.RawMessage(`"a"`), EffectiveSource: "user",
				}},
			},
		},
	}
	captured, err := CaptureSnapshot(ctx, snap, []string{pkgRoot})
	if err != nil {
		t.Fatal(err)
	}
	if captured.Sources[0].Editable {
		t.Fatal("source inside installed package must not be editable")
	}
	if !captured.Sources[1].Editable {
		t.Fatal("user source outside installed package must be editable")
	}
	staging, err := Prepare(ctx, captured, core.BuildConfigurationEdits{
		SourceID: "user", Revision: sha256Revision(original),
		Values: map[string]json.RawMessage{"mode": json.RawMessage(`"b"`)},
	}, stateDir, []string{pkgRoot})
	if err != nil {
		t.Fatal(err)
	}
	defer Discard(staging)
	next := []byte("k=b\n")
	if err := os.WriteFile(staging.OutputFile, next, 0o600); err != nil {
		t.Fatal(err)
	}
	write, err := Complete(ctx, staging, core.BuildConfigurationEdit{
		SourceID: "user", Revision: sha256Revision(next), Changed: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if committed, err := Commit(ctx, write, nil); !committed || err != nil {
		t.Fatalf("Commit = %v, %v", committed, err)
	}
}

func TestBrokenSymlinkAndOutputsSymlinkEscapeFailClosed(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	outside := t.TempDir()

	// Broken file symlink must fail closed in CanonicalPath and downgrade to read-only in CaptureSnapshot.
	brokenFile := filepath.Join(root, "broken.properties")
	if err := os.Symlink(filepath.Join(outside, "nonexistent", "target.properties"), brokenFile); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, err := CanonicalPath(brokenFile); !errors.Is(err, ErrUnreadable) {
		t.Fatalf("CanonicalPath(broken file symlink) = %v, want ErrUnreadable", err)
	}
	brokenDir := filepath.Join(root, "broken-dir")
	if err := os.Symlink(filepath.Join(outside, "missing-dir"), brokenDir); err != nil {
		t.Fatal(err)
	}
	if _, err := CanonicalPath(filepath.Join(brokenDir, "settings.properties")); !errors.Is(err, ErrUnreadable) {
		t.Fatalf("CanonicalPath(child of broken dir symlink) = %v, want ErrUnreadable", err)
	}
	capturedBroken, err := CaptureSnapshot(ctx, core.BuildConfigurationSnapshot{
		Format:  core.BuildConfigurationFormat,
		Version: core.BuildConfigurationVersion,
		Sources: []core.BuildConfigurationSource{{
			ID:       "workspace",
			Scope:    core.BuildConfigurationScopeWorkspace,
			URI:      fileURI(brokenFile),
			Revision: core.BuildConfigurationRevisionMissing,
			Writable: true,
		}},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if capturedBroken.Sources[0].Editable || len(capturedBroken.Warnings) == 0 {
		t.Fatalf("broken symlink source must be non-editable with warning: %+v", capturedBroken)
	}

	// stateDir/outputs symlink escaping stateDir must be refused by Prepare.
	sourcePath := filepath.Join(root, "settings.properties")
	original := []byte("offline=false\n")
	if err := os.WriteFile(sourcePath, original, 0o600); err != nil {
		t.Fatal(err)
	}
	stateDir := filepath.Join(root, "state")
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(stateDir, "outputs")); err != nil {
		t.Fatal(err)
	}
	captured, err := CaptureSnapshot(ctx, core.BuildConfigurationSnapshot{
		Format:  core.BuildConfigurationFormat,
		Version: core.BuildConfigurationVersion,
		Sources: []core.BuildConfigurationSource{{
			ID:       "workspace",
			Scope:    core.BuildConfigurationScopeWorkspace,
			URI:      fileURI(sourcePath),
			Revision: sha256Revision(original),
			Writable: true,
			Fields: []core.BuildConfigurationField{{
				ID: "offline", Kind: core.BuildConfigurationFieldBoolean,
				Value: json.RawMessage("false"), EffectiveValue: json.RawMessage("false"), EffectiveSource: "workspace",
			}},
		}},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Prepare(ctx, captured, core.BuildConfigurationEdits{
		SourceID: "workspace",
		Revision: sha256Revision(original),
		Values:   map[string]json.RawMessage{"offline": json.RawMessage("true")},
	}, stateDir, nil); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("Prepare with symlinked outputs dir = %v, want ErrReadOnly", err)
	}
}
