package records

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"unicode"

	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/sessions"
)

const maxArchived = 50_000

type archiveRequest struct {
	Agent, SessionID string
	Archived         bool
}

// archive marks a session for Lithe to hide, or takes the mark away. The files of the agent do not
// change, and neither does what its CLI lists. The agent may be gone.
func (r *Records) archive(_ context.Context, request archiveRequest) (nothing, error) {
	if _, _, ok := splitKey(request.Agent); !ok {
		return nothing{}, unknownAgent()
	}
	if !validSessionID(request.SessionID) {
		return nothing{}, agents.Refuse(coreapi.CodeInvalidRequest, "agentSessions.invalidSession", "The session ID is not valid.")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.kept.directory == "" {
		return nothing{}, agents.Refuse(coreapi.CodeInvalidRequest, "agentSessions.noDataDirectory", "No data directory is configured for archived sessions.")
	}
	marked := maps.Clone(r.kept.archived[request.Agent])
	if _, is := marked[request.SessionID]; is == request.Archived {
		return nothing{}, nil
	}
	if request.Archived {
		count := 0
		for _, of := range r.kept.archived {
			count += len(of)
		}
		if count >= maxArchived {
			return nothing{}, agents.Refuse(coreapi.CodeInvalidRequest, "agentSessions.tooManyArchived", "Too many sessions are archived.")
		}
		if marked == nil {
			marked = map[string]int64{}
		}
		marked[request.SessionID] = now()
	} else {
		delete(marked, request.SessionID)
	}
	if err := r.kept.setArchived(request.Agent, marked); err != nil {
		r.failed("agent_archive", err)
		return nothing{}, agents.Refuse(coreapi.CodePermissionDenied, "agentSessions.archiveSaveFailed", "The archived sessions could not be saved.")
	}
	return nothing{}, nil
}

// sessionRequest names a session.
type sessionRequest struct{ Agent, SessionID string }

// files are the files of a session, and whether the user may move them to the trash: only when all
// of them hold nothing but this session.
func (r *Records) files(ctx context.Context, request sessionRequest) (agents.SessionFiles, error) {
	none := agents.SessionFiles{Files: []agents.SessionFile{}}
	release, err := r.exclusive(ctx)
	if err != nil {
		return none, err
	}
	defer release()
	known, err := r.readable(request.Agent)
	if err != nil {
		return none, err
	}
	at, err := r.at()
	if err != nil {
		return none, err
	}
	session, err := at.session(ctx, request.Agent, request.SessionID)
	if err != nil {
		return none, err
	}
	files, err := at.store.Files(ctx, request.Agent, session.SessionID)
	if err != nil {
		return none, err
	}
	sources := at.sources(known)
	answer := none
	for _, file := range files {
		// Neither a converted copy nor what it was converted from is a file of one session.
		if sessions.Within(at.cache, file.Path) || forConverter(sources, file.Path) {
			return none, nil
		}
		answer.Files = append(answer.Files, agents.SessionFile{
			Path: file.Path, OtherSessions: uint64(file.OtherSessions), Size: file.Size, ModifiedMs: file.ModifiedMs, Generation: file.Generation,
		})
	}
	if len(files) == session.FileCount {
		answer.Trashable, err = at.trashable(ctx, request.Agent, sources, files)
	}
	return answer, err
}

func (at *place) trashable(ctx context.Context, key string, sources []rooted, files []sessions.SessionFile) (bool, error) {
	listed := map[*rooted][]string{}
	for _, file := range files {
		from := at.sourceOf(sources, file.Path)
		if from == nil {
			return false, nil
		}
		if listed[from] == nil {
			found := from.written.Discover(at.cache)
			if found.Truncated || found.Unreadable != 0 || len(found.Files) == 0 {
				return false, nil
			}
			listed[from] = found.Files
		}
		// The name on the disk may differ in case from the one the cache has.
		if !slices.Contains(listed[from], file.Path) || !withoutLinks(file.Path) {
			return false, nil
		}
		intact, err := at.store.Verify(ctx, key, file, uint32(from.ParserVersion))
		if err != nil || !intact || !withoutLinks(file.Path) {
			return false, err
		}
	}
	return len(files) != 0, nil
}

// withoutLinks is whether path names its file through no link.
func withoutLinks(path string) bool {
	for part := path; ; part = filepath.Dir(part) {
		// On Windows a mount point and any other file that stands for another is irregular.
		if info, err := os.Lstat(part); err != nil || info.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
			return false
		}
		if part == filepath.Dir(part) {
			return true
		}
	}
}

type resumeRequest struct{ Agent, SessionID, ToolPath string }

// resume is the command that goes on with a session in the agent's own interface.
func (r *Records) resume(ctx context.Context, request resumeRequest) (agents.ResumeCommand, error) {
	var none agents.ResumeCommand
	known, err := r.readable(request.Agent)
	if err != nil {
		return none, err
	}
	if !known.MayRun {
		return none, agents.Refuse(coreapi.CodePermissionDenied, "agentSessions.runNotGranted", "The user has not allowed this plugin to run its agents.")
	}
	if info, err := os.Stat(request.ToolPath); err != nil || !info.Mode().IsRegular() || !filepath.IsAbs(request.ToolPath) {
		return none, agents.Refuse(coreapi.CodeInvalidRequest, "agentSessions.toolNotFound", "The agent's tool is not an existing absolute file.")
	}
	at, err := r.at()
	if err != nil {
		return none, err
	}
	session, err := at.session(ctx, request.Agent, request.SessionID)
	if err != nil {
		return none, err
	}
	if known.Declared.Terminal == nil || known.Declared.Terminal.ResumeArguments == nil {
		return none, agents.Refuse(coreapi.CodeNotSupported, "agentSessions.noResume", "The agent declares no way to continue a session in its terminal.")
	}
	if !resumable(session.SessionID) {
		return none, agents.Refuse(coreapi.CodeInvalidRequest, "agentSessions.unsafeResume", "The session's ID cannot be put on a command line.")
	}
	arguments := make([]string, len(known.Declared.Terminal.ResumeArguments))
	for i, argument := range known.Declared.Terminal.ResumeArguments {
		arguments[i] = strings.ReplaceAll(argument, "${sessionID}", session.SessionID)
	}
	shell := shellOf(runtime.GOOS)
	return agents.ResumeCommand{
		PluginID: known.PluginID, AgentID: known.AgentID, SessionID: session.SessionID, Executable: request.ToolPath, Arguments: arguments, Cwd: session.CWD,
		Shell: shell.name, CommandLine: shell.commandLine(session.CWD, append([]string{request.ToolPath}, arguments...)),
	}, nil
}

// resumable is whether no shell changes id and no CLI takes it for an option.
func resumable(id string) bool {
	return validSessionID(id) && id[0] != '-' && !strings.ContainsFunc(id, func(r rune) bool { return !isAlphanumeric(r) && !strings.ContainsRune("._:-", r) })
}

func isAlphanumeric(r rune) bool {
	return 'a' <= r && r <= 'z' || 'A' <= r && r <= 'Z' || '0' <= r && r <= '9'
}

// shell writes command lines for the user to paste.
type shell struct {
	name, enter, run string
	// quote is how a word is written, or false when the shell cannot pass it on.
	quote func(word string) (string, bool)
}

func shellOf(system string) shell {
	if system == "windows" {
		return shell{"powershell", "Set-Location -LiteralPath %; ", "& ", quotePowerShell}
	}
	return shell{"posix", "cd % && ", "", quotePOSIX}
}

// commandLine is "" when a word cannot be written safely.
func (s shell) commandLine(directory string, words []string) string {
	line := s.run
	if directory != "" {
		quoted, ok := s.quote(directory)
		if !ok {
			return ""
		}
		line = strings.Replace(s.enter, "%", quoted, 1) + line
	}
	for i, word := range words {
		quoted, ok := s.quote(word)
		if !ok {
			return ""
		}
		if i > 0 {
			line += " "
		}
		line += quoted
	}
	return line
}

func quotePOSIX(word string) (string, bool) {
	plain := word != "" && !strings.ContainsFunc(word, func(r rune) bool { return !isAlphanumeric(r) && !strings.ContainsRune("_./:=@%+,-", r) })
	// zsh expands "=name", and "%1" is a job.
	if !plain || word[0] == '=' || word[0] == '%' {
		return "'" + strings.ReplaceAll(word, "'", `'\''`) + "'", !strings.ContainsFunc(word, unicode.IsControl)
	}
	return word, true
}

func quotePowerShell(word string) (string, bool) {
	name := strings.TrimPrefix(strings.TrimPrefix(word, "-"), "-")
	plain := name != "" && isAlphanumeric(rune(name[0])) && name[0] > '9' &&
		!strings.ContainsFunc(name, func(r rune) bool { return !isAlphanumeric(r) && r != '_' && r != '-' })
	if plain {
		return word, true
	}
	var quoted strings.Builder
	for _, r := range word {
		// PowerShell takes the typographic ones for a quote too.
		if strings.ContainsRune("'\u2018\u2019\u201A\u201B", r) {
			quoted.WriteRune(r)
		}
		quoted.WriteRune(r)
	}
	// Windows PowerShell 5.1 loses double quotes in the arguments of a program.
	return "'" + quoted.String() + "'", !strings.ContainsFunc(word, unicode.IsControl) && !strings.Contains(word, `"`)
}
