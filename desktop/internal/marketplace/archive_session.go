package marketplace

import (
	"context"
	"errors"
	"slices"
	"sync"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// ArchiveSession owns the settings window's last downloaded file. This native
// file lease avoids transferring identical Core-selected bytes again after a
// cancelled review, and the next download of an archive whose transfer was cut
// off asks only for the rest. It retains at most one file of up to
// MaxArchiveBytes on disk, the last verified archive or the bytes of the
// transfer that was cut off, no archive bytes in memory, and no resources in
// the installed application. Every borrower must still verify the archive it
// opens before extraction.
type ArchiveSession struct {
	mu         sync.Mutex
	downloader *ArchiveDownloader
	archive    *DownloadedArchive
	digest     string
	url        string
	partial    *partialArchive
	closed     bool
}

func NewArchiveSession(client *ArchiveDownloader) *ArchiveSession {
	if client == nil {
		client = NewArchiveDownloader(nil)
	}
	return &ArchiveSession{downloader: client}
}

// Download serializes file ownership with Close. Transfer cancellation belongs
// to the calling window; closing a session cannot remove a borrower's file.
// A transfer that is cut off or cancelled keeps what arrived for the next
// download of the same archive; downloading another archive removes it.
// progress, when not nil, is called on the transfer worker without a polling
// task; it must not block, and may publish a UI snapshot.
func (s *ArchiveSession) Download(ctx context.Context, selection core.MarketplaceAvailability, progress func(ArchiveProgress)) (*DownloadedArchive, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s.closed {
		return nil, context.Canceled
	}
	if selection.Status == "available" && s.archive != nil && s.digest == selection.SHA256 && s.url == selection.DownloadURL {
		return s.archive.retain(), nil
	}
	from := s.partial
	s.partial = nil
	if err := s.forget(); err != nil {
		s.partial = from
		return nil, err
	}
	if from != nil && !from.matches(selection) {
		if err := from.remove(); err != nil {
			s.partial = from
			return nil, err
		}
		from = nil
	}
	archive, kept, err := s.downloader.download(ctx, selection, from, progress)
	s.partial = kept
	if err != nil {
		return nil, err
	}
	s.archive, s.digest, s.url = archive, selection.SHA256, selection.DownloadURL
	return archive.retain(), nil
}

// DownloadMirrors tries candidate download URLs in order, retaining a verified archive across
// mirror switches and reporting non-cancelled failures before falling back to the next URL.
func (s *ArchiveSession) DownloadMirrors(ctx context.Context, selection core.MarketplaceAvailability, urls []string, progress func(ArchiveProgress), onFallback func(error)) (*DownloadedArchive, error) {
	if len(urls) == 0 {
		return s.Download(ctx, selection, progress)
	}
	s.mu.Lock()
	if err := ctx.Err(); err != nil {
		s.mu.Unlock()
		return nil, err
	}
	if s.closed {
		s.mu.Unlock()
		return nil, context.Canceled
	}
	if selection.Status == "available" && s.archive != nil && s.digest == selection.SHA256 && slices.Contains(urls, s.url) {
		retained := s.archive.retain()
		s.mu.Unlock()
		return retained, nil
	}
	s.mu.Unlock()

	var errs []error
	for i, target := range urls {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		candidate := selection
		candidate.DownloadURL = target
		archive, err := s.Download(ctx, candidate, progress)
		if err == nil {
			return archive, nil
		}
		errs = append(errs, err)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if i+1 < len(urls) && onFallback != nil {
			onFallback(err)
		}
	}
	return nil, errors.Join(errs...)
}

// Forget releases a failed preparation's retained file so a retry fetches new
// bytes. Existing borrowers retain ownership until their own Discard calls.
func (s *ArchiveSession) Forget(archive *DownloadedArchive) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.archive == nil || s.archive.file != archive.file {
		return nil
	}
	return s.forget()
}

func (s *ArchiveSession) forget() error {
	if s.archive != nil {
		if err := s.archive.Discard(); err != nil {
			return err
		}
		s.archive, s.digest, s.url = nil, "", ""
	}
	if s.partial != nil {
		if err := s.partial.remove(); err != nil {
			return err
		}
		s.partial = nil
	}
	return nil
}

// Close is idempotent and releases the window's retained temporary file,
// removing the bytes of a transfer that was cut off. The final borrower of an
// archive performs physical cleanup when it finishes preparation.
func (s *ArchiveSession) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	return s.forget()
}
