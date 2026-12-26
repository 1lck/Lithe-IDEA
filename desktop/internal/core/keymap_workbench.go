package core

import (
	"context"
	"runtime"
)

// KeymapPlatform is the native target in Core's keymap vocabulary.
func KeymapPlatform() string {
	if runtime.GOOS == "darwin" {
		return "macos"
	}
	return runtime.GOOS
}

// KeymapDebugState is the current session observed by the native workbench.
type KeymapDebugState struct {
	Active        bool   `json:"active"`
	State         string `json:"state"`
	ThreadResumed bool   `json:"threadResumed"`
}

// WorkbenchKeymap contains portable defaults, IDEA identities and enabled debug controls.
type WorkbenchKeymap struct {
	Defaults            map[string][]string `json:"defaults"`
	IDEAActions         map[string]string   `json:"ideaActions"`
	EnabledDebugActions []string            `json:"enabledDebugActions"`
}

// WorkbenchKeymap queries the linked Core's static catalog and debug action policy.
func (c *Client) WorkbenchKeymap(ctx context.Context, platform string, debug KeymapDebugState) (WorkbenchKeymap, error) {
	var result WorkbenchKeymap
	err := c.Execute(ctx, "keymap.workbenchActions", struct {
		Platform string           `json:"platform"`
		Debug    KeymapDebugState `json:"debug"`
	}{platform, debug}, &result)
	return result, err
}
