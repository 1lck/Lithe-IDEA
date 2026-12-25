package transcript

import (
	"os"
	"path/filepath"

	"alma-herdr/core"
)

// OmpParser implements Parser for oh-my-pi (`omp`) session JSONL files under
// `~/.omp/agent/sessions/<omp-dir>/<ts>_<id>.jsonl`.
type OmpParser struct{}

// NewOmpParser returns the oh-my-pi (`omp`) Parser.
func NewOmpParser() *OmpParser { return &OmpParser{} }

func (o *OmpParser) Agent() core.AgentKind { return core.AgentOmp }

func (o *OmpParser) ParseLines(buf []byte, state *ParseState) []core.ChatItem {
	return parsePiFamilyLines(buf, state)
}

func (o *OmpParser) ReadSettings(tail, head []byte, _ string) core.AgentSettings {
	return readPiFamilySettings(tail, head)
}

func (o *OmpParser) PendingQueue(_ []byte) []core.QueuedMessage { return nil }

func ompSessionRoots(opts DiscoverOptions) []string {
	home := resolveHome(opts.HomeDir)
	var dirs []string
	if home != "" {
		dirs = append(dirs, filepath.Join(home, ".omp", "agent", "sessions"))
	}
	for _, extra := range opts.ExtraDirs {
		if extra != "" {
			dirs = append(dirs, filepath.Join(extra, "sessions"))
		}
	}
	return uniqStrings(dirs)
}

// FindTranscript locates an omp session JSONL file under `~/.omp/agent/sessions`.
func (o *OmpParser) FindTranscript(sessionID, cwd string, opts DiscoverOptions) string {
	return findPiFamilyTranscript(sessionID, cwd, ompSessionRoots(opts))
}

// Discover lists omp session files under `~/.omp/agent/sessions`, including
// omp's `title` header and `OmpSessionDirName` folder mapping.
func (o *OmpParser) Discover(opts DiscoverOptions) ([]DiscoveredSession, error) {
	home := resolveHome(opts.HomeDir)
	tmp := opts.TmpDir
	if tmp == "" {
		tmp = os.TempDir()
	}
	return discoverPiFamily(core.AgentOmp, opts, ompSessionRoots(opts), func(cwd string) string {
		return OmpSessionDirName(cwd, home, tmp)
	})
}
