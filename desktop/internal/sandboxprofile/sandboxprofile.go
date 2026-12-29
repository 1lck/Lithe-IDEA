// Package sandboxprofile marks the preview profile that scripts/desktop/sandbox.mjs starts.
//
// A preview is the packaged application running with user data of its own: the launcher gives
// it a home directory of its own and exports this variable with it. Parts of the client that
// would otherwise reach past that directory into what the installed application keeps on the
// machine — the platform credential store, the native shell registration — read it and stay
// in the profile, so a preview can neither read nor change the machine's own configuration.
//
// The variable is set only by the sandbox launcher; the installed application never sets it,
// so everything here is false for a normal run.
package sandboxprofile

import (
	"os"
	"strings"
)

// EnvironmentVariable carries the preview profile's directory for the whole process tree of
// the preview, so the program and the tools it starts agree on which profile they belong to.
const EnvironmentVariable = "LITHE_SANDBOX_PROFILE"

// Directory returns the profile directory of the preview this process belongs to, or "" for
// the installed application.
func Directory() string { return strings.TrimSpace(os.Getenv(EnvironmentVariable)) }

// Active reports whether this process runs in a preview profile.
func Active() bool { return Directory() != "" }
