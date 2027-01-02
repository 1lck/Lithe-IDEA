package toolchain

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/buildprocess"
)

// probeTimeout bounds one version probe. Core's version rule reads bounded
// output; a tool that hangs must not hold the settings page or a run.
const probeTimeout = 5 * time.Second

// A newly unpacked runtime may need a platform first-launch check. Give
// only managed installations extra time, preserving caller cancellation
// and the short budget for system tools and workspace commands.
const managedProbeTimeout = 15 * time.Second

func (w *workspace) probeVersion(ctx context.Context, executable string, arguments []string, managedHomes []string) (string, int, error) {
	timeout := probeTimeout
	for _, home := range managedHomes {
		if w.insidePath(home, executable) {
			if actual, err := canonicalPath(executable); err == nil && w.insidePath(home, actual) {
				timeout = managedProbeTimeout
			}
			break
		}
	}
	bounded, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	shared, _ := ctx.Value(sharedProbesKey{}).(*sharedProbes)
	if shared == nil {
		return w.probe(bounded, executable, arguments)
	}
	key := probeExecutableKey(executable, !w.caseSensitive) + "\x00" + strings.Join(arguments, "\x00")
	if answer, ok := shared.load(key); ok {
		return answer.output, answer.code, nil
	}
	output, code, err := w.probe(bounded, executable, arguments)
	if err == nil {
		shared.store(key, probeAnswer{output: output, code: code})
	}
	return output, code, err
}

type sharedProbesKey struct{}

type probeAnswer struct {
	output string
	code   int
}

// sharedProbes holds the version answers of one operation. Nothing outlives the
// operation's context, so a shim whose answer depends on the environment is asked
// again by the next one. Failed and cancelled probes are not kept.
type sharedProbes struct {
	mu      sync.Mutex
	answers map[string]probeAnswer
}

func (s *sharedProbes) load(key string) (probeAnswer, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	answer, ok := s.answers[key]
	return answer, ok
}

func (s *sharedProbes) store(key string, answer probeAnswer) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.answers[key] = answer
}

// ShareProbes returns a context in which every Load and Resolve runs a version
// command at most once per executable. Use it for one operation that resolves
// tools several times, such as a language-server start.
func ShareProbes(ctx context.Context) context.Context {
	if ctx.Value(sharedProbesKey{}) != nil {
		return ctx
	}
	return context.WithValue(ctx, sharedProbesKey{}, &sharedProbes{answers: make(map[string]probeAnswer)})
}

// probeOutputLimit keeps a talkative tool inside Core's 128 KiB probe budget.
const probeOutputLimit = 128 << 10

// All native discovery requests share the process budget, including sibling
// build roots. Each caller checks workspace trust before reaching this pool.
const maxConcurrentProbes = 4

var defaultProbe = (&probePool{
	start: func(ctx context.Context, executable string, arguments []string) (string, int, error) {
		return runProbe(ctx, executable, arguments, "")
	},
	caseInsensitive: runtime.GOOS == "windows",
}).run

type probePool struct {
	start           ProbeFunc
	caseInsensitive bool

	mu      sync.Mutex
	active  [maxConcurrentProbes]*activeProbe
	changed chan struct{}
}

type activeProbe struct {
	key       string
	arguments []string
	done      chan struct{}
	output    string
	code      int
	err       error
	canceled  bool
}

func probeExecutableKey(executable string, caseInsensitive bool) string {
	if executable == "" {
		return ""
	}
	cleaned := filepath.Clean(executable)
	if caseInsensitive {
		return strings.ToLower(cleaned)
	}
	return cleaned
}

// run shares only identical in-flight native commands. The initiating caller
// owns the process. If it cancels, surviving callers elect a new owner.
func (p *probePool) run(ctx context.Context, executable string, arguments []string) (string, int, error) {
	key := probeExecutableKey(executable, p.caseInsensitive)
	args := slices.Clone(arguments)
	for {
		if err := ctx.Err(); err != nil {
			return "", -1, err
		}
		p.mu.Lock()
		free := -1
		var match *activeProbe
		for i, current := range p.active {
			if current == nil {
				free = i
			} else if current.key == key && slices.Equal(current.arguments, args) {
				match = current
				break
			}
		}
		if match != nil {
			p.mu.Unlock()
			select {
			case <-ctx.Done():
				return "", -1, ctx.Err()
			case <-match.done:
				if match.canceled {
					continue
				}
				return match.output, match.code, match.err
			}
		}
		if free < 0 {
			if p.changed == nil {
				p.changed = make(chan struct{})
			}
			changed := p.changed
			p.mu.Unlock()
			select {
			case <-ctx.Done():
				return "", -1, ctx.Err()
			case <-changed:
				continue
			}
		}
		call := &activeProbe{key: key, arguments: args, done: make(chan struct{})}
		p.active[free] = call
		p.mu.Unlock()

		completed := false
		deferRelease := func() {
			call.canceled = !completed || ctx.Err() != nil
			p.mu.Lock()
			p.active[free] = nil
			close(call.done)
			if p.changed != nil {
				close(p.changed)
				p.changed = nil
			}
			p.mu.Unlock()
		}
		func() {
			defer deferRelease()
			call.output, call.code, call.err = p.start(ctx, executable, args)
			completed = true
		}()
		return call.output, call.code, call.err
	}
}

// runProbe starts one host-owned process, passes no shell and returns a bounded
// combined output. The process tree is reclaimed by buildprocess on every path.
func runProbe(ctx context.Context, executable string, arguments []string, workingDirectory string) (string, int, error) {
	if ctx.Err() != nil {
		return "", -1, ctx.Err()
	}
	var output strings.Builder
	var mu sync.Mutex
	process, err := buildprocess.Start(ctx, buildprocess.Spec{
		Executable:       executable,
		Arguments:        arguments,
		WorkingDirectory: workingDirectory,
	}, func(_ buildprocess.Stream, text string) {
		mu.Lock()
		if output.Len() < probeOutputLimit {
			remaining := probeOutputLimit - output.Len()
			if len(text) > remaining {
				text = text[:remaining]
			}
			output.WriteString(text)
		}
		mu.Unlock()
	})
	if err != nil {
		return "", -1, err
	}
	if ctx.Err() != nil {
		process.Stop()
	}
	waitErr := process.Wait()
	mu.Lock()
	result := output.String()
	mu.Unlock()
	code := 0
	if waitErr != nil {
		var exit *exec.ExitError
		if errors.As(waitErr, &exit) {
			code = exit.ExitCode()
		} else if ctx.Err() != nil {
			return "", -1, ctx.Err()
		} else {
			return "", -1, waitErr
		}
	}
	return result, code, nil
}
