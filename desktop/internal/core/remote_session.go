package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
)

// Remote development sessions: the connections Core keeps open to a host after remote.connect,
// the requests that address one by its session id, and the remote workspace a context binds its
// requests to (design R0, S16, S17). Core owns the OpenSSH process tree of each session and ends
// it on remote.disconnect, remote.closeAll or its own exit.

// RemoteServerBuild is one remote server build the application ships: the Rust target it runs
// on, the absolute path of the read-only file, and the SHA-256 the application's manifest names
// for it. Core checks the bytes it sends against SHA256, never against a hash of the file.
type RemoteServerBuild struct {
	Target string `json:"target"`
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
}

// RemoteConnectRequest opens a session to the host of Connection, to the local WSL distribution
// WSL names, or to the running container Container names, installing the server build for the
// host's platform when the host does not already run that exact build. At most one of Connection
// and WSL is set; without either, Container is a container on this machine. Core refuses a
// request that names none of the three, or both Connection and WSL, as CodeInvalidRequest, before
// anything starts.
type RemoteConnectRequest struct {
	Connection SSHConnection `json:"connection,omitzero"`
	// WSL opens a distribution of the Windows Subsystem for Linux through the system's wsl.exe
	// instead of OpenSSH. Core asks nothing of the user for it: there is no AskPass.
	WSL *WSLConnection `json:"wsl,omitempty"`
	// Container enters a running Docker or Podman container through its engine's exec: on the
	// host Connection or WSL names, or, on its own, on this machine, where Core starts the engine
	// CLI in place of OpenSSH and asks nothing. Core never starts, creates or changes it.
	Container *ContainerConnection `json:"container,omitempty"`
	// Servers are the builds the application ships; Core picks the one for the host.
	Servers []RemoteServerBuild `json:"servers"`
	// ServerVersion is the version of the shipped builds.
	ServerVersion string `json:"serverVersion"`
	// InstallRoot is where the host keeps installed servers; empty is $HOME/.lithe-server.
	InstallRoot string `json:"installRoot,omitempty"`
	// Preferences is the remote workspace preference document, or nil. It names the SSH program;
	// a WSL connection or a container on this machine ignores it.
	Preferences *string `json:"preferences,omitempty"`
	// Resume attaches to the host session an earlier connection kept; nil starts a new session.
	// Core refuses a malformed key or token as CodeInvalidRequest naming resume in
	// RemoteConnectionFieldError, before anything starts, and connects once more without it when
	// the host refuses the token.
	Resume *RemoteResume `json:"resume,omitempty"`
}

// RemoteResume names a host session an earlier connection kept, with the values its RemoteSession
// returned. Token is a secret: it is stored like a password and never logged.
type RemoteResume struct {
	Key     string `json:"key"`
	Token   string `json:"token"`
	Binding string `json:"binding,omitempty"`
}

// WSLConnection is a distribution of the Windows Subsystem for Linux on this machine, as
// remote.connect's wsl field names it. Core trims both fields; an empty User is the
// distribution's default user. Core refuses a malformed field by name ("distribution" or "user")
// with the reasons required, tooLong and invalid, read by RemoteConnectionFieldError.
type WSLConnection struct {
	// Distribution is the name wsl.exe --list prints, such as Ubuntu-24.04.
	Distribution string `json:"distribution"`
	// User is the Linux account, passed as wsl.exe --user.
	User string `json:"user,omitempty"`
}

// Identity is the connection as Core names it in the trust records and the recent projects:
// wsl:distribution, or wsl:user@distribution.
func (c WSLConnection) Identity() string {
	distribution, user := strings.TrimSpace(c.Distribution), strings.TrimSpace(c.User)
	if user == "" {
		return "wsl:" + distribution
	}
	return "wsl:" + user + "@" + distribution
}

// Container engines whose CLI remote.connect and remote.listContainers run.
const (
	ContainerEngineDocker = "docker"
	ContainerEnginePodman = "podman"
)

// ContainerConnection is a running container, as remote.connect's container field names it.
// Core trims Container and User; an empty User is the image's default user. Core refuses a
// malformed field by name ("container" or "user") with the reasons required and invalid, read by
// RemoteConnectionFieldError.
type ContainerConnection struct {
	Context string `json:"context,omitempty"`
	// Engine is ContainerEngineDocker or ContainerEnginePodman.
	Engine string `json:"engine"`
	// Container is the container's name or id, as remote.listContainers lists it.
	Container string `json:"container"`
	// User is the user, uid or user:group inside the container, passed as exec --user.
	User string `json:"user,omitempty"`
}

// Identity is the container as the window and the recent projects name it:
// engine:container, or engine:user@container, the form RemoteWorkspaceTrustTarget.Place uses.
func (c ContainerConnection) Identity() string {
	container, user := strings.TrimSpace(c.Container), strings.TrimSpace(c.User)
	engine := c.Engine
	if c.Context != "" {
		engine += "[" + c.Context + "]"
	}
	if user == "" {
		return engine + ":" + container
	}
	return engine + ":" + user + "@" + container
}

// RemoteContainer is a running container remote.listContainers found.
type RemoteContainer struct {
	// ID is the container's full id.
	ID string `json:"id"`
	// Name is the first of the container's names.
	Name string `json:"name"`
	// Image and Status are the engine's text, such as nginx:1 and Up 2 hours, at most 256 bytes
	// each and without control characters. They are upstream text, shown as they are.
	Image  string `json:"image"`
	Status string `json:"status"`
}

// RemoteContainers is what remote.listContainers found.
type RemoteContainers struct {
	// Available says whether the engine CLI ran: false when the machine has no such CLI.
	Available bool `json:"available"`
	// Containers are the running containers in the engine's order, at most 256.
	Containers []RemoteContainer `json:"containers"`
	// Diagnostics is what the CLI printed when it failed, such as the message that its service is
	// not running, redacted. It is upstream text, shown as it is and never logged.
	Diagnostics string `json:"diagnostics"`
}

// RemoteListContainers lists the running containers of engine on this machine, or on the host of
// session sessionID when it is set. Core runs the engine CLI's ps, bounded to 15 seconds
// (CodeTimedOut past them), and saves nothing; an unknown session is CodeConnectionClosed.
func (c *Client) RemoteListContainers(ctx context.Context, engine, sessionID string) (RemoteContainers, error) {
	var result RemoteContainers
	request := struct {
		Engine    string `json:"engine"`
		SessionID string `json:"sessionId,omitempty"`
	}{Engine: engine, SessionID: sessionID}
	if err := c.Execute(ctx, "remote.listContainers", request, &result); err != nil {
		return RemoteContainers{}, err
	}
	result.Containers = nonNil(result.Containers)
	return result, nil
}

// RemoteWSLDistributions is what remote.listWslDistributions found on this machine.
type RemoteWSLDistributions struct {
	// Available says whether wsl.exe ran: false on systems other than Windows and on a Windows
	// without WSL.
	Available bool `json:"available"`
	// Distributions are the installed distributions in wsl.exe's order, without Docker Desktop's
	// engine distributions; at most 64.
	Distributions []string `json:"distributions"`
	// Diagnostics is what wsl.exe printed when it failed, such as the message that WSL is not set
	// up, redacted. It is upstream text, shown as it is and never logged.
	Diagnostics string `json:"diagnostics"`
}

// RemoteListWSLDistributions lists the WSL distributions installed on this machine. Core runs
// wsl.exe --list, bounded to 15 seconds (CodeTimedOut past them), and saves nothing.
func (c *Client) RemoteListWSLDistributions(ctx context.Context) (RemoteWSLDistributions, error) {
	var result RemoteWSLDistributions
	if err := c.Execute(ctx, "remote.listWslDistributions", nil, &result); err != nil {
		return RemoteWSLDistributions{}, err
	}
	result.Distributions = nonNil(result.Distributions)
	return result, nil
}

// RemoteSession is a session remote.connect opened.
type RemoteSession struct {
	// ID names the session in every later request.
	ID string `json:"id"`
	// Uploaded says whether this connection sent the server to the host.
	Uploaded bool `json:"uploaded"`
	// HostName is the host's own name, for display.
	HostName string `json:"hostName"`
	// UserName is the account the server runs as, empty when unknown.
	UserName string `json:"userName"`
	// HomeDirectory is that account's home directory, empty when unknown.
	HomeDirectory string `json:"homeDirectory"`
	// SessionKey names the persistent session on the host, for a later Resume.
	SessionKey string `json:"sessionKey"`
	// SessionToken is the secret a later Resume presents, nil when the host issued none. It is
	// stored like a password and never logged.
	SessionToken *string `json:"sessionToken"`
	// SessionBinding identifies the verified target. Empty disables automatic recovery.
	SessionBinding string `json:"sessionBinding"`
	// ResumeConsumed says Core verified and tried the supplied record. A mismatch leaves it stored.
	ResumeConsumed bool `json:"resumeConsumed"`
	// Resumed says this connection attached to the session Resume named. False can also mean the
	// target binding did not match or lacked verified evidence.
	Resumed bool `json:"resumed"`
	// KeptPrograms are the processes and terminals the resumed session still runs, which an
	// earlier connection kept; empty for a new session.
	KeptPrograms []RemoteProgram `json:"keptPrograms"`
}

// Resume is what a later connection presents to attach to this session again, nil when the host
// issued no token or Core could not verify a reusable target identity.
func (s RemoteSession) Resume() *RemoteResume {
	if s.SessionKey == "" || s.SessionToken == nil || *s.SessionToken == "" || s.SessionBinding == "" {
		return nil
	}
	return &RemoteResume{Key: s.SessionKey, Token: *s.SessionToken, Binding: s.SessionBinding}
}

// RemoteProgramKind says whether a host program is a process or a terminal.
type RemoteProgramKind string

const (
	RemoteProgramProcess  RemoteProgramKind = "process"
	RemoteProgramTerminal RemoteProgramKind = "terminal"
)

// RemoteProgram is a process or terminal a host session still runs.
type RemoteProgram struct {
	Kind RemoteProgramKind `json:"kind"`
	// ID is the id the program was started with, unique per kind.
	ID uint64 `json:"id"`
	// Argv is the program and its arguments, user content shown as it is and never logged.
	Argv []string `json:"argv"`
	// Label is the label the program was started with, or nil.
	Label *RemoteResourceLabel `json:"label"`
	// RunningMs is how long the program has run, on the host's clock.
	RunningMs uint64 `json:"runningMs"`
}

// RemoteConnectResult is the outcome of remote.connect. Session is set only when Status is
// RemoteProbeConnected; the other statuses mean the same as for a probe.
type RemoteConnectResult struct {
	Status  RemoteProbeStatus `json:"status"`
	Session *RemoteSession    `json:"session"`
	Host    *RemoteProbedHost `json:"host"`
	// Diagnostics is the redacted end of OpenSSH's standard error. It is upstream text, shown
	// as it is, and may still name the host, so it is never logged.
	Diagnostics string `json:"diagnostics"`
}

// RemoteConnect opens a session as request asks. Questions OpenSSH asks reach the prompt
// WithGitAuthentication put in ctx, as for RemoteProbe. Core bounds an attempt, answers
// included, to five minutes; a WSL connection asks nothing, a distribution that is not
// installed is RemoteProbeUnreachable, and an unknown user of an installed one is
// RemoteProbeFailed with what wsl.exe printed. Failures are CodeInvalidRequest before OpenSSH or
// wsl.exe starts, CodeRuntimeMissing without ssh, CodeRemoteServerInvalid when the build cannot be
// read or differs from its SHA-256, and the context's error when ctx ends. A session whose events could
// not all be observed is closed again and the observation failure returned: the user may not
// have seen every question it asked.
func (c *Client) RemoteConnect(ctx context.Context, request RemoteConnectRequest) (RemoteConnectResult, error) {
	request.Servers = nonNil(request.Servers)
	var result RemoteConnectResult
	observationErr, err := c.executeRemoteWithPrompts(ctx, "remote.connect", request, &result)
	if err != nil {
		return RemoteConnectResult{}, err
	}
	if observationErr != nil {
		if result.Session != nil {
			// A resumed session holds what the user kept, so it is left as it was.
			programs := RemoteCloseEnd
			if result.Session.Resumed {
				programs = RemoteCloseKeep
			}
			_, _ = c.RemoteDisconnect(context.Background(), result.Session.ID, programs)
		}
		return RemoteConnectResult{}, observationErr
	}
	if result.Session != nil {
		result.Session.KeptPrograms = nonNil(result.Session.KeptPrograms)
	}
	return result, nil
}

// RemoteStageName is a step remote.connect reports while it connects. Stages only move forward.
type RemoteStageName string

const (
	// RemoteStageAuthenticated means the host's shell printed its first line.
	RemoteStageAuthenticated RemoteStageName = "authenticated"
	// RemoteStagePlatformChecked means the shell reported the host's platform.
	RemoteStagePlatformChecked RemoteStageName = "platformChecked"
	// RemoteStageUploading reports the server upload: once when it starts and every 256 KiB.
	RemoteStageUploading RemoteStageName = "uploading"
	// RemoteStageInstalled means the server is in place; Uploaded says whether it was sent.
	RemoteStageInstalled RemoteStageName = "installed"
)

// RemoteStage is one remoteStage event of remote.connect.
type RemoteStage struct {
	Stage      RemoteStageName `json:"stage"`
	SentBytes  uint64          `json:"sentBytes"`
	TotalBytes uint64          `json:"totalBytes"`
	Uploaded   bool            `json:"uploaded"`
}

type remoteStagesKey struct{}

// WithRemoteStages returns a context whose RemoteConnect hands each stage to observe. observe runs
// on the request's goroutine and must return promptly, posting the stage to the UI thread.
func WithRemoteStages(ctx context.Context, observe func(RemoteStage)) context.Context {
	return context.WithValue(ctx, remoteStagesKey{}, observe)
}

// remoteStageEvent is the execution event of a connection step.
var remoteStageEvent = []byte(`"remoteStage"`)

// remoteStageObserver hands each remoteStage event to the observer WithRemoteStages put in ctx;
// nil when ctx has none.
func remoteStageObserver(ctx context.Context) func(json.RawMessage) {
	observe, _ := ctx.Value(remoteStagesKey{}).(func(RemoteStage))
	if observe == nil {
		return nil
	}
	return func(raw json.RawMessage) {
		// Only the few lines naming the event are decoded.
		if !bytes.Contains(raw, remoteStageEvent) {
			return
		}
		var event struct {
			Type string `json:"type"`
			RemoteStage
		}
		if json.Unmarshal(raw, &event) == nil && event.Type == "remoteStage" && event.Stage != "" {
			observe(event.RemoteStage)
		}
	}
}

// executeRemoteWithPrompts runs a remote request whose OpenSSH questions reach the prompt
// WithGitAuthentication put in ctx as challenges with Remote set, and whose stages reach the
// observer WithRemoteStages put there. Without a prompt each question is cancelled at once.
func (c *Client) executeRemoteWithPrompts(ctx context.Context, command string, payload, result any) (observationErr, err error) {
	prompt, _ := ctx.Value(gitAuthenticationKey{}).(func(GitAuthChallenge))
	if prompt == nil {
		prompt = func(challenge GitAuthChallenge) {
			// The answer must not wait on the request's goroutine, which delivers the event.
			go func() { _, _ = c.RemoteAuthRespond(context.Background(), challenge.RequestID, nil) }()
		}
	}
	returned := make(chan struct{})
	defer close(returned)
	observer := gitAuthenticationObserver(func(challenge GitAuthChallenge) {
		challenge.Remote = true
		prompt(challenge)
	}, returned, remoteStageObserver(ctx))
	return c.ExecuteWithEvents(ctx, command, payload, result, observer)
}

// RemoteClosePrograms is what closing a connection does to the processes and terminals its host
// session still runs.
type RemoteClosePrograms string

const (
	// RemoteCloseAsk asks the user every time; it is the automatic choice. RemoteDisconnect
	// treats it as RemoteCloseEnd.
	RemoteCloseAsk RemoteClosePrograms = "ask"
	// RemoteCloseEnd ends the host session with everything it runs.
	RemoteCloseEnd RemoteClosePrograms = "end"
	// RemoteCloseKeep tells the host to keep them, for a later RemoteResume.
	RemoteCloseKeep RemoteClosePrograms = "keep"
)

// RemoteDisconnectResult is what remote.disconnect did. Closed is false when Core no longer knew
// the session; Kept says the host keeps the session's programs, false for RemoteCloseEnd and when
// the host could not be told, whose programs then end after the server's idle timeout.
type RemoteDisconnectResult struct {
	Closed bool `json:"closed"`
	Kept   bool `json:"kept"`
}

// RemoteDisconnect closes the session sessionID and its OpenSSH or wsl.exe process tree, ending
// the host session with programs RemoteCloseEnd or keeping what it runs with RemoteCloseKeep. Core
// bounds the request to the host, so closing a window does not hang.
func (c *Client) RemoteDisconnect(ctx context.Context, sessionID string, programs RemoteClosePrograms) (RemoteDisconnectResult, error) {
	if programs != RemoteCloseKeep {
		programs = RemoteCloseEnd
	}
	var result RemoteDisconnectResult
	err := c.Execute(ctx, "remote.disconnect", struct {
		SessionID string              `json:"sessionId"`
		Programs  RemoteClosePrograms `json:"programs"`
	}{sessionID, programs}, &result)
	return result, err
}

// RemoteRunningPrograms lists the processes and terminals the host session of sessionID still
// runs, processes first.
func (c *Client) RemoteRunningPrograms(ctx context.Context, sessionID string) ([]RemoteProgram, error) {
	var result struct {
		Programs []RemoteProgram `json:"programs"`
	}
	err := c.Execute(ctx, "remote.runningPrograms", struct {
		SessionID string `json:"sessionId"`
	}{sessionID}, &result)
	return nonNil(result.Programs), err
}

// RemoteEndPrograms ends the processes and terminals the host session of sessionID runs, every
// one when programs is nil and otherwise those of programs, as RemoteRunningPrograms listed them:
// SIGTERM for each process session and a hang-up for each terminal. ended counts those that were
// still running; one that ignores the signal is still listed afterwards.
func (c *Client) RemoteEndPrograms(ctx context.Context, sessionID string, programs []RemoteProgram) (ended int, err error) {
	type program struct {
		Kind RemoteProgramKind `json:"kind"`
		ID   uint64            `json:"id"`
	}
	var named []program
	if programs != nil {
		named = make([]program, len(programs))
		for i, p := range programs {
			named[i] = program{p.Kind, p.ID}
		}
	}
	var result struct {
		Ended int `json:"ended"`
	}
	err = c.Execute(ctx, "remote.endPrograms", struct {
		SessionID string    `json:"sessionId"`
		Programs  []program `json:"programs,omitempty"`
	}{sessionID, named}, &result)
	return result.Ended, err
}

// RemoteCloseAll ends every session Core keeps open and returns how many it closed. The
// application calls it once, while quitting: exiting without it can leave OpenSSH and the remote
// server running. Afterwards Core refuses every remote.connect of the process with
// CodeCancelled, so closing a window or a project must use RemoteDisconnect instead.
func (c *Client) RemoteCloseAll(ctx context.Context) (closed int, err error) {
	var result struct {
		Closed int `json:"closed"`
	}
	err = c.Execute(ctx, "remote.closeAll", nil, &result)
	return result.Closed, err
}

// RemoteFileKind is the kind of a host entry itself; links are never followed.
type RemoteFileKind string

const (
	RemoteFileKindFile      RemoteFileKind = "file"
	RemoteFileKindDirectory RemoteFileKind = "directory"
	RemoteFileKindSymlink   RemoteFileKind = "symlink"
	// RemoteFileKindOther is a socket, a device or a FIFO.
	RemoteFileKindOther RemoteFileKind = "other"
)

// RemoteFileMetadata is the metadata of a host path itself.
type RemoteFileMetadata struct {
	Kind RemoteFileKind `json:"kind"`
	// Size is in bytes; for a link, the length of its target text.
	Size uint64 `json:"size"`
	// ModifiedMs is milliseconds since the Unix epoch, nil when the host did not report it.
	ModifiedMs *int64 `json:"modifiedMs"`
	// Revision is the host's opaque file identity and precise timestamps.
	Revision string `json:"revision,omitempty"`
	// Readonly is true when no write permission bit is set.
	Readonly bool `json:"readonly"`
	// Mode is the permission bits.
	Mode uint32 `json:"mode"`
	// SymlinkTarget is a link's target as stored, when it is valid UTF-8.
	SymlinkTarget string `json:"symlinkTarget,omitempty"`
	// SymlinkTargetKind is the kind of what a link resolves to; empty for a dangling link.
	SymlinkTargetKind RemoteFileKind `json:"symlinkTargetKind,omitempty"`
}

// IsDirectory reports whether the entry is a directory or a link that resolves to one.
func (m RemoteFileMetadata) IsDirectory() bool {
	return m.Kind == RemoteFileKindDirectory ||
		(m.Kind == RemoteFileKindSymlink && m.SymlinkTargetKind == RemoteFileKindDirectory)
}

// RemoteDirectoryEntry is one entry of a host directory.
type RemoteDirectoryEntry struct {
	Name     string             `json:"name"`
	Metadata RemoteFileMetadata `json:"metadata"`
}

// RemoteDirectory is a host directory's listing.
type RemoteDirectory struct {
	// Entries are sorted by the byte order of Name.
	Entries []RemoteDirectoryEntry `json:"entries"`
	// SkippedNonUTF8 counts the entries whose names are not UTF-8; the protocol cannot name them.
	SkippedNonUTF8 uint32 `json:"skippedNonUtf8"`
}

// RemoteReadDir lists the absolute host directory path over the session sessionID. A broken or
// unknown session fails with CodeConnectionClosed, a missing path with CodeWorkspaceNotFound
// and a denied one with CodePermissionDenied.
func (c *Client) RemoteReadDir(ctx context.Context, sessionID, path string) (RemoteDirectory, error) {
	var result RemoteDirectory
	err := c.Execute(ctx, "remote.readDir", struct {
		SessionID string `json:"sessionId"`
		Path      string `json:"path"`
	}{sessionID, path}, &result)
	return result, err
}

// RemoteStat is the metadata of the absolute host path itself over the session sessionID; a
// link is described, not followed. It fails like RemoteReadDir.
func (c *Client) RemoteStat(ctx context.Context, sessionID, path string) (RemoteFileMetadata, error) {
	var result RemoteFileMetadata
	err := c.RemoteHostRequest(ctx, sessionID, "fs.stat", struct {
		Path string `json:"path"`
	}{path}, &result)
	return result, err
}

// RemoteFileVersion identifies the content of a host file as it was read or saved; a guarded
// write is refused when the file no longer has it.
type RemoteFileVersion struct {
	Size uint64 `json:"size"`
	// ModifiedMs is milliseconds since the Unix epoch, nil when the host did not report it.
	ModifiedMs *int64 `json:"modifiedMs"`
	// Revision is the host's opaque file identity and precise timestamps.
	Revision string `json:"revision,omitempty"`
}

// RemoteReadFile reads the whole host file path over the session sessionID and returns its
// bytes and the version they were read at. A file larger than Core opens for editing fails with
// CodeNotSupported; otherwise it fails like RemoteReadDir. path must name a regular file or a
// link to one. The host opens nonblocking and checks the opened file's type, so a pipe cannot
// block the read. Core bounds the cumulative bytes, overall deadline and cancellation wait.
func (c *Client) RemoteReadFile(ctx context.Context, sessionID, path string) ([]byte, RemoteFileVersion, error) {
	var result struct {
		Data []byte `json:"data"`
		RemoteFileVersion
	}
	err := c.Execute(ctx, "remote.readFile", struct {
		SessionID string `json:"sessionId"`
		Path      string `json:"path"`
	}{sessionID, path}, &result)
	if err != nil {
		return nil, RemoteFileVersion{}, err
	}
	return result.Data, result.RemoteFileVersion, nil
}

// RemoteWriteFile replaces the host file path over the session sessionID with data, atomically
// through a temporary sibling. With root, descendant links are refused; without it, a leaf link
// is followed for an explicit host write. With expected, a file that no longer has that
// version is left alone; without it, the file must not exist yet. saved is false for either
// refusal, and the version is the saved content's otherwise. Content larger than the host
// accepts in one request fails with CodeProcessFailed. A writer ignoring the host's advisory
// lock can still race between the final version check and replacement.
func (c *Client) RemoteWriteFile(ctx context.Context, sessionID, path string, data []byte, expected *RemoteFileVersion, root ...string) (version RemoteFileVersion, saved bool, err error) {
	var result struct {
		Status string `json:"status"`
		RemoteFileVersion
	}
	var boundary string
	if len(root) > 0 {
		boundary = root[0]
	}
	err = c.Execute(ctx, "remote.writeFile", struct {
		SessionID string             `json:"sessionId"`
		Path      string             `json:"path"`
		Data      []byte             `json:"data"`
		Expected  *RemoteFileVersion `json:"expected,omitempty"`
		Root      string             `json:"root,omitempty"`
	}{sessionID, path, data, expected, boundary}, &result)
	if err != nil {
		return RemoteFileVersion{}, false, err
	}
	if result.Status != "saved" {
		return RemoteFileVersion{}, false, nil
	}
	return result.RemoteFileVersion, true, nil
}

// RemoteCreateDirectory creates the host folder path over the session sessionID with its missing
// parents; a folder already there is left as it is. RemoteWriteFile creates no parent, so a file
// whose folder may be missing is written after it.
func (c *Client) RemoteCreateDirectory(ctx context.Context, sessionID, path string) error {
	return c.RemoteHostRequest(ctx, sessionID, "fs.createDir", struct {
		Path      string `json:"path"`
		Recursive bool   `json:"recursive"`
	}{path, true}, nil)
}

// RemoteMakeDirectory creates the host folder path over the session sessionID without creating
// missing parents; an existing entry at path fails with remoteCode ALREADY_EXISTS.
func (c *Client) RemoteMakeDirectory(ctx context.Context, sessionID, path string) error {
	return c.RemoteHostRequest(ctx, sessionID, "fs.createDir", struct {
		Path      string `json:"path"`
		Recursive bool   `json:"recursive"`
	}{path, false}, nil)
}

// RemoteRename moves the host entry at from to to over the session sessionID. When overwrite is
// false, an existing destination fails with remoteCode ALREADY_EXISTS.
func (c *Client) RemoteRename(ctx context.Context, sessionID, from, to string, overwrite bool) error {
	return c.RemoteHostRequest(ctx, sessionID, "fs.rename", struct {
		From      string `json:"from"`
		To        string `json:"to"`
		Overwrite bool   `json:"overwrite"`
	}{from, to, overwrite}, nil)
}

// RemoteCopy copies the host entry at from to to over the session sessionID, copying a directory
// tree when recursive is set. When overwrite is false, an existing destination fails with
// remoteCode ALREADY_EXISTS.
func (c *Client) RemoteCopy(ctx context.Context, sessionID, from, to string, recursive, overwrite bool) error {
	var ignored json.RawMessage
	return c.RemoteHostRequest(ctx, sessionID, "fs.copy", struct {
		From      string `json:"from"`
		To        string `json:"to"`
		Recursive bool   `json:"recursive"`
		Overwrite bool   `json:"overwrite"`
	}{from, to, recursive, overwrite}, &ignored)
}

// RemoteTrash moves the host entry at path to the host account's system trash over the session
// sessionID.
func (c *Client) RemoteTrash(ctx context.Context, sessionID, path string) error {
	return c.RemoteHostRequest(ctx, sessionID, "fs.trash", struct {
		Path string `json:"path"`
	}{path}, nil)
}

// RemoteHostRequest performs the finite host method with params over the session sessionID and
// decodes its result into result, which may be nil. Core accepts the filesystem, environment
// and port queries, server.state and the controls of existing processes and terminals; a
// method that would create a resource is CodeInvalidRequest. A broken or unknown session fails
// with CodeConnectionClosed.
func (c *Client) RemoteHostRequest(ctx context.Context, sessionID, method string, params, result any) error {
	if params == nil {
		params = struct{}{}
	}
	return c.Execute(ctx, "remote.hostRequest", struct {
		SessionID string `json:"sessionId"`
		Method    string `json:"method"`
		Params    any    `json:"params"`
	}{sessionID, method, params}, result)
}

// RemoteServerState asks the server of sessionID what still runs; the connection's heartbeat
// uses it, since it is the cheapest request that reaches the server.
func (c *Client) RemoteServerState(ctx context.Context, sessionID string) error {
	var ignored json.RawMessage
	return c.RemoteHostRequest(ctx, sessionID, "server.state", nil, &ignored)
}

// RemoteWorkspace binds the requests of a context (WithRemoteWorkspace) to a folder on a
// connected host. LocalRoot is the placeholder the window shows as the project's root and
// RemoteRoot the host folder it stands for; Core translates every schema-owned path between
// them and never reads or writes the placeholder. The session is swapped as the connection is
// lost and opened again, and is safe to change from any goroutine.
type RemoteWorkspace struct {
	localRoot      string
	remoteRoot     string
	session        atomic.Pointer[remoteAttachment]
	nextAttachment atomic.Uint64
	lost           func(sessionID string)
}

type remoteAttachment struct {
	revision uint64
	id       string
	lifetime context.Context
	cancel   context.CancelFunc
}

// NewRemoteWorkspace returns a binding of localRoot to the host folder remoteRoot with no
// session yet. lost, when not nil, runs on the request's goroutine the first time a request of
// the current session fails with CodeConnectionClosed; the session is then already detached.
func NewRemoteWorkspace(localRoot, remoteRoot string, lost func(sessionID string)) *RemoteWorkspace {
	return &RemoteWorkspace{localRoot: localRoot, remoteRoot: remoteRoot, lost: lost}
}

// LocalRoot is the placeholder folder of the binding.
func (w *RemoteWorkspace) LocalRoot() string { return w.localRoot }

// RemoteRoot is the host folder of the binding.
func (w *RemoteWorkspace) RemoteRoot() string { return w.remoteRoot }

// Attach makes sessionID the session the binding's requests go over.
func (w *RemoteWorkspace) Attach(sessionID string) {
	lifetime, cancel := context.WithCancel(context.Background())
	if previous := w.session.Swap(&remoteAttachment{revision: w.nextAttachment.Add(1), id: sessionID, lifetime: lifetime, cancel: cancel}); previous != nil {
		previous.cancel()
	}
}

// Detach leaves the binding without a session and returns the one it had, empty for none.
func (w *RemoteWorkspace) Detach() string {
	if previous := w.session.Swap(nil); previous != nil {
		previous.cancel()
		return previous.id
	}
	return ""
}

// SessionID is the session the binding's requests go over, empty while it has none.
func (w *RemoteWorkspace) SessionID() string {
	if current := w.session.Load(); current != nil {
		return current.id
	}
	return ""
}

type remoteWorkspaceKey struct{}

// RemoteWorkspaceConnection identifies one attachment of a workspace, even if
// the same session ID is attached again later.
type RemoteWorkspaceConnection struct {
	workspace *RemoteWorkspace
	session   *remoteAttachment
}

// CaptureConnection takes the current attachment, or returns nil while disconnected.
func (w *RemoteWorkspace) CaptureConnection() *RemoteWorkspaceConnection {
	session := w.session.Load()
	if session == nil {
		return nil
	}
	return &RemoteWorkspaceConnection{workspace: w, session: session}
}

// IsCurrent reports whether this attachment still serves its workspace.
func (c *RemoteWorkspaceConnection) IsCurrent() bool {
	return c != nil && c.workspace.session.Load() == c.session
}

// SessionID returns the captured session ID while the attachment is current.
func (c *RemoteWorkspaceConnection) SessionID() string {
	if !c.IsCurrent() {
		return ""
	}
	return c.session.id
}

// Revision distinguishes attachments even when the server resumes the same session.
func (c *RemoteWorkspaceConnection) Revision() uint64 { return c.session.revision }

// SameAttachment compares the captured attachments rather than the session IDs.
func (c *RemoteWorkspaceConnection) SameAttachment(other *RemoteWorkspaceConnection) bool {
	return c != nil && other != nil && c.workspace == other.workspace && c.session == other.session
}

// SameWorkspace compares the stable placeholder and canonical host root, so
// settings notifications can reach separate windows on the saved connection.
func (c *RemoteWorkspaceConnection) SameWorkspace(other *RemoteWorkspaceConnection) bool {
	return c != nil && other != nil &&
		c.workspace.localRoot == other.workspace.localRoot &&
		c.workspace.remoteRoot == other.workspace.remoteRoot
}

// AfterDetach runs f when this attachment disconnects or is replaced.
// It returns a function that unregisters f.
func (c *RemoteWorkspaceConnection) AfterDetach(f func()) func() bool {
	return context.AfterFunc(c.session.lifetime, f)
}

// Context binds workspace requests to this attachment. They fail if the
// attachment changes before dispatch, and a late loss cannot detach its successor.
func (c *RemoteWorkspaceConnection) Context(ctx context.Context) context.Context {
	return context.WithValue(ctx, remoteWorkspaceKey{}, *c)
}

// WithRemoteWorkspace returns a context whose requests run on the host of binding. Every
// request of the context carries the binding except session-ID-addressed commands (remote.*
// and the lsp.* lifecycle commands that name their session themselves) and the
// payload-only commands (payloadOnlyCommands); Core refuses a command that has no remote
// adapter with CodeNotSupported, so nothing of the context falls back to the local
// placeholder. While the binding has no session a request fails at once with
// CodeConnectionClosed and Core never sees it.
func WithRemoteWorkspace(ctx context.Context, binding *RemoteWorkspace) context.Context {
	if binding == nil {
		return ctx
	}
	return context.WithValue(ctx, remoteWorkspaceKey{}, RemoteWorkspaceConnection{workspace: binding})
}

// WithoutRemoteWorkspace keeps the context's cancellation for work explicitly owned
// by the client, such as starting a plugin's local backend.
func WithoutRemoteWorkspace(ctx context.Context) context.Context {
	return context.WithValue(ctx, remoteWorkspaceKey{}, RemoteWorkspaceConnection{})
}

// SnapshotRemoteWorkspace keeps requests on the session attached now. Losing that session
// still notifies the live workspace if it has not already moved to another session.
func SnapshotRemoteWorkspace(ctx context.Context) context.Context {
	binding := RemoteWorkspaceOf(ctx)
	if binding == nil {
		return ctx
	}
	session := binding.session.Load()
	snapshot := NewRemoteWorkspace(binding.LocalRoot(), binding.RemoteRoot(), func(id string) {
		if binding.session.CompareAndSwap(session, nil) && binding.lost != nil {
			binding.lost(id)
		}
	})
	snapshot.session.Store(session)
	return WithRemoteWorkspace(ctx, snapshot)
}

// payloadOnlyCommands are the commands an open document, the Project tool window or the search
// sends that compute only from their payload: Core's handler reads no file, starts no process and names no
// workspace path, so the answer is the same on any computer. They go without the remote
// workspace, which Core would refuse for want of an adapter, and keep working while the host is
// disconnected, so the user can still type, decode the bytes the host returned and plan the save
// that will then fail. workspace.filterChanges drops the host watch's changes in folders Core
// hides, by name alone; workspace.searchPresentation groups search results by the paths it is
// sent, and workspace.replaceText replaces in the text it is sent, which Replace All read from
// the host. editor.find searches the text of the editor or the diff side it is sent,
// editor.planTextEdits validates, orders, and normalizes plugin document edit batches strictly
// from payload text, and github.parseRemote reads the GitHub repository out of a marketplace
// source URL.
// build.runEntrypointCandidates orders declarations by root and action using only its payload.
// build.decodeInlineTestResults, build.mergeTestOutcomes, build.projectOptions,
// build.resolveModelInputs and build.resolveTestRunOutcome compute purely from their request
// payloads (inline canonical report validation, test identifier list reduction, team Build
// options document validation, read-only model snapshot projection, and run verdict reduction)
// without touching the filesystem, workspace, network, or processes.
// debug.validateAdapterEndpoint inspects only the host and port in its payload
// without touching the filesystem or workspace state.
// diff.compareTexts compares two texts the host already read or holds on the clipboard.
// git.historyWindow plans history refresh limits, head-displacement extensions, continuation
// deduplication, and selection retention purely from commit identity payloads.
// git.normalizeChangeTargets drops entries strictly below a selected untracked directory
// summary of the same repository purely from payload roots and paths without touching disk,
// workspace state, or processes.
// git.rebasePlanPreview validates interactive rebase drafts and derives step messages and
// startSteps purely from commit and step payloads without touching any repository or process.
// git.workspaceHistoryMerge, git.workspaceRepositorySelection and git.workspaceStatusMerge plan
// over payload data alone; git.workspaceChangeGroups is excluded because Core maps repository
// paths through lithe_workspace::remote_path for remote submodule ancestry.
// keymap.analyzeConflicts, keymap.decodeImport, keymap.evaluateContext, keymap.modifierGestureStep,
// keymap.parseContext, keymap.planImportBindings, keymap.planImportSources, keymap.schemes.reduce
// and keymap.workbenchActions compute purely from their request payloads (static catalogs, context
// compilation/evaluation, gesture state transitions, scheme reduction, import source planning,
// reply decoding and conflict analysis) without touching the filesystem, workspace, network, or
// processes.
// workbench.notifications.reduceReadState reduces per-window notification read metadata purely
// from its payload.
// lsp.activationPolicy evaluates language server startup cooldown and retry caps purely from its
// payload.
// lsp.classifyNavigationTarget classifies physical jump targets purely from its payload.
// lsp.documentPath decodes file URIs for the platform in the request. It needs neither
// a live session nor filesystem access. lsp.references.query and lsp.references.lines
// lay out locations and format supplied text without reading the files.
// plugins.declarative.runPlan, plugins.declarative.discoverTests and plugins.declarative.testPlan
// validate a manifest and expand run/test templates purely from their payloads without touching
// the filesystem, workspace, or processes.
// plugins.hostApi.describe and plugins.hostApi.authorize read only Core's static host-method
// catalog and request payload without touching the filesystem, workspace, or processes.
// plugins.languageServers.stateRetention selects expired per-workspace state directory names
// purely from retention bounds, timestamps, and active names in its payload.
// search.actions matches host-localized action catalog text purely from its payload.
// terminal.parseLinkTarget interprets terminal link text purely from its payload without
// touching the filesystem or workspace state.
// build.configurationPlan, build.decodeConfiguration, build.configurationEditPlan and
// build.decodeConfigurationEdit validate and plan native build configuration payloads purely from
// their arguments without touching the host filesystem or spawning processes.
// toolchains.editConsumerPreferences and toolchains.resolveConsumerPreferences edit or resolve
// inert consumer-scoped tool preferences and symbolic workspace inheritance purely from their
// payloads without filesystem I/O.
// workspace.orderEntries compares sibling names and directory flags purely from its payload
// without touching disk or workspace state.
// workspace.searchTextBatch searches caller-supplied text snapshots purely from its payload
// without touching disk or workspace state.
// toolchains.executableLayoutHome reads the executable path a host looked up and the layouts a
// tool definition declares; it reads no file, so the host's own Core answers it.
// git.classifyMetadataEffects and git.classifyWorkspacePaths read the paths a watch reported and
// the Git directories and repository identifiers the window names; they read no file and start
// no process, so the host's own Core answers them with the platform of the workspace that was
// observed.
//
// Add a command here only after reading its Core handler; a command that touches the workspace
// sent without the binding would read the empty placeholder instead of the host.
var payloadOnlyCommands = map[string]bool{
	"build.configurationEditPlan":             true,
	"build.configurationPlan":                 true,
	"build.decodeConfiguration":               true,
	"build.decodeConfigurationEdit":           true,
	"build.decodeInlineTestResults":           true,
	"build.mergeTestOutcomes":                 true,
	"build.projectOptions":                    true,
	"build.resolveModelInputs":                true,
	"build.resolveTestRunOutcome":             true,
	"build.runEntrypointCandidates":           true,
	"debug.validateAdapterEndpoint":           true,
	"diff.compareSelection":                   true,
	"diff.compareTexts":                       true,
	"document.lifecycle":                      true,
	"document.planSaveBatch":                  true,
	"document.reduceSaveBatch":                true,
	"editor.find":                             true,
	"editor.fileTypeMappings.normalize":       true,
	"editor.fileTypeMappings.resolve":         true,
	"editor.canApplyLineEdit":                 true,
	"editor.lineEdit":                         true,
	"editor.navigationHistory.reduce":         true,
	"editor.parseNavigationInput":             true,
	"editor.planTextEdits":                    true,
	"editor.recent.reduce":                    true,
	"editor.recovery.decide":                  true,
	"git.classifyMetadataEffects":             true,
	"git.classifyWorkspacePaths":              true,
	"git.historyWindow":                       true,
	"git.localExcludePlan":                    true,
	"git.normalizeChangeTargets":              true,
	"git.rebasePlanPreview":                   true,
	"git.rollbackPlan":                        true,
	"git.rollbackTargets":                     true,
	"git.workspaceHistoryMerge":               true,
	"git.workspaceRepositorySelection":        true,
	"git.workspaceStatusMerge":                true,
	"github.parseRemote":                      true,
	"keymap.analyzeConflicts":                 true,
	"keymap.decodeImport":                     true,
	"keymap.evaluateContext":                  true,
	"keymap.modifierGestureStep":              true,
	"keymap.parseContext":                     true,
	"keymap.planImportBindings":               true,
	"keymap.planImportSources":                true,
	"keymap.schemes.reduce":                   true,
	"keymap.workbenchActions":                 true,
	"languages.matchFirstLine":                true,
	"lsp.activationPolicy":                    true,
	"lsp.builtinCompletions":                  true,
	"lsp.builtinHover":                        true,
	"lsp.builtinNavigation":                   true,
	"lsp.documentPath":                        true,
	"plugins.launchPlan":                      true,
	"lsp.applyTextEdits":                      true,
	"lsp.classifyNavigationTarget":            true,
	"lsp.declarationOrUsages":                 true,
	"lsp.documentIdentity":                    true,
	"lsp.documentUri":                         true,
	"lsp.mergeCompletions":                    true,
	"lsp.plainSnippet":                        true,
	"lsp.planWorkspaceEdit":                   true,
	"lsp.problems.query":                      true,
	"lsp.references.lines":                    true,
	"lsp.references.query":                    true,
	"markdown.outline":                        true,
	"plugins.declarative.discoverTests":       true,
	"plugins.declarative.runPlan":             true,
	"plugins.declarative.testPlan":            true,
	"plugins.hostApi.authorize":               true,
	"plugins.hostApi.describe":                true,
	"plugins.languageServers.stateRetention":  true,
	"runConfig.selectContextConfiguration":    true,
	"search.actions":                          true,
	"terminal.parseLinkTarget":                true,
	"plugins.installed.lifecycle":             true,
	"plugins.installed.select":                true,
	"plugins.settings.sourceState":            true,
	"plugins.settings.sourceEdit":             true,
	"plugins.settings.sourceReceipt":          true,
	"runConfig.decideTitleAction":             true,
	"text.decode":                             true,
	"text.encode":                             true,
	"toolchains.editConsumerPreferences":      true,
	"toolchains.executableLayoutHome":         true,
	"toolchains.resolveConsumerPreferences":   true,
	"workbench.notifications.reduceReadState": true,
	"workspace.filterChanges":                 true,
	"workspace.orderEntries":                  true,
	"workspace.replaceText":                   true,
	"workspace.searchPresentation":            true,
	"workspace.searchTextBatch":               true,
}

// RemoteWorkspaceOf is the binding WithRemoteWorkspace put in ctx, nil for a local context.
func RemoteWorkspaceOf(ctx context.Context) *RemoteWorkspace {
	scope, _ := ctx.Value(remoteWorkspaceKey{}).(RemoteWorkspaceConnection)
	return scope.workspace
}

// CapturedConnection returns the operation's attachment to this workspace.
// A context that follows reconnections cannot own a long-lived process.
func (w *RemoteWorkspace) CapturedConnection(ctx context.Context) *RemoteWorkspaceConnection {
	scope, _ := ctx.Value(remoteWorkspaceKey{}).(RemoteWorkspaceConnection)
	if scope.workspace != w || scope.session == nil {
		return nil
	}
	return &scope
}

// remoteWorkspace is the request's remote workspace on the wire (Workspace in the Rust
// protocol).
type remoteWorkspace struct {
	SessionID  string `json:"sessionId"`
	LocalRoot  string `json:"localRoot"`
	RemoteRoot string `json:"remoteRoot"`
}

func remoteWorkspaceRequest(ctx context.Context, command string) (wire *remoteWorkspace, binding *RemoteWorkspace, session *remoteAttachment, err error) {
	scope, _ := ctx.Value(remoteWorkspaceKey{}).(RemoteWorkspaceConnection)
	binding = scope.workspace
	if binding == nil || isSessionAddressedCommand(command) || payloadOnlyCommands[command] || isLanguageSessionCommand(command) || isDebugCommandWithoutWorkspace(command) {
		return nil, nil, nil, nil
	}
	session = binding.session.Load()
	if session == nil || (scope.session != nil && scope.session != session) {
		return nil, nil, nil, &Error{
			Command: command,
			Code:    CodeConnectionClosed,
			Message: "the remote workspace is not connected",
		}
	}
	return &remoteWorkspace{SessionID: session.id, LocalRoot: binding.localRoot, RemoteRoot: binding.remoteRoot}, binding, session, nil
}

// Debug reducers address the debug session by ID or consume explicit facts.
// Creation binds the workspace. The launch planners use its path namespace.
func isDebugCommandWithoutWorkspace(command string) bool {
	switch command {
	case "debug.createSession", "debug.adapters.executablePlan", "debug.adapters.startArguments":
		return false
	default:
		return strings.HasPrefix(command, "debug.")
	}
}

// lspSessionLifecycleCommands are the runtime lsp.* commands that tear down or drain an
// existing Core-owned session addressed by its sessionId. They stay usable after a remote
// workspace binding detaches, so a lost connection cannot strand a running server. Active
// session operations (document sync, requests, build/VCS/toolchain calls) still require the
// binding and fail with CodeConnectionClosed after it detaches.
var lspSessionLifecycleCommands = map[string]bool{
	"lsp.stopServer":        true,
	"lsp.destroyServer":     true,
	"lsp.waitEvents":        true,
	"lsp.pollEvents":        true,
	"lsp.cancelOperation":   true,
	"lsp.hostResponse":      true,
	"lsp.applyEditResponse": true,
}

func isSessionAddressedCommand(command string) bool {
	return strings.HasPrefix(command, "remote.") || lspSessionLifecycleCommands[command]
}

// The registry already owns the host and path mapping of each language
// session. Sending the window's current binding would reject these calls on
// disconnect and could redirect pending work to a replacement session.
func isLanguageSessionCommand(command string) bool {
	switch command {
	case "lsp.applyEditResponse", "lsp.buildRequest", "lsp.cancelOperation",
		"lsp.closeDocument", "lsp.destroyServer", "lsp.functionRequest",
		"lsp.hostNotify", "lsp.hostResponse", "lsp.pluginServerNotify",
		"lsp.pluginServerRequest", "lsp.request", "lsp.saveDocument",
		"lsp.setDetailedDiagnostics", "lsp.stopServer", "lsp.syncDocument",
		"lsp.toolchainRequest", "lsp.updateWorkspaceConfiguration",
		"lsp.vcsRequest", "lsp.waitEvents":
		return true
	default:
		return false
	}
}

// remoteWorkspaceAnswered detaches session from binding when the request failed because its
// connection closed, and tells the binding's owner once.
func remoteWorkspaceAnswered(binding *RemoteWorkspace, session *remoteAttachment, err error) {
	if binding == nil || session == nil {
		return
	}
	var coreErr *Error
	if !errors.As(err, &coreErr) || coreErr.Code != CodeConnectionClosed {
		return
	}
	if binding.session.CompareAndSwap(session, nil) {
		session.cancel()
		if binding.lost != nil {
			binding.lost(session.id)
		}
	}
}
