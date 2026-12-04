package agents

import (
	"path/filepath"
	"strings"
)

// How agents.cliVersions decides whether to ask the agents' plugins for the newest CLI version.
const (
	// CheckCached answers from what Core keeps and asks no plugin.
	CheckCached = "cached"
	// CheckIfStale asks the agents whose last answer is missing or at least six hours old, unless
	// their last check failed less than 15 minutes ago. The host sends it when the user opens its
	// agents page.
	CheckIfStale = "ifStale"
	// CheckNow asks every agent named. Core accepts it only from a request of a user action.
	CheckNow = "now"
)

// How an installed version compares with the newest one, from the installed version's side.
const (
	// VersionOlder is an update.
	VersionOlder = "older"
	VersionSame  = "same"
	// VersionNewer is, for example, a pre-release of the next version.
	VersionNewer = "newer"
	// VersionDifferent is for versions that are not semantic versions and differ as text; it is
	// never an update.
	VersionDifferent = "different"
)

// The codes of a check of the newest version that failed (CLIVersion.CheckFailed.Code) and of the
// refusals of agents.cliVersions.
const (
	CodeRunNotGranted       = "agents.runNotGranted"
	CodeBackendUnavailable  = "agents.backendUnavailable"
	CodeLatestVersionFailed = "agents.latestVersionFailed"
	CodeInvalidLatest       = "agents.invalidLatestVersion"
	CodeInvalidVersionQuery = "agents.invalidVersionQuery"
	CodeUserActionRequired  = "agents.userActionRequired"
	CodeUnknownAgent        = "agents.unknownAgent"
)

// The limits of an agents.cliVersions request.
const (
	// MaxVersionQueries is how many agents one request names.
	MaxVersionQueries = 64
	// MaxVersionBytes is the longest version, and MaxToolPathBytes the longest tool path.
	MaxVersionBytes  = 64
	MaxToolPathBytes = 4096
)

// CLIVersionQuery is one agent the host asks about, with what its tool resolution found. The host
// leaves InstalledVersion and ToolPath out for a CLI it did not find; a malformed one makes Core
// refuse the whole request, so ValidVersion and ValidToolPath say what Core accepts.
type CLIVersionQuery struct {
	// Agent is <pluginID>/<agentID>.
	Agent string `json:"agent"`
	// InstalledVersion is the version the host read from the CLI it resolved.
	InstalledVersion string `json:"installedVersion,omitempty"`
	// ToolPath is the absolute path of that CLI; it tells the plugin how the CLI was installed and
	// so where it updates from.
	ToolPath string `json:"toolPath,omitempty"`
}

// ValidVersion says Core accepts version as an installed version: 1 to 64 bytes of ASCII letters,
// digits, ".", "-", "_" and "+".
func ValidVersion(version string) bool {
	if version == "" || len(version) > MaxVersionBytes {
		return false
	}
	for i := 0; i < len(version); i++ {
		switch b := version[i]; {
		case b >= 'a' && b <= 'z', b >= 'A' && b <= 'Z', b >= '0' && b <= '9', b == '.', b == '-', b == '_', b == '+':
		default:
			return false
		}
	}
	return true
}

// ValidToolPath says Core accepts path as a tool path: absolute on this platform, at most 4096
// bytes, without NUL.
func ValidToolPath(path string) bool {
	return path != "" && len(path) <= MaxToolPathBytes && !strings.Contains(path, "\x00") && filepath.IsAbs(path)
}

// CLIVersions is the answer of agents.cliVersions.
type CLIVersions struct {
	// Agents follow the request's order.
	Agents []CLIVersion `json:"agents"`
	// Updates lists, in request order, every agent that is older than the newest version, declares
	// an update command and whose plugin may run: what "update all" runs.
	Updates []CLIUpdate `json:"updates"`
}

// CLIVersion is what Core knows of one queried agent's CLI version.
type CLIVersion struct {
	Agent               string `json:"agent"`
	PluginID            string `json:"pluginID"`
	AgentID             string `json:"agentID"`
	DisplayName         string `json:"displayName"`
	ChecksLatestVersion bool   `json:"checksLatestVersion"`
	MayRun              bool   `json:"mayRun"`
	InstalledVersion    string `json:"installedVersion,omitempty"`
	// Latest is the last answer for this installation; nil until a check answered and for an agent
	// that does not check.
	Latest *LatestVersion `json:"latest,omitempty"`
	// Comparison is one of the Version constants, given when both versions are known.
	Comparison      string `json:"comparison,omitempty"`
	UpdateAvailable bool   `json:"updateAvailable"`
	// Update is the declared update command.
	Update *Update `json:"update,omitempty"`
	// CheckFailed reports the last failed check; Latest keeps the answer before it.
	CheckFailed *CheckFailure `json:"checkFailed,omitempty"`
}

// LatestVersion is the newest version a plugin reported.
type LatestVersion struct {
	Version string `json:"version"`
	// CheckedAtMs is when the plugin answered. Stale turns true six hours later.
	CheckedAtMs int64 `json:"checkedAtMs"`
	Stale       bool  `json:"stale"`
	// PublishedAtMs is the release time, 0 when the plugin gave none.
	PublishedAtMs int64 `json:"publishedAtMs,omitempty"`
	// ReleaseNotesURL is an https page, empty when the plugin gave none.
	ReleaseNotesURL string `json:"releaseNotesUrl,omitempty"`
}

// CheckFailure is a check that failed: Code is one of the Code constants, AtMs when.
type CheckFailure struct {
	Code string `json:"code"`
	AtMs int64  `json:"atMs"`
}

// CLIUpdate is one agent "update all" runs: the host runs ToolPath, which it resolved, with
// Arguments.
type CLIUpdate struct {
	Agent       string   `json:"agent"`
	DisplayName string   `json:"displayName"`
	From        string   `json:"from"`
	To          string   `json:"to"`
	Arguments   []string `json:"arguments"`
}
