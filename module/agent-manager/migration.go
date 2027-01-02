package main

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/credentials"
	"github.com/1lck/Lithe-IDEA/desktop/internal/filelock"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

// #3524: Desktop API-45 profiles -> Agent Manager 0.1. Remove the importer
// when direct upgrades from the last built-in AI release are no longer supported.
const (
	managerID       = "dev.lithe.agent-manager"
	importMarker    = ".desktop-ai-v1"
	managerSettings = "agent-settings.json"
	managerKeys     = "provider-keys.json"
	libraryDir      = "agent-library"
)

var errImport = errors.New("desktop AI import incomplete; retry on next start")

// Only these fields leave the old settings file. In particular no workspace,
// command history, inline-edit plugin identity or free-form instructions do.
type agentSettings struct {
	MCPSearch       bool   `json:"agentSessionsMcpSearch"`
	Alerts          string `json:"agentAlertsMode,omitempty"`
	IdleMinutes     string `json:"agentIdleMinutes,omitempty"`
	VersionCheckOff bool   `json:"agentVersionCheckOff,omitempty"`
	KeyStorage      string `json:"providerKeyStorage,omitempty"`
	// Place is where a new conversation opens and Permissions what it may do without asking.
	Place          string   `json:"agentConversationPlace,omitempty"`
	Permissions    string   `json:"agentStartPermissions,omitempty"`
	FavoriteModels []string `json:"agentFavoriteModels,omitempty"`
	LastAgent      string   `json:"agentLastAgent,omitempty"`
	Generation     struct {
		Provider string `json:"provider,omitempty"`
		Model    string `json:"model,omitempty"`
	} `json:"aiGeneration"`
}

// Custom plugin roots, including test and development installs, are isolated.
// Never use an arbitrary -state as a destination for the desktop's secrets.
func desktopSettings(state string) (*agentSettings, error) {
	plugins, err := pluginpkg.DefaultRoot()
	if err != nil {
		return nil, errImport
	}
	if state != pluginpkg.DataRoot(plugins, managerID) {
		return nil, nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return nil, errImport
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return migrateDesktop(ctx, base, plugins, state)
}

// Only the fixed error leaves this boundary. Filesystem and JSON errors can
// contain paths, account IDs, addresses or actual file contents.
func migrateDesktop(ctx context.Context, base, plugins, state string) (settings *agentSettings, err error) {
	defer func() {
		if err != nil {
			settings, err = nil, errImport
		}
	}()
	if state != pluginpkg.DataRoot(plugins, managerID) {
		return nil, errImportPath
	}
	dst, err := importRoot(filepath.Dir(filepath.Dir(plugins)), state, true)
	if err != nil {
		return nil, err
	}
	defer dst.Close()
	unlock, err := filelock.Acquire(ctx, filepath.Join(state, ".desktop-ai.lock"))
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, unlock()) }()
	marker, err := importRead(dst, importMarker, 16)
	if err != nil {
		return nil, err
	}
	current, err := readAgentSettings(dst, managerSettings)
	if err != nil {
		return nil, err
	}
	if marker != nil {
		if string(marker) != "1\n" || current == nil {
			return nil, errImport
		}
		return current, nil
	}
	src, err := importRoot(base, filepath.Join(base, store.Directory), false)
	if errors.Is(err, fs.ErrNotExist) {
		return current, nil
	}
	if err != nil {
		return nil, err
	}
	defer src.Close()
	old, err := readAgentSettings(src, "settings.json")
	if err != nil {
		return nil, err
	}
	library, err := importDirectory(src, libraryDir, false)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if library != nil {
		defer library.Close()
	}
	if library == nil && old == nil {
		return current, nil
	}
	if old == nil {
		old = &agentSettings{}
	}
	if current == nil {
		current = old
		// A settings-only upgrade must not switch an existing module key file
		// to a different backend, even if there is no old provider list.
		if current.KeyStorage == credentials.ProviderKeyStorageKeychain {
			keys, _, err := readKeyFile(dst, managerKeys)
			if err != nil || len(keys.Keys) != 0 {
				return nil, errImport
			}
		}
	}
	if library != nil {
		if err := importLibrary(ctx, library, dst, old, current); err != nil {
			return nil, err
		}
	}
	if current == old {
		if err := importJSON(dst, managerSettings, nil, current); err != nil {
			return nil, err
		}
	}
	return current, importWrite(dst, importMarker, nil, []byte("1\n"))
}

func readAgentSettings(root *os.Root, name string) (*agentSettings, error) {
	data, err := importRead(root, name, maxImportBytes)
	if err != nil || data == nil {
		return nil, err
	}
	var settings *agentSettings
	if json.Unmarshal(data, &settings) != nil || settings == nil {
		return nil, errImport
	}
	switch settings.KeyStorage {
	case "", credentials.ProviderKeyStorageFile, credentials.ProviderKeyStorageKeychain:
	default:
		return nil, errImport
	}
	if !strings.HasPrefix(settings.Generation.Provider, "global:") {
		settings.Generation.Model = ""
	}
	return settings, nil
}

func importJSON(root *os.Root, name string, before []byte, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return importWrite(root, name, before, data)
}
