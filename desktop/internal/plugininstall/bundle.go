package plugininstall

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/1lck/Lithe-IDEA/desktop/internal/marketplace"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugintrust"
)

// Bundle pins one plugin ZIP the client carries.
type Bundle struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName,omitempty"`
	Vendor      string `json:"vendor,omitempty"`
	// Icon is the listing's SVG or PNG file, checked by the packager.
	Icon []byte `json:"icon,omitempty"`
	// Listing is what the marketplace says about the plugin, nil when its module gives none.
	Listing    *Listing `json:"listing,omitempty"`
	Version    string   `json:"version"`
	Archive    string   `json:"archive"`
	SHA256     string   `json:"sha256,omitempty"`
	KeyID      string   `json:"keyID"`
	PublicKey  string   `json:"publicKey"`
	TreeSHA256 string   `json:"treeSHA256"`
	Optional   bool     `json:"optional,omitempty"`
	UpdateOnly bool     `json:"updateOnly,omitempty"`
}

// Listing introduces a bundled plugin on the plugin page. Its package has no such text, and the
// page must show it offline, so the packager embeds it beside the icon. The localized texts are
// keyed by language tag, as in a marketplace index. Overviews are Markdown; a module's listing
// file names the files that hold them.
type Listing struct {
	Description           string            `json:"description"`
	LocalizedDescriptions map[string]string `json:"localizedDescriptions,omitempty"`
	Overview              string            `json:"overview,omitempty"`
	LocalizedOverviews    map[string]string `json:"localizedOverviews,omitempty"`
	Tags                  []string          `json:"tags,omitempty"`
	License               string            `json:"license,omitempty"`
	Homepage              string            `json:"homepage,omitempty"`
	// Experimental says the whole plugin is still being tested, so the plugin page labels it.
	Experimental bool `json:"experimental,omitempty"`
}

// PrepareBundle copies b's archive out of archives into private staging, then
// reviews it like any other package. The caller holds ProtectStaging throughout.
func (s *Service) PrepareBundle(ctx context.Context, root string, archives fs.FS, b Bundle) (plan Plan, err error) {
	if b.ID == "" || b.Version == "" || b.SHA256 == "" || archives == nil || pluginpkg.CheckIdentity("archive", b.Archive) != nil {
		return Plan{}, ErrRequest
	}
	info, err := fs.Stat(archives, b.Archive)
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
	file, err := archives.Open(b.Archive)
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
