package marketplace

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	// A cached icon is served without a request for this long. The index's icon addresses are
	// pinned to a commit in practice, but Core only requires a raw.githubusercontent.com file of
	// the plugin's repository, so a branch address can change: after the window the next read
	// asks the network again, and keeps the old file only when that fails.
	iconCacheFreshness = 24 * time.Hour
	// Icons are a few kilobytes (Core and the renderer cap one at 256 KiB), so these bounds keep
	// the whole directory small even when every catalog entry has been opened.
	iconCacheEntries  = 512
	iconCacheBudget   = 16 << 20
	iconCacheSuffix   = ".svg"
	iconStagingPrefix = ".incoming-"
)

// IconCache holds disposable copies of marketplace SVGs in the user cache, one file per icon
// address, so the plugin lists show their icons on the next start without a request.
//
// Lifecycle and ownership: the icon reads of the settings window and of the terminal plugin menu
// create and refresh the files; nothing else reads them. They are never part of the installed
// package, so they change neither the code signature nor the base of an update patch, and the
// system or the user may delete the directory at any time: a missing file is just a cache miss.
// The zero value is a disabled cache.
type IconCache struct {
	directory string
	// now is the clock freshness is judged by; nil means time.Now. Tests set it.
	now func() time.Time
	// maxEntries and maxBytes override the default bounds when positive.
	maxEntries int
	maxBytes   int64
}

// UserIconCache resolves the writable platform cache independently of the plugin or app bundle.
func UserIconCache() (IconCache, error) {
	root, err := os.UserCacheDir()
	if err != nil {
		return IconCache{}, err
	}
	return IconCache{directory: filepath.Join(root, "Lithe", "PluginIcons")}, nil
}

func (c IconCache) enabled() bool { return c.directory != "" }

func (c IconCache) clock() time.Time {
	if c.now != nil {
		return c.now()
	}
	return time.Now()
}

// fresh reports whether an entry written at modified may be served without asking the network.
// An entry dated in the future (the system clock moved back) is treated as stale.
func (c IconCache) fresh(modified time.Time) bool {
	age := c.clock().Sub(modified)
	return age >= 0 && age < iconCacheFreshness
}

func (c IconCache) bounds() (int, int64) {
	entries, bytes := iconCacheEntries, int64(iconCacheBudget)
	if c.maxEntries > 0 {
		entries = c.maxEntries
	}
	if c.maxBytes > 0 {
		bytes = c.maxBytes
	}
	return entries, bytes
}

// path names the file of an icon address. The address is hashed so a long or odd URL never
// becomes a path, and the name is the same on every platform.
func (c IconCache) path(address string) (string, error) {
	if address == "" {
		return "", errors.New("plugin icon cache address is empty")
	}
	sum := sha256.Sum256([]byte(address))
	return filepath.Join(c.directory, hex.EncodeToString(sum[:])+iconCacheSuffix), nil
}

// lookup returns the cached bytes of address and when they were stored. A missing entry is
// (nil, zero time, nil). An entry that is not a regular file within maxBytes is an error: it was
// not written by this cache.
func (c IconCache) lookup(address string, maxBytes int64) (data []byte, modified time.Time, err error) {
	path, err := c.path(address)
	if err != nil {
		return nil, time.Time{}, err
	}
	info, err := os.Lstat(path)
	// log-exempt: 预期的缺失：新安装、系统清理及淘汰可能使图标不在缓存中。
	if errors.Is(err, fs.ErrNotExist) {
		return nil, time.Time{}, nil
	}
	if err != nil {
		return nil, time.Time{}, err
	}
	if !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxBytes {
		return nil, time.Time{}, errors.New("plugin icon cache entry is not a supported file")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, time.Time{}, err
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	data, err = io.ReadAll(io.LimitReader(file, maxBytes+1))
	if err != nil {
		return nil, time.Time{}, err
	}
	if int64(len(data)) > maxBytes {
		return nil, time.Time{}, errors.New("plugin icon cache entry grew while reading")
	}
	return data, info.ModTime(), nil
}

// store publishes data for address with an atomic rename, so a reader (this process, another
// window, or a second app instance) sees the old file or the new one, never half of one, and
// then trims the directory to its bounds.
func (c IconCache) store(address string, data []byte) (err error) {
	if len(data) == 0 {
		return errors.New("plugin icon cache refuses an empty icon")
	}
	target, err := c.path(address)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(c.directory, 0o700); err != nil {
		return err
	}
	temp, err := os.CreateTemp(c.directory, iconStagingPrefix)
	if err != nil {
		return err
	}
	name := temp.Name()
	defer func() {
		removeErr := os.Remove(name)
		// log-exempt: 预期的缺失：原子发布已经将临时文件移动到目标文件名。
		if removeErr != nil && !errors.Is(removeErr, fs.ErrNotExist) {
			err = errors.Join(err, removeErr)
		}
	}()
	_, err = temp.Write(data)
	if err = errors.Join(err, temp.Close()); err != nil {
		return err
	}
	// The modification time is the store time freshness is judged by, set from the same clock.
	now := c.clock()
	if err := os.Chtimes(name, now, now); err != nil {
		return err
	}
	if err := os.Rename(name, target); err != nil {
		return err
	}
	return c.prune(target)
}

// discard removes the entry of address. An entry that is already gone is not an error.
func (c IconCache) discard(address string) error {
	path, err := c.path(address)
	if err != nil {
		return err
	}
	// log-exempt: 预期的缺失：另一进程或系统可能已先清理此缓存文件。
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

type cachedIcon struct {
	name     string
	size     int64
	modified time.Time
}

// prune deletes the oldest entries until the directory is within its bounds, and staging files
// an interrupted store left behind. keep, the entry just published, is never deleted. Another
// process may prune at the same time; a file it removed first is not an error.
func (c IconCache) prune(keep string) error {
	entries, err := os.ReadDir(c.directory)
	if err != nil {
		return err
	}
	var icons []cachedIcon
	var total int64
	staleBefore := c.clock().Add(-cacheStagingLifetime)
	for _, entry := range entries {
		name := entry.Name()
		staging := strings.HasPrefix(name, iconStagingPrefix)
		if entry.Type() != 0 || (!staging && filepath.Ext(name) != iconCacheSuffix) {
			continue
		}
		info, err := entry.Info()
		// log-exempt: 预期的缺失：系统或另一进程可能已清理此文件。
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if staging {
			// A recent staging file may belong to a store another process is finishing.
			if info.ModTime().Before(staleBefore) {
				// log-exempt: 预期的缺失：另一进程可能已清理此临时文件。
				if err := os.Remove(filepath.Join(c.directory, name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
					return err
				}
			}
			continue
		}
		total += info.Size()
		icons = append(icons, cachedIcon{name, info.Size(), info.ModTime()})
	}
	sort.Slice(icons, func(i, j int) bool {
		if icons[i].modified.Equal(icons[j].modified) {
			return icons[i].name < icons[j].name
		}
		return icons[i].modified.Before(icons[j].modified)
	})
	maxEntries, maxBytes := c.bounds()
	count := len(icons)
	for _, icon := range icons {
		if count <= maxEntries && total <= maxBytes {
			break
		}
		if icon.name == filepath.Base(keep) {
			continue
		}
		// log-exempt: 预期的缺失：系统或另一进程可能已清理此缓存文件。
		if err := os.Remove(filepath.Join(c.directory, icon.name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		count--
		total -= icon.size
	}
	return nil
}

// UseIconCache makes ReadIcon keep icons in cache and hand every cache fallback to report with
// the read's context; report must be safe to call from any goroutine. Without a cache ReadIcon
// reads the network every time.
//
// The reporter is separate from PinToLatestCommit's: cache failures must be logged even when the
// index reads are not pinned, which is the case when no GitHub client exists.
func (s *Service) UseIconCache(cache IconCache, report func(context.Context, error)) *Service {
	s.icons, s.iconFallback = cache, report
	return s
}

func (s *Service) reportIconFallback(ctx context.Context, err error) {
	if s.iconFallback != nil {
		s.iconFallback(ctx, err)
	}
}

// ReadIcon returns the bytes of a marketplace icon, from the disk cache while the copy is fresh
// and from the network otherwise. accept validates the bytes (the renderer compiles the SVG
// there) and is the only gate to the cache: bytes it rejects are never stored, and a cached copy
// it rejects is deleted and read again. accept may run on more than one candidate; the last call
// that returned nil saw the bytes ReadIcon returns.
//
// Every fallback is handed to the service's fallback reporter, as the index reads do: a cache
// that cannot be read, written or pruned, a cached copy that was discarded, and a failed refresh
// that is answered with the stale copy. None of them fails the read; only the network read, when
// no usable copy exists, or accept on fresh bytes does.
func (s *Service) ReadIcon(ctx context.Context, address string, maxBytes int64, accept func([]byte) error) ([]byte, error) {
	if accept == nil {
		accept = func([]byte) error { return nil }
	}
	cache := s.icons
	var stale []byte
	if cache.enabled() {
		cached, modified, err := cache.lookup(address, maxBytes)
		if err != nil {
			s.reportIconFallback(ctx, fmt.Errorf("read the cached plugin icon %s: %w", address, err))
			s.discardIcon(ctx, cache, address)
		} else if cached != nil {
			if err := accept(cached); err != nil {
				s.reportIconFallback(ctx, fmt.Errorf("discard the cached plugin icon %s: %w", address, err))
				s.discardIcon(ctx, cache, address)
			} else if cache.fresh(modified) {
				return cached, nil
			} else {
				stale = cached
			}
		}
	}
	data, err := s.FetchIcon(ctx, address, maxBytes)
	if ctxErr := ctx.Err(); ctxErr != nil {
		// The page that asked has gone: neither the stale copy nor the failure is wanted.
		return nil, ctxErr
	}
	if err != nil {
		if stale != nil {
			s.reportIconFallback(ctx, fmt.Errorf("refresh the plugin icon %s, using the cached copy: %w", address, err))
			return stale, nil
		}
		return nil, err
	}
	if err := accept(data); err != nil {
		return nil, err
	}
	if cache.enabled() {
		if err := cache.store(address, data); err != nil {
			s.reportIconFallback(ctx, fmt.Errorf("cache the plugin icon %s: %w", address, err))
		}
	}
	return data, nil
}

func (s *Service) discardIcon(ctx context.Context, cache IconCache, address string) {
	if err := cache.discard(address); err != nil {
		s.reportIconFallback(ctx, fmt.Errorf("remove the cached plugin icon %s: %w", address, err))
	}
}
