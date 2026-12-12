package fileassociations

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

func TestFolderMenuRegistration(t *testing.T) {
	// Use a unique private test key. The user's Explorer menu is never touched.
	id, err := windows.GenerateGUID()
	if err != nil {
		t.Fatal(err)
	}
	key := `Software\LitheTest-` + id.String()
	exe := `C:\Program Files\Lithe\lithe.exe`
	t.Cleanup(func() {
		if err := setFolderMenu(key, exe, "", false); err != nil {
			t.Error(err)
		}
	})
	for range 2 {
		if err := setFolderMenu(key, exe, "Project", true); err != nil {
			t.Fatal(err)
		}
	}
	commandKey, err := registry.OpenKey(registry.CURRENT_USER, key+`\command`, registry.QUERY_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	command, _, readErr := commandKey.GetStringValue("")
	if err := errors.Join(readErr, commandKey.Close()); err != nil {
		t.Fatal(err)
	}
	for _, folder := range []string{`C:\`, `C:\a b\工程 & 100%`, `\\server\shared folder\`} {
		args, err := windows.DecomposeCommandLine(strings.ReplaceAll(command, "%V", folder))
		if err != nil || len(args) != 3 || args[0] != exe || args[1] != "--" || filepath.Clean(args[2]) != filepath.Clean(folder) {
			t.Fatalf("%q: got %q, %v", folder, args, err)
		}
	}
	for range 2 {
		if err := setFolderMenu(key, exe, "", false); err != nil {
			t.Fatal(err)
		}
	}
	if _, exists, _, err := readRegistryValue(key, ""); exists || err != nil {
		t.Fatalf("removed verb exists=%v, err=%v", exists, err)
	}
}
