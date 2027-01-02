package workbench

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/buildprocess"
	"github.com/1lck/Lithe-IDEA/desktop/internal/filelock"
	"github.com/1lck/Lithe-IDEA/desktop/internal/marketplace"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginruntime"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
)

func (s settingsLanguageServers) projectRoot() string {
	if root := s.app.toolchainRoot.Load(); root != nil {
		return *root
	}
	return ""
}

// Only the pinned catalog can request a probe. Prefer the version already known to
// the project toolchain resolver. Run PATH probes outside the workspace.
func (s settingsLanguageServers) matchToolchains(ctx context.Context, catalog marketplace.ServerCatalog) {
	workspace := s.projectRoot()
	// Alternatives may share the same probe. Keep one result for this catalog load.
	versions := make(map[string]string)
	for _, offers := range catalog {
		for i, offer := range offers {
			if len(offer.Probe) > 0 {
				key := strings.Join(offer.Probe, "\x00")
				if _, ok := versions[key]; !ok {
					versions[key] = s.toolVersion(ctx, workspace, offer.Probe)
				}
				offers[i].ToolVersion = versions[key]
			}
			if slices.ContainsFunc(offer.Arguments, func(arg string) bool { return strings.Contains(arg, "{state}") }) {
				for j := range offer.Releases {
					offer.Releases[j].State = filepath.Join(s.app.plugins.Settings.PreferenceDirectory(), "lsp", "state", offer.ID, fmt.Sprintf("%x", sha256.Sum256([]byte(workspace))))
				}
			}
		}
	}
}

func (s settingsLanguageServers) toolVersion(ctx context.Context, workspace string, probe []string) string {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	if workspace != "" && s.trusted(workspace) {
		selection, err := s.app.resolveToolchainSelection(ctx, workspace, ".", probe[0], "")
		if err == nil && selection.Version != "" {
			return selection.Version
		}
	}
	program, err := pluginservice.ResolveServerProgram(probe[0], workspace)
	if errors.Is(err, exec.ErrNotFound) {
		return ""
	}
	if err != nil {
		s.recordFailure(ctx, "language_server_tool_version", err)
		return ""
	}
	var version strings.Builder
	proc, err := buildprocess.Start(ctx, buildprocess.Spec{Executable: program, Arguments: probe[1:], WorkingDirectory: filepath.Dir(program)}, func(stream buildprocess.Stream, part string) {
		if stream == buildprocess.Stdout && version.Len() < 256 {
			version.WriteString(part[:min(len(part), 256-version.Len())])
		}
	})
	if err == nil {
		err = proc.Wait()
	}
	if err != nil {
		s.recordFailure(ctx, "language_server_tool_version", err)
		return ""
	}
	return strings.TrimSpace(version.String())
}

// Package managers may embed absolute paths into launchers. Install in the final,
// private directory under a lock, publishing the ready marker only after all steps.
func installServerPackage(ctx context.Context, base, workspace string, r marketplace.ServerRelease, source string, progress func(pluginruntime.Progress)) (path string, err error) {
	if err := os.MkdirAll(base, 0700); err != nil {
		return "", err
	}
	definition, err := json.Marshal(r)
	if err != nil {
		return "", err
	}
	root := filepath.Join(base, fmt.Sprintf("%x", sha256.Sum256(definition)))
	unlock, err := filelock.Acquire(ctx, root+".lock")
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, unlock()) }()
	ready := filepath.Join(root, ".ready")
	output := filepath.Join(root, filepath.FromSlash(r.Executable))
	validate := func() error {
		info, err := os.Stat(output)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return pluginruntime.ErrArtifact
		}
		if r.Runtime == "" {
			_, err = exec.LookPath(output)
		}
		return err
	}
	if _, err := os.Stat(ready); err == nil {
		if err := validate(); err == nil {
			return output, nil
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if err := os.RemoveAll(root); err != nil {
		return "", err
	}
	if err := os.Mkdir(root, 0700); err != nil {
		return "", err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, os.RemoveAll(root))
		}
	}()
	if progress != nil {
		progress(pluginruntime.Progress{Phase: "installing", ID: r.Package, Total: -1})
	}
	for i, step := range r.Installer.Steps {
		if len(step) == 0 {
			return "", pluginruntime.ErrArtifact
		}
		command := strings.ReplaceAll(step[0], "{root}", root)
		if i == 0 {
			for _, candidate := range r.Installer.Programs {
				if resolved, resolveErr := pluginservice.ResolveServerProgram(candidate, workspace); resolveErr == nil {
					command = resolved
					break
				}
			}
		}
		program, err := pluginservice.ResolveServerProgram(command, workspace)
		if err != nil {
			return "", err
		}
		replace := strings.NewReplacer("{root}", root, "{package}", source, "{name}", r.Package, "{version}", r.Version, "{output}", output, "{source}", filepath.Dir(source), "{bin}", filepath.Dir(program))
		args := slices.Clone(step[1:])
		for i, arg := range args {
			args[i] = replace.Replace(arg)
		}
		proc, err := buildprocess.Start(ctx, buildprocess.Spec{Executable: program, Arguments: args, WorkingDirectory: root}, nil)
		if err != nil {
			return "", err
		}
		if err := proc.Wait(); err != nil {
			return "", fmt.Errorf("%s: %w", filepath.Base(program), err)
		}
	}
	if err := errors.Join(ctx.Err(), validate()); err != nil {
		return "", err
	}
	if err := os.WriteFile(ready, nil, 0600); err != nil {
		return "", err
	}
	return output, nil
}
