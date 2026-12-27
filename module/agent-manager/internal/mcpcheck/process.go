package mcpcheck

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/buildprocess"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

const (
	maxStderr = 8 << 10
	// exitGrace is how long a server may take to end once its input is closed, endTimeout how long
	// its processes may take to end once they are killed.
	exitGrace  = time.Second
	endTimeout = 5 * time.Second
)

// processChannel talks to a server over its standard input and output.
type processChannel struct {
	input    *os.File
	incoming chan received
}

type received struct {
	message
	err error
}

func (c *processChannel) send(_ context.Context, sent message) error {
	data, err := json.Marshal(sent)
	if err != nil {
		return errInvalid
	}
	if _, err := c.input.Write(append(data, '\n')); err != nil {
		return errEnded
	}
	return nil
}

func (c *processChannel) receive(ctx context.Context) (message, error) {
	select {
	case got, ok := <-c.incoming:
		if !ok {
			return message{}, errEnded
		}
		return got.message, got.err
	case <-ctx.Done():
		return message{}, ctx.Err()
	}
}

// read passes the messages in output on until it ends. Servers print other lines too.
func (c *processChannel) read(ctx context.Context, output *io.PipeReader) {
	defer close(c.incoming)
	// Closed, the pipe takes what else the server writes without anyone reading it.
	defer output.Close()
	pass := func(next received) bool {
		select {
		case c.incoming <- next:
			return true
		case <-ctx.Done():
			return false
		}
	}
	lines := bufio.NewScanner(output)
	lines.Buffer(nil, maxMessage)
	for lines.Scan() {
		line := strings.TrimSpace(lines.Text())
		if !strings.HasPrefix(line, "{") && !strings.HasPrefix(line, "[") {
			continue
		}
		messages, _ := readMessages([]byte(line))
		for _, next := range messages {
			if !pass(received{message: next}) {
				return
			}
		}
	}
	if errors.Is(lines.Err(), bufio.ErrTooLong) {
		pass(received{err: errInvalid})
	}
}

// tail keeps the end of what is written to it.
type tail struct {
	mu   sync.Mutex
	kept []byte
	cut  bool
}

func (t *tail) add(text string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.kept = append(t.kept, text...)
	if extra := len(t.kept) - maxStderr; extra > 0 {
		t.kept, t.cut = slices.Delete(t.kept, 0, extra), true
	}
}

func (r *Report) checkProcess(ctx context.Context, server Server, budgets Budgets, started func(pid int)) {
	startup, done := context.WithTimeout(ctx, budgets.Startup)
	defer done()
	program := findProgram(server.Command, server.Directory, server.Environment)
	if program == "" {
		r.fail(agents.ServerCheckStartFailed, stepStart, reasonNotFound)
		return
	}
	stdin, input, err := os.Pipe()
	if err != nil {
		r.fail(agents.ServerCheckStartFailed, stepStart, reasonRefused)
		return
	}
	defer input.Close()
	output, written := io.Pipe()
	var stderr tail
	process, err := buildprocess.Start(ctx, buildprocess.Spec{
		Executable: program, Arguments: server.Args, WorkingDirectory: server.Directory, Environment: server.Environment, Stdin: stdin,
	}, func(stream buildprocess.Stream, text string) {
		if stream == buildprocess.Stdout {
			_, _ = io.WriteString(written, text)
		} else {
			stderr.add(text)
		}
	})
	_ = stdin.Close()
	if err != nil {
		r.fail(agents.ServerCheckStartFailed, stepStart, reasonRefused)
		return
	}
	started(process.Pid())
	ended := make(chan error, 1)
	go func() {
		err := process.Wait()
		_ = written.Close()
		ended <- err
	}()
	reading, stopReading := context.WithCancel(ctx)
	defer stopReading()
	with := &processChannel{input: input, incoming: make(chan received)}
	go with.read(reading, output)

	if r.open(startup, with, func(string) {}) {
		call, done := context.WithTimeout(ctx, budgets.Call)
		r.list(call, with)
		done()
	}

	_ = input.Close()
	stopReading()
	select {
	case err = <-ended:
	case <-time.After(exitGrace):
		process.Kill()
		select {
		case err = <-ended:
		case <-time.After(endTimeout):
			r.CleanupFailed = true
		}
	}
	if r.Result == agents.ServerCheckExited && !r.CleanupFailed {
		r.ExitCode = exitCode(err)
	}
	stderr.mu.Lock()
	r.Stderr, r.StderrCut = slices.Clone(stderr.kept), stderr.cut
	stderr.mu.Unlock()
}

// exitCode is what a process ended with, nil when it was killed.
func exitCode(err error) *int64 {
	var code int64
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		code = int64(exit.ExitCode())
	}
	if code < 0 || err != nil && exit == nil {
		return nil
	}
	return &code
}

// findProgram is the file command names: a path from directory, or a name on the PATH of the
// server's environment.
func findProgram(command, directory string, environment map[string]string) string {
	windows := runtime.GOOS == "windows"
	variable := func(name string) string {
		for key, value := range environment {
			if key == name || windows && strings.EqualFold(key, name) {
				return value
			}
		}
		return os.Getenv(name)
	}
	command = strings.TrimSpace(command)
	if command == "" {
		return ""
	}
	var candidates []string
	switch {
	case filepath.IsAbs(command):
		candidates = []string{command}
	case strings.ContainsRune(command, '/') || strings.ContainsRune(command, filepath.Separator):
		candidates = []string{filepath.Join(directory, command)}
	default:
		for _, entry := range filepath.SplitList(variable("PATH")) {
			if entry != "" {
				candidates = append(candidates, filepath.Join(entry, command))
			}
		}
	}
	extensions := []string{""}
	if windows {
		extensions = strings.Split(strings.ToLower(firstOf(variable("PATHEXT"), ".COM;.EXE;.BAT;.CMD")), ";")
		for _, extension := range extensions {
			if extension != "" && strings.HasSuffix(strings.ToLower(command), extension) {
				extensions = []string{""}
				break
			}
		}
	}
	for _, candidate := range candidates {
		for _, extension := range extensions {
			if info, err := os.Stat(candidate + extension); err == nil && info.Mode().IsRegular() {
				return candidate + extension
			}
		}
	}
	return ""
}
