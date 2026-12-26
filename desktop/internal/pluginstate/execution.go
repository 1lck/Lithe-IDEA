package pluginstate

import (
	"fmt"
	"sync"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

// ExecutionFileName is the preference file holding the global default run mode and, for each
// plugin the user chose one for, the mode its native code runs in. A plugin that is not in it
// follows the global default (or automatic when the default is automatic).
const ExecutionFileName = "plugin-native-execution.json"

type executionFile struct {
	SchemaVersion int                                 `json:"schemaVersion"`
	Default       core.NativeExecutionMode            `json:"default,omitempty"`
	Plugins       map[string]core.NativeExecutionMode `json:"plugins"`
}

// Every window has its own plugin service over the same file.
var executionWrites sync.Mutex

// ExecutionChoices reads the global default mode and per-plugin modes the user chose. A file
// that cannot be read is an error, because a plugin the user isolated must not run in process
// for it.
func ExecutionChoices(preferences *store.Store) (core.NativeExecutionMode, map[string]core.NativeExecutionMode, error) {
	var contents executionFile
	_, err := preferences.Load(ExecutionFileName, &contents)
	if err == nil {
		err = preferences.Unread(ExecutionFileName)
	}
	if err != nil {
		return "", nil, fmt.Errorf("read plugin run modes: %w", err)
	}
	return contents.Default, contents.Plugins, nil
}

// Executions reads the per-plugin modes the user chose. A file that cannot be read is an error,
// because a plugin the user isolated must not run in process for it.
func Executions(preferences *store.Store) (map[string]core.NativeExecutionMode, error) {
	_, plugins, err := ExecutionChoices(preferences)
	return plugins, err
}

// DefaultExecution reads the global default mode the user chose; empty means automatic.
func DefaultExecution(preferences *store.Store) (core.NativeExecutionMode, error) {
	mode, _, err := ExecutionChoices(preferences)
	return mode, err
}

// SetDefaultExecution records the global default mode for plugins without a per-plugin choice;
// the automatic choice clears the stored default. Choosing again recovers from an unreadable
// file, which the save keeps aside.
func SetDefaultExecution(preferences *store.Store, mode core.NativeExecutionMode) error {
	switch mode {
	case "", core.NativeExecutionAuto:
		mode = ""
	case core.NativeExecutionInProcess, core.NativeExecutionIsolated:
	default:
		return fmt.Errorf("invalid default plugin run mode %q", mode)
	}
	executionWrites.Lock()
	defer executionWrites.Unlock()
	var contents executionFile
	if _, err := preferences.Load(ExecutionFileName, &contents); err != nil {
		// Save must still run for Automatic: it moves the damaged file aside.
		contents = executionFile{}
	} else if contents.Default == mode {
		return nil
	}
	contents.Default = mode
	contents.SchemaVersion = 1
	if err := preferences.Save(ExecutionFileName, contents); err != nil {
		return fmt.Errorf("write plugin run modes: %w", err)
	}
	return nil
}

// SetExecution records the mode for a plugin; the automatic choice drops its record. Choosing
// again is the way out of a file that cannot be read, which the save keeps aside.
func SetExecution(preferences *store.Store, id string, mode core.NativeExecutionMode) error {
	if err := checkID(id); err != nil {
		return err
	}
	executionWrites.Lock()
	defer executionWrites.Unlock()
	if mode == core.NativeExecutionAuto {
		mode = ""
	}
	var contents executionFile
	if _, err := preferences.Load(ExecutionFileName, &contents); err != nil {
		// Save must still run for Automatic: it moves the damaged file aside.
		contents = executionFile{}
	} else if contents.Plugins[id] == mode {
		return nil
	}
	if contents.Plugins == nil {
		contents.Plugins = make(map[string]core.NativeExecutionMode, 1)
	}
	if contents.Plugins[id] = mode; mode == "" {
		delete(contents.Plugins, id)
	}
	contents.SchemaVersion = 1
	if err := preferences.Save(ExecutionFileName, contents); err != nil {
		return fmt.Errorf("write plugin run modes: %w", err)
	}
	return nil
}
