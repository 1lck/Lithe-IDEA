//go:build windows

package localshell

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/1lck/Lithe-IDEA/desktop/internal/processledger"
)

// setConsoleCtrlHandler is kernel32!SetConsoleCtrlHandler. x/sys does not wrap
// it, and only the HandlerRoutine == NULL form is needed here.
var setConsoleCtrlHandler = windows.NewLazySystemDLL("kernel32.dll").NewProc("SetConsoleCtrlHandler")

// restoreCtrlC clears a Ctrl+C-ignored state inherited from whatever started the
// program. A process created with CREATE_NEW_PROCESS_GROUP, or by one that
// ignores Ctrl+C, carries that state into every child, and a console program
// hosted by a pseudo console then never receives the user's interrupt. This
// program has no console of its own where the state could mean anything, so
// clearing it before the console host starts keeps local shells behaving as
// they do in a terminal started from the desktop, whichever launcher, script or
// updater started the IDE.
func restoreCtrlC() error {
	if r, _, err := setConsoleCtrlHandler.Call(0, 0); r == 0 { // NULL, FALSE
		return fmt.Errorf("localshell: restoring Ctrl+C: %w", err)
	}
	return nil
}

// startBackend runs the shell on a ConPTY: Windows' pseudo-console, which turns
// a console program's screen into the same escape-sequence stream a Unix pty
// carries, so the terminal view needs no Windows special case. It is the
// ConPTY this build carries when that one works, else the inbox one (see
// createPseudoConsole).
func startBackend(config Config) (backend, error) {
	if err := restoreCtrlC(); err != nil {
		return backend{}, err
	}
	program := config.Shell
	if program == "" {
		program = defaultShell()
	}
	environment := userEnvironment()
	if distro, ok := WSLDistro(program); ok {
		var err error
		if program, config, err = prepareWSL(config, distro, environmentValue(environment, "WSLENV")); err != nil {
			return backend{}, err
		}
	} else {
		config = integrateWindowsShell(config, program, environmentValue(environment, "PROMPT"))
	}

	var inRead, inWrite, outRead, outWrite windows.Handle
	if err := windows.CreatePipe(&inRead, &inWrite, nil, 0); err != nil {
		return backend{}, fmt.Errorf("localshell: input pipe: %w", err)
	}
	if err := windows.CreatePipe(&outRead, &outWrite, nil, 0); err != nil {
		windows.CloseHandle(inRead)
		windows.CloseHandle(inWrite)
		return backend{}, fmt.Errorf("localshell: output pipe: %w", err)
	}
	size := windows.Coord{X: int16(max(config.Cols, 1)), Y: int16(max(config.Rows, 1))}
	console, consoleBackend, err := createPseudoConsole(size, inRead, outWrite, config.Degraded)
	if err != nil {
		for _, handle := range []windows.Handle{inRead, inWrite, outRead, outWrite} {
			windows.CloseHandle(handle)
		}
		return backend{}, fmt.Errorf("localshell: pseudo console (needs Windows 10 1809 or newer): %w", err)
	}
	// The console holds its own references to its ends of the pipes.
	windows.CloseHandle(inRead)
	windows.CloseHandle(outWrite)

	attributes, err := windows.NewProcThreadAttributeList(1)
	if err != nil {
		consoleBackend.close(console)
		windows.CloseHandle(inWrite)
		windows.CloseHandle(outRead)
		return backend{}, err
	}
	fail := func(err error) (backend, error) {
		attributes.Delete()
		consoleBackend.close(console)
		windows.CloseHandle(inWrite)
		windows.CloseHandle(outRead)
		return backend{}, err
	}
	if err := attributes.Update(windows.PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE, *(*unsafe.Pointer)(unsafe.Pointer(&console)), unsafe.Sizeof(console)); err != nil {
		return fail(err)
	}
	startup := windows.StartupInfoEx{ProcThreadAttributeList: attributes.List()}
	startup.StartupInfo.Cb = uint32(unsafe.Sizeof(startup))
	// Say that the standard handles are none. Left alone, a shell started from a
	// process whose own handles are redirected (a program run from a pipe or a
	// log file, as every test is) inherits them and talks to those instead of
	// the pseudo console, which then shows nothing.
	startup.StartupInfo.Flags |= windows.STARTF_USESTDHANDLES

	cmdLine := config.RawCommandLine
	if cmdLine == "" {
		cmdLine = windows.ComposeCommandLine(append([]string{program}, config.Args...))
	}
	commandLine, err := windows.UTF16PtrFromString(cmdLine)
	if err != nil {
		return fail(err)
	}
	dir := config.Dir
	if dir == "" {
		dir, _ = os.UserHomeDir()
	}
	var directory *uint16
	if dir != "" {
		if directory, err = windows.UTF16PtrFromString(dir); err != nil {
			return fail(err)
		}
	}
	for _, name := range config.Unset {
		// Windows environment names are case-insensitive.
		filtered := environment[:0]
		for _, inherited := range environment {
			key, _, _ := strings.Cut(inherited, "=")
			if !strings.EqualFold(key, name) {
				filtered = append(filtered, inherited)
			}
		}
		environment = filtered
	}
	for _, entry := range append([]string{"TERM=xterm-256color", "COLORTERM=truecolor"}, config.Env...) {
		key, _, _ := strings.Cut(entry, "=")
		// Windows environment names are case-insensitive. An overridden PROMPT
		// must replace the inherited entry, rather than create ambiguous twins.
		filtered := environment[:0]
		for _, inherited := range environment {
			name, _, _ := strings.Cut(inherited, "=")
			if !strings.EqualFold(name, key) {
				filtered = append(filtered, inherited)
			}
		}
		environment = append(filtered, entry)
	}
	block, err := environmentBlock(environment)
	if err != nil {
		return fail(err)
	}
	var process windows.ProcessInformation
	if err := windows.CreateProcess(nil, commandLine, nil, nil, false,
		windows.EXTENDED_STARTUPINFO_PRESENT|windows.CREATE_UNICODE_ENVIRONMENT,
		&block[0], directory, &startup.StartupInfo, &process); err != nil {
		return fail(fmt.Errorf("localshell: start %s: %w", program, err))
	}
	windows.CloseHandle(process.Thread)
	attributes.Delete()
	// A terminal's shell is recorded until it ends, so a leftover can be offered for ending at start-up.
	untrack := processledger.Track(processledger.KindTerminal, int(process.ProcessId))

	output := os.NewFile(uintptr(outRead), "conpty-out")
	input := os.NewFile(uintptr(inWrite), "conpty-in")
	var reader io.Reader = output
	var closeReader func()
	if needsLegacyPSReadLineColorFix(consoleBackend.passthrough, program, windowsBuildNumber()) {
		// Only PowerShell's own line editor gets its colors rewritten: while it runs a
		// program, that program's gray-on-black is its own choice. A console has no
		// foreground group to ask, so a running child is what tells them apart.
		filter := newPSReadLineColorFilter(output, func() bool { return !hasChildProcess(process.ProcessId) })
		reader, closeReader = filter, filter.Close
	}
	var consoleMu sync.Mutex
	consoleClosed := false
	closeConsole := func() {
		consoleMu.Lock()
		if consoleClosed {
			consoleMu.Unlock()
			return
		}
		// Wait for any in-flight resize before releasing the console, then
		// prevent queued resizes from using its handle while it closes.
		consoleClosed = true
		consoleMu.Unlock()
		consoleBackend.close(console)
	}
	return backend{
		io: &consoleIO{reader: reader, closeReader: closeReader, output: output, input: input, closeConsole: closeConsole},
		resize: func(cols, rows int) {
			consoleMu.Lock()
			defer consoleMu.Unlock()
			if !consoleClosed {
				_ = consoleBackend.resize(console, windows.Coord{X: int16(cols), Y: int16(rows)})
			}
		},
		wait: func() (int, error) {
			defer windows.CloseHandle(process.Process)
			event, err := windows.WaitForSingleObject(process.Process, windows.INFINITE)
			untrack()
			if err != nil || event != windows.WAIT_OBJECT_0 {
				return 0, errors.New("localshell: waiting for the shell failed")
			}
			// The console keeps its output pipe open after the program is gone;
			// closing it is what gives the reader its end of file. It can block
			// until the output is drained, so it runs beside the reader.
			go closeConsole()
			var code uint32
			if err := windows.GetExitCodeProcess(process.Process, &code); err != nil {
				return 0, err
			}
			if code == 1 || code == 0xC000013A { // terminated by Close, or by Ctrl+C
				return 0, nil
			}
			return int(code), nil
		},
		hangup: func() { _ = windows.TerminateProcess(process.Process, 1) },
		kill:   func() { _ = windows.TerminateProcess(process.Process, 1) },
		// A console has no foreground process group to ask: the shell is busy
		// while it has a child. A WSL distribution's programs are not Windows
		// processes, so a WSL terminal always reads as idle.
		busy: func() bool { return hasChildProcess(process.ProcessId) },
		pid:  int(process.ProcessId),
	}, nil
}

// hasChildProcess reports whether a running process names parent as its parent.
// A snapshot that cannot be taken answers false.
func hasChildProcess(parent uint32) bool {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(snapshot)
	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	for err = windows.Process32First(snapshot, &entry); err == nil; err = windows.Process32Next(snapshot, &entry) {
		if entry.ParentProcessID == parent && entry.ProcessID != parent {
			return true
		}
	}
	return false
}

// consoleIO is the two pipe ends of a pseudo console as one stream. reader is the output
// pipe, or a filter over it that closeReader stops.
type consoleIO struct {
	reader        io.Reader
	closeReader   func()
	output, input *os.File
	closeConsole  func()
}

func (stream *consoleIO) Read(p []byte) (int, error)  { return stream.reader.Read(p) }
func (stream *consoleIO) Write(p []byte) (int, error) { return stream.input.Write(p) }

// Close ends the console first: it can wait for the output pipe to be drained,
// so it runs beside the closing of the pipes rather than before.
func (stream *consoleIO) Close() error {
	go stream.closeConsole()
	if stream.closeReader != nil {
		stream.closeReader()
	}
	_ = stream.input.Close()
	return stream.output.Close()
}

// defaultShell is PowerShell when it is installed, else the command interpreter.
// A PowerShell 7 from the Microsoft Store is not on the PATH of a process that
// was not given its alias directory, so it is looked for where the Store puts
// it, before Windows PowerShell is.
func defaultShell() string {
	candidates := append(append([]string{"pwsh.exe"}, storePowerShell()...), "powershell.exe")
	for _, name := range candidates {
		if path, err := exec.LookPath(name); err == nil {
			return path
		}
	}
	if comspec := os.Getenv("COMSPEC"); comspec != "" {
		return comspec
	}
	return "cmd.exe"
}

// userEnvironment is the environment a program started from the desktop gets now: the
// system's and the user's variables as the registry holds them at this moment, which is
// also what a new tab gets in Windows Terminal. The environment this process inherited is a
// snapshot from its own start, so a folder an installer has since added to Path, or a
// variable set in System Properties, would not reach a new local shell until the IDE
// restarted. Rebuilding it for every shell is what lets a new terminal see them; a shell
// already running keeps its own, as anywhere else. Should Windows not build the block, the
// inherited environment still works. What the IDE wants a shell to have it passes in
// Config.Env, which is applied on top.
func userEnvironment() []string {
	var token windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_QUERY|windows.TOKEN_DUPLICATE|windows.TOKEN_IMPERSONATE, &token); err == nil {
		defer token.Close()
		if environment, err := token.Environ(false); err == nil {
			return environment
		}
	}
	return os.Environ()
}

// environmentValue is the value of name in environment, compared without case as Windows
// does, or empty when it is not set.
func environmentValue(environment []string, name string) string {
	for _, entry := range environment {
		if key, value, ok := strings.Cut(entry, "="); ok && strings.EqualFold(key, name) {
			return value
		}
	}
	return ""
}

// environmentBlock is the UTF-16, double-NUL-terminated block CreateProcess takes.
func environmentBlock(environment []string) ([]uint16, error) {
	var block []uint16
	for _, entry := range environment {
		if strings.IndexByte(entry, 0) >= 0 {
			return nil, errors.New("localshell: environment entry contains NUL")
		}
		encoded, err := windows.UTF16FromString(entry)
		if err != nil {
			return nil, err
		}
		block = append(block, encoded...) // each entry already ends with its NUL
	}
	return append(block, 0), nil
}
