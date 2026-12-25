package pluginstate

import (
	"cmp"
	"fmt"
	"slices"
	"sync"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

// CrashesFileName is the preference file holding, for each plugin, when its native code crashed
// Lithe. Core decides from it whether the plugin may still run in Lithe's own process.
const CrashesFileName = "plugin-native-crashes.json"

// crashesKept bounds the crashes kept for one plugin. The newest stay.
const crashesKept = 8

type crashesFile struct {
	SchemaVersion int                           `json:"schemaVersion"`
	Plugins       map[string][]core.NativeCrash `json:"plugins"`
}

var crashesWrites sync.Mutex

// Crashes reads the recorded crashes by plugin.
func Crashes(preferences *store.Store) (map[string][]core.NativeCrash, error) {
	var contents crashesFile
	_, err := preferences.Load(CrashesFileName, &contents)
	if err == nil {
		err = preferences.Unread(CrashesFileName)
	}
	if err != nil {
		return nil, fmt.Errorf("read plugin crashes: %w", err)
	}
	return contents.Plugins, nil
}

// RecordCrash adds a crash of Lithe in the plugin's native code. A file that cannot be read is
// kept aside and the count begins anew.
func RecordCrash(preferences *store.Store, id string, crash core.NativeCrash) error {
	return changeCrashes(preferences, id, func(crashes []core.NativeCrash) []core.NativeCrash {
		crashes = append(crashes, crash)
		slices.SortStableFunc(crashes, func(a, b core.NativeCrash) int { return cmp.Compare(a.AtMS, b.AtMS) })
		return crashes[max(0, len(crashes)-crashesKept):]
	})
}

// ForgetCrashes drops the crashes of a plugin, so that it may run in Lithe's process again.
func ForgetCrashes(preferences *store.Store, id string) error {
	return changeCrashes(preferences, id, func([]core.NativeCrash) []core.NativeCrash { return nil })
}

func changeCrashes(preferences *store.Store, id string, change func([]core.NativeCrash) []core.NativeCrash) error {
	if err := checkID(id); err != nil {
		return err
	}
	crashesWrites.Lock()
	defer crashesWrites.Unlock()
	var contents crashesFile
	if _, err := preferences.Load(CrashesFileName, &contents); err != nil {
		contents = crashesFile{}
	}
	before := contents.Plugins[id]
	after := change(slices.Clone(before))
	if len(before) == 0 && len(after) == 0 {
		return nil
	}
	if contents.Plugins == nil {
		contents.Plugins = make(map[string][]core.NativeCrash, 1)
	}
	if contents.Plugins[id] = after; len(after) == 0 {
		delete(contents.Plugins, id)
	}
	contents.SchemaVersion = 1
	if err := preferences.Save(CrashesFileName, contents); err != nil {
		return fmt.Errorf("write plugin crashes: %w", err)
	}
	return nil
}
