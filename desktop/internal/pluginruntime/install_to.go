package pluginruntime

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/1lck/Lithe-IDEA/desktop/internal/filelock"
)

// ErrTarget means a chosen installation directory is not absolute, or already holds files.
var ErrTarget = errors.New("installation directory must be an absolute path to a new or empty directory")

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
	if err := emptyTarget(target); err != nil {
		return result, err
	}
	report := func(phase string) {
		if progress != nil {
			progress(Progress{ID: artifact.ID, Phase: phase, Total: -1})
		}
	}
	report("checking")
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
			err = errors.Join(err, os.RemoveAll(staging))
		}
	}()
	// MkdirTemp creates 0700; an installation is readable like any other directory.
	if err := os.Chmod(staging, 0o755); err != nil {
		return result, err
	}
	report("extracting")
	entries, err := extract(ctx, archive, staging, artifact)
	if err != nil {
		return result, err
	}
	report("verifying")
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
	if err := os.Rename(staging, target); err != nil {
		return result, err
	}
	staging = ""
	result, err = installation(target, artifact)
	if err == nil {
		report("ready")
	}
	return result, err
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
