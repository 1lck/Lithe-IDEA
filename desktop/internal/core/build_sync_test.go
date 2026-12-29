package core

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

func TestBuildSyncFingerprintFollowsWatchFilesProjectsOptionsAndErrors(t *testing.T) {
	manifest, err := os.ReadFile(contractfixture.Path("fixtures/build-systems/build-static-file.plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	client, ctx := NewClient(), testContext(t)
	workspace := t.TempDir()
	write := func(rel, content string) {
		t.Helper()
		target := filepath.Join(workspace, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("Cargo.toml", "[package]\nname = \"app\"\n")
	write("src/main.rs", "fn main() {}\n")

	call := func(root string, projects []string, options map[string]json.RawMessage) BuildSyncFingerprint {
		t.Helper()
		got, err := client.BuildSyncFingerprint(ctx, manifest, "cargo", BuildSyncFingerprintRequest{
			WorkspaceRoot: workspace,
			Root:          root,
			Projects:      projects,
			Options:       options,
		})
		if err != nil {
			t.Fatalf("BuildSyncFingerprint failed: %v", err)
		}
		return got
	}

	first := call(".", []string{"."}, nil)
	if first.Fingerprint == "" {
		t.Fatal("expected non-empty fingerprint")
	}
	wantWatch := []string{"Cargo.lock", "Cargo.toml"}
	if !reflect.DeepEqual(first.Watch, wantWatch) {
		t.Fatalf("watch = %v, want %v", first.Watch, wantWatch)
	}
	if again := call(".", []string{"."}, nil); !reflect.DeepEqual(again, first) {
		t.Fatalf("repeat fingerprint = %+v, want %+v", again, first)
	}

	// Unwatched source files do not change the digest.
	write("src/main.rs", "fn main() { println!(); }\n")
	if got := call(".", []string{"."}, nil); got.Fingerprint != first.Fingerprint {
		t.Fatalf("unwatched edit changed fingerprint: %q -> %q", first.Fingerprint, got.Fingerprint)
	}

	// Creating, editing, and deleting a declared absent sync.watch file each change the digest.
	lockPath := filepath.Join(workspace, "Cargo.lock")
	write("Cargo.lock", "version = 3\n")
	created := call(".", []string{"."}, nil)
	if created.Fingerprint == first.Fingerprint {
		t.Fatal("creating Cargo.lock did not change fingerprint")
	}
	write("Cargo.lock", "version = 4\n")
	edited := call(".", []string{"."}, nil)
	if edited.Fingerprint == created.Fingerprint {
		t.Fatal("editing Cargo.lock did not change fingerprint")
	}
	if err := os.Remove(lockPath); err != nil {
		t.Fatal(err)
	}
	if deleted := call(".", []string{"."}, nil); deleted.Fingerprint != first.Fingerprint {
		t.Fatalf("deleting Cargo.lock fingerprint = %q, want initial %q", deleted.Fingerprint, first.Fingerprint)
	}

	// Resolved options participate in the digest.
	withOption := call(".", []string{"."}, map[string]json.RawMessage{
		"release": json.RawMessage("true"),
	})
	if withOption.Fingerprint == first.Fingerprint {
		t.Fatal("changing options did not change fingerprint")
	}

	// Subprojects extend watch paths, and projects outside root are ignored.
	withSub := call(".", []string{".", "sub"}, nil)
	wantSubWatch := []string{"Cargo.lock", "Cargo.toml", "sub/Cargo.lock", "sub/Cargo.toml"}
	if !reflect.DeepEqual(withSub.Watch, wantSubWatch) {
		t.Fatalf("subproject watch = %v, want %v", withSub.Watch, wantSubWatch)
	}
	write("sub/Cargo.lock", "version = 3\n")
	withSubChanged := call(".", []string{".", "sub"}, nil)
	if withSubChanged.Fingerprint == withSub.Fingerprint {
		t.Fatal("editing sub/Cargo.lock did not change fingerprint")
	}
	write("nested/Cargo.toml", "[package]\nname = \"nested\"\n")
	write("other/Cargo.lock", "version = 1\n")
	nestedWatch := call("nested", []string{"nested", "other"}, nil)
	wantNestedWatch := []string{"nested/Cargo.lock", "nested/Cargo.toml"}
	if !reflect.DeepEqual(nestedWatch.Watch, wantNestedWatch) {
		t.Fatalf("nested watch = %v, want %v (must ignore projects outside root)", nestedWatch.Watch, wantNestedWatch)
	}

	// Symlinks escaping the workspace are treated as absent by Core.
	outside := filepath.Join(t.TempDir(), "secret.lock")
	if err := os.WriteFile(outside, []byte("secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, lockPath); err == nil {
		if escaped := call(".", []string{"."}, nil); escaped.Fingerprint != first.Fingerprint {
			t.Fatalf("escaping symlink fingerprint = %q, want absent baseline %q", escaped.Fingerprint, first.Fingerprint)
		}
		if err := os.Remove(lockPath); err != nil {
			t.Fatal(err)
		}
	}

	// Rejected/error boundaries.
	var rejection *MarketplaceRejection
	_, err = client.BuildSyncFingerprint(ctx, manifest, "missing-system", BuildSyncFingerprintRequest{
		WorkspaceRoot: workspace,
		Root:          ".",
	})
	if !errors.As(err, &rejection) {
		t.Fatalf("unknown buildSystemID error = %T (%v), want *MarketplaceRejection", err, err)
	}
	if _, err := client.BuildSyncFingerprint(ctx, manifest, "cargo", BuildSyncFingerprintRequest{
		WorkspaceRoot: workspace,
		Root:          "../outside",
	}); err == nil {
		t.Fatal("expected error for escaping root")
	}
	if _, err := client.BuildSyncFingerprint(ctx, manifest, "cargo", BuildSyncFingerprintRequest{
		WorkspaceRoot: "relative/workspace",
		Root:          ".",
	}); !errors.As(err, &rejection) || rejection.Code != "plugin.build.invalidSelection" {
		t.Fatalf("relative workspaceRoot error = %T (%v), want plugin.build.invalidSelection rejection", err, err)
	}
	missingRoot := call(
		".",
		nil,
		nil,
	)
	if missing, err := client.BuildSyncFingerprint(ctx, manifest, "cargo", BuildSyncFingerprintRequest{
		WorkspaceRoot: filepath.Join(t.TempDir(), "does-not-exist"),
		Root:          ".",
	}); err != nil {
		t.Fatalf("missing absolute workspaceRoot failed unexpectedly: %v", err)
	} else if missing.Fingerprint == missingRoot.Fingerprint {
		t.Fatalf("missing workspaceRoot fingerprint matched workspace with Cargo.toml: %q", missing.Fingerprint)
	}
}
