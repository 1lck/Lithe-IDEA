package pluginstate

import (
	"fmt"
	"sync"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

// ExecutionFileName is the preference file holding, for each plugin the user chose one for, the
// mode its native code runs in. A plugin that is not in it follows the automatic choice.
const ExecutionFileName = "plugin-native-execution.json"

type executionFile struct {
	SchemaVersion int                                 `json:"schemaVersion"`
	Plugins       map[string]core.NativeExecutionMode `json:"plugins"`
}

// Every window has its own plugin service over the same file.
var executionWrites sync.Mutex

// Executions reads the modes the user chose. A file that cannot be read is an error, because a
// plugin the user isolated must not run in process for it.
func Executions(preferences *store.Store) (map[string]core.NativeExecutionMode, error) {
	var contents executionFile
	_, err := preferences.Load(ExecutionFileName, &contents)
	if err == nil {
		err = preferences.Unread(ExecutionFileName)
	}
	if err != nil {
		return nil, fmt.Errorf("read plugin run modes: %w", err)
	}
	return contents.Plugins, nil
}

// SetExecution records the mode for a plugin; the automatic choice drops its record. Choosing
// again is the way out of a file that cannot be read, which the save keeps aside.
func SetExecution(preferences *store.Store, id string, mode core.NativeExecutionMode) error {
	if err := checkID(id); err != nil {
		return err
	}
	executionWrites.Lock()
	defer executionWrites.Unlock()
	var contents executionFile
	if _, err := preferences.Load(ExecutionFileName, &contents); err != nil {
		contents = executionFile{}
	}
	if mode == core.NativeExecutionAuto {
		mode = ""
	}
	if contents.Plugins[id] == mode {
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
