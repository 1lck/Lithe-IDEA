//go:build !windows

package loginenv

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/atomicfile"
	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
)

var errIncompleteLoginEnv = errors.New("login shell environment output missing delimiters")

const (
	// coldStartTimeout bounds the first start, which has no cached PATH: a profile that waits on
	// input or runs slowly must not keep the window from opening. refreshTimeout bounds every
	// other read, which runs in the background.
	coldStartTimeout = 3 * time.Second
	refreshTimeout   = 10 * time.Second
)

// Activate applies the login shell's PATH to this process. Call it at startup, before Core starts
// threads that read the environment. It returns the cache update to run afterwards, or nil.
func Activate() func() error {
	return ActivateWithLogger(nil)
}

// ActivateWithLogger applies the login shell's PATH to this process and records
// app.shell.environment spans through emitter for cold-start and background refresh reads.
func ActivateWithLogger(emitter coreapi.LogEmitter) func() error {
	origPath, hadOrigPath := os.LookupEnv("PATH")
	mu.Lock()
	activated = true
	pathModified = false
	inheritedPath = origPath
	hasInheritedPath = hadOrigPath
	mu.Unlock()
	if os.Getenv(SkipVariable) != "" {
		return nil
	}
	cache := cachePath()
	var cached string
	if cache != "" {
		if data, err := os.ReadFile(cache); err == nil {
			cached = strings.TrimSpace(string(data))
		}
	}
	if cached != "" {
		if os.Setenv("PATH", mergedPath(cached, origPath)) == nil {
			mu.Lock()
			pathModified = true
			mu.Unlock()
		}
		return func() error {
			// This process keeps the PATH it started with; the next launch takes the new one.
			if values := captureLoginEnvironment(context.Background(), emitter, sourceRefresh, refreshTimeout); values != nil {
				remember(values)
				return writeCache(cache, values["PATH"])
			}
			return nil
		}
	}
	values := captureLoginEnvironment(context.Background(), emitter, sourceStartup, coldStartTimeout)
	if values == nil {
		return nil
	}
	remember(values)
	if path := values["PATH"]; path != "" {
		if os.Setenv("PATH", mergedPath(path, origPath)) == nil {
			mu.Lock()
			pathModified = true
			mu.Unlock()
		}
		return func() error { return writeCache(cache, path) }
	}
	return nil
}

// captureLoginEnvironment starts the user's shell as an interactive login shell and returns its
// environment, or nil when it fails or does not finish within timeout. A shell that runs too long
// is ended with every job its profile left in its process group.
//
// The shell gets its own session. In the session of a terminal Lithe was started from, an
// interactive shell outside the foreground process group is stopped as soon as it asks for that
// terminal, and would stay so until the timeout.
func captureLoginEnvironment(ctx context.Context, emitter coreapi.LogEmitter, source string, timeout time.Duration) map[string]string {
	shell := os.Getenv("SHELL")
	if !strings.HasPrefix(shell, "/") {
		shell = "/bin/zsh"
	}
	span := coreapi.StartLogSpan(ctx, emitter, spanEventShellEnvironment, coreapi.LevelInfo, coreapi.LevelWarn, map[string]any{
		"shell":  coreapi.LogTokenField(filepath.Base(shell), "shell"),
		"source": source,
	})
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	command := exec.CommandContext(runCtx, shell, "-ilc", "printf '"+marker+"'; /usr/bin/env -0; printf '"+marker+"'")
	command.Env = append(RestoreInheritedPath(os.Environ()), SkipVariable+"=1")
	command.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	command.Cancel = func() error {
		if command.Process == nil {
			return nil
		}
		return syscall.Kill(-command.Process.Pid, syscall.SIGKILL)
	}
	command.WaitDelay = time.Second
	var output bytes.Buffer
	command.Stdout = &output
	// Both markers prove the output is complete, whatever the shell's exit status.
	runErr := command.Run()
	if runCtx.Err() != nil {
		span.Fail(runCtx.Err(), nil)
		return nil
	}
	values := parse(output.Bytes())
	if values == nil {
		if runErr == nil {
			runErr = errIncompleteLoginEnv
		}
		span.Fail(runErr, nil)
		return nil
	}
	span.Finish(map[string]any{"variables": len(values)})
	return values
}

// cachePath is where the login PATH is cached: <user cache>/Lithe/login-path.
func cachePath() string {
	base, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(base, "Lithe", "login-path")
}

// writeCache replaces the cached PATH through a temporary file, so a reader never sees half of it.
func writeCache(path, value string) error {
	if path == "" || value == "" {
		return nil
	}
	return atomicfile.Write(path, []byte(value+"\n"), 0o600)
}
