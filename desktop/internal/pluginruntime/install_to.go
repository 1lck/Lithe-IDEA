package pluginruntime

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/1lck/Lithe-IDEA/desktop/internal/filelock"
	"github.com/1lck/Lithe-IDEA/desktop/internal/installedpackage"
)

// ErrTarget means a chosen installation directory is not absolute, or already holds files.
var ErrTarget = errors.New("installation directory must be an absolute path to a new or empty directory")

// ErrTargetPackage reports a chosen installation directory inside the running client's
// installed package. That package is the release baseline: its bytes carry the code signature
// and each release builds its update patch against them, so nothing is created there.
var ErrTargetPackage = errors.New("installation directory cannot be inside the installed package")

// InstallTo installs the artifact into a directory the user chose instead of Root's
// generations. The verified archive is still cached under Root, so a later install of the
// same artifact does not download again. Extraction happens in a hidden sibling of target,
// which becomes target only after validate accepts it; target is not recorded, repaired or
// removed by the manager afterwards: it belongs to the user.
func (m *Manager) InstallTo(ctx context.Context, artifact Artifact, target string, validate func(context.Context, Installation) error, progress func(Progress)) (result Installation, err error) {
	if err := m.check(artifact); err != nil {
		return result, err
	}
	if validate == nil {
		return result, ErrArtifact
	}
	if !filepath.IsAbs(target) {
		return result, ErrTarget
	}
	target = filepath.Clean(target)
	parent := filepath.Dir(target)
	if parent == target {
		return result, ErrTarget
	}
	// The installed package is never written: refuse its folder, and any path a link into it
	// reaches, before the archive is downloaded and before a single directory is made.
	if packageRoot, packageErr := installedpackage.Root(); packageErr != nil {
		return result, packageErr
	} else if InsideDir(packageRoot, target) {
		return result, ErrTargetPackage
	}
	if err := emptyTarget(target); err != nil {
		return result, err
	}
	report := func(phase string, cause error) {
		if progress != nil {
			progress(Progress{ID: artifact.ID, Phase: phase, Total: -1, Cause: cause})
		}
	}
	report("checking", nil)
	base, err := m.createRoot(artifact.CacheKey)
	if err != nil {
		return result, err
	}
	unlock, err := filelock.Acquire(ctx, filepath.Join(base, ".lock"))
	if err != nil {
		if errors.Is(err, filelock.ErrBusy) {
			err = fmt.Errorf("%w: %w", ErrBusy, err)
		}
		return result, err
	}
	defer func() { err = errors.Join(err, unlock()) }()
	archive, err := m.archive(ctx, artifact, base, progress)
	if err != nil {
		return result, err
	}
	defer func() { err = errors.Join(err, archive.Close()) }()
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return result, err
	}
	staging, err := os.MkdirTemp(parent, ".lithe-staging-")
	if err != nil {
		return result, err
	}
	defer func() {
		if staging != "" {
			err = errors.Join(err, m.removeCleanup(ctx, staging))
		}
	}()
	// MkdirTemp creates 0700; an installation is readable like any other directory.
	if err := os.Chmod(staging, 0o755); err != nil {
		return result, err
	}
	report("extracting", nil)
	entries, err := extract(ctx, archive, staging, artifact)
	if err != nil {
		return result, err
	}
	report("verifying", nil)
	candidate, err := installation(staging, artifact)
	if err != nil {
		return result, err
	}
	if err := validate(ctx, candidate); err != nil {
		return result, err
	}
	if err := verifyInventory(ctx, staging, entries, true); err != nil {
		return result, err
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	// The target may have gained files while the archive downloaded.
	if err := emptyTarget(target); err != nil {
		return result, err
	}
	if err := os.Remove(target); err != nil && !errors.Is(err, os.ErrNotExist) {
		return result, err
	}
	attempts, recoveredErr, renameErr := m.renameStaging(ctx, staging, target)
	if renameErr != nil {
		return result, renameErr
	}
	if attempts > 1 && recoveredErr != nil {
		report("verifying", fmt.Errorf("published runtime staging after %d attempts: %w", attempts, recoveredErr))
	}
	staging = ""
	result, err = installation(target, artifact)
	if err == nil {
		report("ready", nil)
	}
	return result, err
}

// InsideDir reports whether path is dir or lies below it, comparing both where their longest
// existing prefixes resolve to: a destination that does not exist yet still compares by where
// it would land, so a link into dir cannot redirect a write across the boundary.
func InsideDir(dir, path string) bool {
	if dir == "" || path == "" {
		return false
	}
	dir, path = resolvedPrefix(dir), resolvedPrefix(path)
	relative, err := filepath.Rel(dir, path)
	if err == nil && filepath.IsLocal(relative) {
		return true
	}
	// On case-insensitive volumes, different spellings can name the same directory.
	root, err := os.Stat(dir)
	if err != nil {
		return false
	}
	for {
		if info, err := os.Stat(path); err == nil && os.SameFile(root, info) {
			return true
		}
		parent := filepath.Dir(path)
		if parent == path {
			return false
		}
		path = parent
	}
}

// resolvedPrefix is path with the links of its longest existing prefix resolved, so the parts
// that do not exist yet keep the place they would be created in.
func resolvedPrefix(path string) string {
	path = filepath.Clean(path)
	var pending []string
	for {
		resolved, err := filepath.EvalSymlinks(path)
		if err == nil {
			return filepath.Join(append([]string{resolved}, pending...)...)
		}
		parent := filepath.Dir(path)
		if !errors.Is(err, fs.ErrNotExist) || parent == path {
			return filepath.Join(append([]string{path}, pending...)...)
		}
		pending = append([]string{filepath.Base(path)}, pending...)
		path = parent
	}
}

// emptyTarget accepts a missing directory or an empty one, never a file or a link.
func emptyTarget(target string) error {
	info, err := os.Lstat(target)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return ErrTarget
	}
	directory, err := os.Open(target)
	if err != nil {
		return err
	}
	defer directory.Close()
	if _, err := directory.Readdirnames(1); !errors.Is(err, io.EOF) {
		if err == nil {
			return ErrTarget
		}
		return err
	}
	return nil
}
