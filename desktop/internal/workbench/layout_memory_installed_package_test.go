package workbench

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/installedpackagetest"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

func TestLayoutMemoryLeavesInstalledPackageUnchanged(t *testing.T) {
	if !installedpackagetest.Run(t) {
		return
	}
	prefs, err := store.Open()
	if err != nil {
		t.Fatal(err)
	}
	installedpackagetest.Outside(t, prefs.Path(layoutMemoryFile))
	installedpackagetest.Outside(t, prefs.Path(layoutMemoryLockFile))

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	loadErr, saveErr := writeLayoutMemory(ctx, prefs, func(all *savedLayoutMemory) {
		all.Sizes = map[string]float32{layoutShellBottom: 333}
	}, nextLayoutMemorySeq(), "")
	if loadErr != nil || saveErr != nil {
		t.Fatalf("write layout memory: load %v, save %v", loadErr, saveErr)
	}
	if _, err := os.Stat(prefs.Path(layoutMemoryLockFile)); err != nil {
		t.Fatal(err)
	}
	var saved savedLayoutMemory
	if _, err := prefs.Load(layoutMemoryFile, &saved); err != nil {
		t.Fatal(err)
	}
	if got := saved.Sizes[layoutShellBottom]; got != 333 {
		t.Fatalf("saved bottom tool window height = %v, want 333", got)
	}
}
