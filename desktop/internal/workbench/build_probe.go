package workbench

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
)

// maxConcurrentBuildToolProbes bounds simultaneous native version checks
// started through probeBuildTool across sibling build roots and windows.
const maxConcurrentBuildToolProbes = 4

type buildToolProbeFunc func(ctx context.Context, executable string, arguments []string, workingDirectory string, environment map[string]string) (string, error)

type buildProbeEnvEntry struct {
	key   string
	value string
}

type activeBuildToolProbe struct {
	executableKey string
	arguments     []string
	workingDirKey string
	environment   []buildProbeEnvEntry
	done          chan struct{}
	output        string
	err           error
	canceled      bool
}

type buildToolProbePool struct {
	start           buildToolProbeFunc
	caseInsensitive bool

	mu      sync.Mutex
	active  [maxConcurrentBuildToolProbes]*activeBuildToolProbe
	changed chan struct{}
}

var defaultBuildToolProbePool = &buildToolProbePool{
	start:           runBuildToolProbe,
	caseInsensitive: runtime.GOOS == "windows",
}

func normalizeBuildProbePath(path string, caseInsensitive bool) string {
	if path == "" {
		return ""
	}
	cleaned := filepath.Clean(path)
	if caseInsensitive {
		return strings.ToLower(cleaned)
	}
	return cleaned
}

func canonicalBuildProbeEnv(environment map[string]string, caseInsensitive bool) ([]buildProbeEnvEntry, map[string]string) {
	if len(environment) == 0 {
		return nil, nil
	}
	cloned := maps.Clone(environment)
	rawKeys := make([]string, 0, len(environment))
	for k := range environment {
		rawKeys = append(rawKeys, k)
	}
	slices.Sort(rawKeys)
	if !caseInsensitive {
		entries := make([]buildProbeEnvEntry, len(rawKeys))
		for i, k := range rawKeys {
			entries[i] = buildProbeEnvEntry{key: k, value: environment[k]}
		}
		return entries, cloned
	}
	// Match buildprocess.mergeEnvironmentEntries: uppercase key folding and
	// last sorted key wins when an input map carries case-duplicate keys.
	folded := make(map[string]string, len(rawKeys))
	for _, k := range rawKeys {
		folded[strings.ToUpper(k)] = environment[k]
	}
	upperKeys := make([]string, 0, len(folded))
	for k := range folded {
		upperKeys = append(upperKeys, k)
	}
	slices.Sort(upperKeys)
	entries := make([]buildProbeEnvEntry, len(upperKeys))
	for i, k := range upperKeys {
		entries[i] = buildProbeEnvEntry{key: k, value: folded[k]}
	}
	return entries, cloned
}

// run shares only identical in-flight build-tool version probes (matching
// executable, ordered arguments, working directory, and environment). Queueing
// for a free slot does not consume buildToolProbeTimeout. The initiating caller
// owns the child process; if it cancels or panics, surviving waiters elect a
// new owner without treating the canceled run as a probe failure.
func (p *buildToolProbePool) run(ctx context.Context, executable string, arguments []string, workingDirectory string, environment map[string]string) (string, error) {
	execKey := normalizeBuildProbePath(executable, p.caseInsensitive)
	dirKey := normalizeBuildProbePath(workingDirectory, p.caseInsensitive)
	args := slices.Clone(arguments)
	envKey, envCopy := canonicalBuildProbeEnv(environment, p.caseInsensitive)

	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		p.mu.Lock()
		free := -1
		var match *activeBuildToolProbe
		for i, current := range p.active {
			if current == nil {
				free = i
			} else if current.executableKey == execKey &&
				current.workingDirKey == dirKey &&
				slices.Equal(current.arguments, args) &&
				slices.Equal(current.environment, envKey) {
				match = current
				break
			}
		}
		if match != nil {
			p.mu.Unlock()
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-match.done:
				if match.canceled {
					continue
				}
				return match.output, match.err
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
				return "", ctx.Err()
			case <-changed:
				continue
			}
		}
		call := &activeBuildToolProbe{
			executableKey: execKey,
			arguments:     args,
			workingDirKey: dirKey,
			environment:   envKey,
			done:          make(chan struct{}),
		}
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
			call.output, call.err = p.start(ctx, executable, args, workingDirectory, envCopy)
			completed = true
		}()
		return call.output, call.err
	}
}

func runBuildToolProbe(ctx context.Context, executable string, arguments []string, workingDirectory string, environment map[string]string) (string, error) {
	probeCtx, cancel := context.WithTimeout(ctx, buildToolProbeTimeout)
	defer cancel()
	output, waitErr := captureBuildProcess(probeCtx, executable, arguments, workingDirectory, environment, false, nil)
	if waitErr != nil {
		if errors.Is(probeCtx.Err(), context.DeadlineExceeded) && ctx.Err() == nil {
			return "", fmt.Errorf("version check timed out after %s: %w", buildToolProbeTimeout, waitErr)
		}
		return "", waitErr
	}
	return output.combined, nil
}
