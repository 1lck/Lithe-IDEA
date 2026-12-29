package plugininstall

import (
	"context"
	"errors"
	"os"
	"slices"
)

// InstalledTree binds the installation receipt digest and per-file hashes to
// the same stream of bytes. The receipt digest is not a publisher signature.
type InstalledTree struct {
	Directory     os.FileInfo
	ContentDigest string
	Files         map[string]string
}

// InspectInstalled checks the complete on-disk tree, including unlisted files.
// Refuse a replacement directory or changes to the inventory during the read.
func InspectInstalled(ctx context.Context, root string) (InstalledTree, error) {
	before, err := os.Lstat(root)
	if err != nil || !before.IsDir() {
		return InstalledTree{}, errors.Join(ErrArchiveDigest, err)
	}
	files, err := packageFiles(ctx, root)
	if err != nil {
		return InstalledTree{}, err
	}
	hashes := make(map[string]string, len(files))
	digest, err := digestFiles(ctx, root, files, hashes)
	if err != nil {
		return InstalledTree{}, err
	}
	after, err := packageFiles(ctx, root)
	if err != nil || !slices.Equal(files, after) {
		return InstalledTree{}, errors.Join(ErrArchiveDigest, err)
	}
	current, err := os.Lstat(root)
	if err != nil || !os.SameFile(before, current) {
		return InstalledTree{}, errors.Join(ErrArchiveDigest, err)
	}
	return InstalledTree{Directory: current, ContentDigest: digest, Files: hashes}, ctx.Err()
}
