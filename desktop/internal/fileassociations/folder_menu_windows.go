package fileassociations

import (
	"context"
	"errors"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// folderMenuKey is the current user's verb for a folder's empty space. Only an explicit choice
// in settings writes or removes it; reading the page never does. It lives outside the ProgIDs
// the Viva installer owns, and that uninstaller removes only its own keys, so uninstalling
// leaves it behind: the help text asks to turn it off first. Nothing is written to the
// installation folder. Decision: .agents/notes/implemented/feature/2026-11-23-system-file-associations.md
const folderMenuKey = `Software\Classes\Directory\Background\shell\app.lithe.viva.openProject`

func folderCommand(executable string) string {
	// The dot keeps a drive root’s trailing slash away from the closing quote.
	return `"` + executable + `" -- "%V\."`
}

func readFolderCommand() (command string, err error) {
	key, err := registry.OpenKey(registry.CURRENT_USER, folderMenuKey+`\command`, registry.QUERY_VALUE)
	if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) {
		// log-exempt: 预期的缺失：尚未启用菜单。
		return "", nil
	}
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, key.Close()) }()
	command, _, err = key.GetStringValue("")
	if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) {
		// log-exempt: 预期的缺失：未完成的注册可以重新启用。
		return "", nil
	}
	return command, err
}

func setFolderMenu(key, executable, label string, enabled bool) error {
	if enabled {
		for _, value := range []registryValue{
			{key, "", label},
			{key, "Icon", `"` + executable + `",0`},
			{key + `\command`, "", folderCommand(executable)},
		} {
			if err := writeRegistryValue(value); err != nil {
				// Take back what was written: a failure must not leave a verb without its command.
				return errors.Join(err, setFolderMenu(key, executable, label, false))
			}
		}
		return nil
	}
	for _, path := range []string{key + `\command`, key} {
		if err := registry.DeleteKey(registry.CURRENT_USER, path); err != nil && !errors.Is(err, windows.ERROR_FILE_NOT_FOUND) {
			return err
		}
	}
	return nil
}

func (m *Manager) SetFolderMenu(ctx context.Context, baseline State, enabled bool, label string) (State, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	current, err := readNative(ctx, baseline.Formats)
	if err != nil {
		return State{}, err
	}
	if !current.Available {
		return current, ErrNotPackaged
	}
	if current.native.folderCommand != baseline.native.folderCommand {
		return current, ErrConflict
	}
	if err := ctx.Err(); err != nil {
		return current, err
	}
	err = setFolderMenu(folderMenuKey, current.native.executable, label, enabled)
	associationChanged.Call(0x08000000, 0, 0, 0)
	readCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	after, readErr := readNative(readCtx, baseline.Formats)
	if readErr != nil {
		return current, errors.Join(err, readErr)
	}
	return after, err
}
