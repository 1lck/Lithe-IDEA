package cli

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/sandboxprofile"
)

// A preview registers no CLI: the launcher it would publish lives in the profile the next fresh
// start deletes, so publishing it would only leave the machine's own shell naming a directory
// that no longer holds anything. Neither the read nor the write may reach the native source.
func TestPreviewPublishesNothing(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	root := t.TempDir()
	t.Setenv(sandboxprofile.EnvironmentVariable, filepath.Join(root, "home"))
	touched := false
	m := &Manager{
		Kernel:     core.NewClient(),
		Directory:  filepath.Join(root, "profile", "cli", "bin"),
		Executable: filepath.Join(root, "Lithe.app", "Contents", "MacOS", "lithe"),
		source: func(context.Context) (nativeSource, error) {
			touched = true
			return nativeSource{}, errors.New("a preview read the native shell configuration")
		},
	}
	if _, err := m.Read(ctx); !errors.Is(err, ErrPreview) {
		t.Fatalf("read in a preview: %v", err)
	}
	if _, err := m.Apply(ctx, State{Shell: "zsh", Launcher: filepath.Join(m.Directory, launcherName)}, true); !errors.Is(err, ErrPreview) {
		t.Fatalf("install in a preview: %v", err)
	}
	if touched {
		t.Fatal("a preview reached the native shell configuration")
	}
	if _, err := os.Stat(m.Directory); !os.IsNotExist(err) {
		t.Fatalf("a preview created a launcher directory: %v", err)
	}
}
