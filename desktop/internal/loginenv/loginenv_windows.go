//go:build windows

package loginenv

import (
	"context"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
)

// refreshTimeout is unused on Windows; it keeps the shared code platform-neutral.
const refreshTimeout = time.Second

// Activate does nothing on Windows: a GUI program inherits the user's whole environment from the
// registry there.
func Activate() func() error {
	return ActivateWithLogger(nil)
}

// ActivateWithLogger does nothing on Windows: a GUI program inherits the user's whole
// environment from the registry there.
func ActivateWithLogger(coreapi.LogEmitter) func() error {
	mu.Lock()
	activated = true
	mu.Unlock()
	return nil
}

// captureLoginEnvironment reports no login shell on Windows: the process environment is the
// user's own there, so there is nothing to read.
func captureLoginEnvironment(context.Context, coreapi.LogEmitter, string, time.Duration) map[string]string {
	return nil
}
