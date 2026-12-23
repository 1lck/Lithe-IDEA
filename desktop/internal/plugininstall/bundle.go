package plugininstall

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/1lck/Lithe-IDEA/desktop/internal/marketplace"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugintrust"
)

// Bundle pins an external ZIP. The executable contains only this metadata.
type Bundle struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName,omitempty"`
	Vendor      string `json:"vendor,omitempty"`
	// Icon is the listing's SVG or PNG file, checked by the packager.
	Icon       []byte `json:"icon,omitempty"`
	Version    string `json:"version"`
	Archive    string `json:"archive"`
	SHA256     string `json:"sha256,omitempty"`
	KeyID      string `json:"keyID"`
	PublicKey  string `json:"publicKey"`
	TreeSHA256 string `json:"treeSHA256"`
	UpdateOnly bool   `json:"updateOnly,omitempty"`
}

// PrepareBundle snapshots a read-only sidecar in private staging before
// verification. Even an in-place change during extraction cannot replace the
// bytes reviewed by Core. The caller holds ProtectStaging throughout.
func (s *Service) PrepareBundle(ctx context.Context, root, dir string, b Bundle) (plan Plan, err error) {
	if b.ID == "" || b.Version == "" || b.SHA256 == "" || !filepath.IsAbs(dir) || pluginpkg.CheckIdentity("archive", b.Archive) != nil {
		return Plan{}, ErrRequest
	}
	path := filepath.Join(dir, b.Archive)
	info, err := os.Lstat(path)
	if err != nil {
		return Plan{}, err
	}
	if !info.Mode().IsRegular() || info.Size() > marketplace.MaxArchiveBytes {
		return Plan{}, ErrArchiveDigest
	}
	work, err := pluginpkg.NewStaging(root)
	if err != nil {
		return Plan{}, err
	}
	defer func() {
		if cleanup := os.RemoveAll(work); cleanup != nil {
			err = errors.Join(err, cleanup, s.Discard(plan))
			plan = Plan{}
		}
	}()
	file, err := os.Open(path)
	if err != nil {
		return Plan{}, err
	}
	snapshot := filepath.Join(work, "archive.zip")
	out, err := os.OpenFile(snapshot, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return Plan{}, errors.Join(err, file.Close())
	}
	n, copyErr := io.Copy(out, io.LimitReader(contextReader{ctx: ctx, reader: file}, info.Size()+1))
	if err := errors.Join(copyErr, out.Close(), file.Close()); err != nil {
		return Plan{}, err
	}
	if n != info.Size() {
		return Plan{}, ErrArchiveDigest
	}
	request := Request{Root: root, Source: plugintrust.Bundled, ExpectedID: b.ID, ExpectedVersion: b.Version, ArchiveSHA256: b.SHA256, ArchivePath: snapshot}
	return s.prepare(ctx, request)
}
