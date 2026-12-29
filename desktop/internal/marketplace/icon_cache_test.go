package marketplace

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/installedpackagetest"
)

const (
	cachedIconURL = "https://raw.githubusercontent.com/example/icons/0123456789abcdef0123456789abcdef01234567/brand.svg"
	cachedIconSVG = `<svg viewBox="0 0 16 16"><path fill="#548AF7" d="M1 1H15V15H1Z"/></svg>`
)

// iconClock is the fixed time an icon cache reads, so freshness never depends on the test's pace.
var iconClock = time.Date(2026, time.December, 1, 12, 0, 0, 0, time.UTC)

func newIconCache(t *testing.T) IconCache {
	t.Helper()
	return IconCache{directory: filepath.Join(t.TempDir(), "PluginIcons"), now: func() time.Time { return iconClock }}
}

// iconService answers every icon request with body (or fails them when body is empty) and counts
// the requests it receives. Failures are handed to the returned report slot.
func iconService(t *testing.T, cache IconCache, body string) (*Service, *atomic.Int32, *[]error) {
	t.Helper()
	var requests atomic.Int32
	var reported []error
	service := New(nil, &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		requests.Add(1)
		if body == "" {
			return nil, errors.New("offline")
		}
		return &http.Response{StatusCode: 200, ContentLength: int64(len(body)), Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})}).UseIconCache(cache, func(_ context.Context, err error) { reported = append(reported, err) })
	return service, &requests, &reported
}

func acceptSVG(data []byte) error {
	if !strings.HasPrefix(string(data), "<svg") {
		return errors.New("not an svg")
	}
	return nil
}

func readIcon(t *testing.T, service *Service, accept func([]byte) error) ([]byte, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return service.ReadIcon(ctx, cachedIconURL, 1<<10, accept)
}

// seedIcon writes an entry as a previous run would have and dates it age before the fixed clock.
func seedIcon(t *testing.T, cache IconCache, address, body string, age time.Duration) {
	t.Helper()
	if err := cache.store(address, []byte(body)); err != nil {
		t.Fatal(err)
	}
	path, err := cache.path(address)
	if err != nil {
		t.Fatal(err)
	}
	dated := iconClock.Add(-age)
	if err := os.Chtimes(path, dated, dated); err != nil {
		t.Fatal(err)
	}
}

func TestReadIconStoresAndThenServesFromDisk(t *testing.T) {
	cache := newIconCache(t)
	service, requests, reported := iconService(t, cache, cachedIconSVG)
	for i := 0; i < 3; i++ {
		data, err := readIcon(t, service, acceptSVG)
		if err != nil || string(data) != cachedIconSVG {
			t.Fatalf("read %d = %q, %v", i, data, err)
		}
	}
	if got := requests.Load(); got != 1 {
		t.Fatalf("network requests = %d, want 1: later reads come from the cache", got)
	}
	if len(*reported) != 0 {
		t.Fatalf("unexpected reports: %v", *reported)
	}
	// A new service over the same directory is a restart of the app: it still needs no request.
	again, againRequests, _ := iconService(t, cache, "")
	if data, err := readIcon(t, again, acceptSVG); err != nil || string(data) != cachedIconSVG {
		t.Fatalf("restart read = %q, %v", data, err)
	}
	if got := againRequests.Load(); got != 0 {
		t.Fatalf("restart made %d requests", got)
	}
}

func TestReadIconRefreshesStaleEntries(t *testing.T) {
	cache := newIconCache(t)
	seedIcon(t, cache, cachedIconURL, `<svg viewBox="0 0 8 8"/>`, iconCacheFreshness+time.Minute)
	service, requests, _ := iconService(t, cache, cachedIconSVG)
	data, err := readIcon(t, service, acceptSVG)
	if err != nil || string(data) != cachedIconSVG {
		t.Fatalf("read = %q, %v", data, err)
	}
	if got := requests.Load(); got != 1 {
		t.Fatalf("network requests = %d, want 1", got)
	}
	stored, modified, err := cache.lookup(cachedIconURL, 1<<10)
	if err != nil || string(stored) != cachedIconSVG {
		t.Fatalf("cache = %q, %v: the refreshed icon must replace the stale one", stored, err)
	}
	if cache.fresh(modified) != true {
		t.Fatal("the refreshed entry is still dated stale")
	}
}

func TestReadIconUsesStaleEntryWhenOffline(t *testing.T) {
	cache := newIconCache(t)
	seedIcon(t, cache, cachedIconURL, cachedIconSVG, 30*24*time.Hour)
	service, requests, reported := iconService(t, cache, "")
	data, err := readIcon(t, service, acceptSVG)
	if err != nil || string(data) != cachedIconSVG {
		t.Fatalf("read = %q, %v: an offline refresh must keep the stale icon", data, err)
	}
	if requests.Load() != 1 {
		t.Fatalf("requests = %d, want the one failed refresh", requests.Load())
	}
	if len(*reported) != 1 || !strings.Contains((*reported)[0].Error(), "offline") {
		t.Fatalf("the failed refresh was not reported: %v", *reported)
	}
}

func TestReadIconDoesNotServeStaleEntryAfterCancellation(t *testing.T) {
	cache := newIconCache(t)
	seedIcon(t, cache, cachedIconURL, cachedIconSVG, 30*24*time.Hour)
	service, _, reported := iconService(t, cache, "")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := service.ReadIcon(ctx, cachedIconURL, 1<<10, acceptSVG)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want the cancellation", err)
	}
	if len(*reported) != 0 {
		t.Fatalf("a cancelled read reported %v", *reported)
	}
}

func TestReadIconWithoutAFreshOrStaleEntryReportsTheFailure(t *testing.T) {
	service, _, _ := iconService(t, newIconCache(t), "")
	if _, err := readIcon(t, service, acceptSVG); err == nil || !strings.Contains(err.Error(), "offline") {
		t.Fatalf("error = %v, want the network failure", err)
	}
}

func TestReadIconNeverCachesAnIconTheCallerRejects(t *testing.T) {
	cache := newIconCache(t)
	service, _, _ := iconService(t, cache, "<html>not an icon</html>")
	if _, err := readIcon(t, service, acceptSVG); err == nil || !strings.Contains(err.Error(), "not an svg") {
		t.Fatalf("error = %v, want the rejection", err)
	}
	if stored, _, err := cache.lookup(cachedIconURL, 1<<10); err != nil || stored != nil {
		t.Fatalf("a rejected icon was cached: %q, %v", stored, err)
	}
}

func TestReadIconDiscardsACorruptCachedEntry(t *testing.T) {
	cache := newIconCache(t)
	seedIcon(t, cache, cachedIconURL, "garbage", 0)
	service, requests, reported := iconService(t, cache, cachedIconSVG)
	data, err := readIcon(t, service, acceptSVG)
	if err != nil || string(data) != cachedIconSVG {
		t.Fatalf("read = %q, %v", data, err)
	}
	if requests.Load() != 1 {
		t.Fatalf("requests = %d: a corrupt entry must be fetched again", requests.Load())
	}
	if len(*reported) != 1 || !strings.Contains((*reported)[0].Error(), "not an svg") {
		t.Fatalf("the discarded entry was not reported: %v", *reported)
	}
	if stored, _, err := cache.lookup(cachedIconURL, 1<<10); err != nil || string(stored) != cachedIconSVG {
		t.Fatalf("cache = %q, %v: the good icon must replace the corrupt one", stored, err)
	}
}

func TestReadIconIgnoresEntriesOverTheReadLimit(t *testing.T) {
	cache := newIconCache(t)
	seedIcon(t, cache, cachedIconURL, cachedIconSVG, 0)
	service, requests, reported := iconService(t, cache, cachedIconSVG)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// The limit is smaller than the cached file: the file is not trusted, the network read hits the same limit.
	if _, err := service.ReadIcon(ctx, cachedIconURL, 16, acceptSVG); err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("error = %v, want the size limit", err)
	}
	if requests.Load() != 1 || len(*reported) != 1 {
		t.Fatalf("requests = %d, reports = %v", requests.Load(), *reported)
	}
}

func TestReadIconWithoutACacheStillValidatesTheIcon(t *testing.T) {
	service, requests, _ := iconService(t, IconCache{}, cachedIconSVG)
	if data, err := readIcon(t, service, acceptSVG); err != nil || string(data) != cachedIconSVG {
		t.Fatalf("read = %q, %v", data, err)
	}
	if _, err := readIcon(t, service, func([]byte) error { return errors.New("rejected") }); err == nil || requests.Load() != 2 {
		t.Fatalf("error = %v, requests = %d", err, requests.Load())
	}
}

func TestIconCacheKeepsEachAddressSeparate(t *testing.T) {
	cache := newIconCache(t)
	other := strings.Replace(cachedIconURL, "brand.svg", "other.svg", 1)
	seedIcon(t, cache, cachedIconURL, cachedIconSVG, 0)
	seedIcon(t, cache, other, `<svg viewBox="0 0 4 4"/>`, 0)
	first, _, err := cache.lookup(cachedIconURL, 1<<10)
	second, _, err2 := cache.lookup(other, 1<<10)
	if err != nil || err2 != nil || string(first) != cachedIconSVG || string(second) != `<svg viewBox="0 0 4 4"/>` {
		t.Fatalf("entries = %q, %q (%v, %v)", first, second, err, err2)
	}
}

func TestIconCachePrunesTheOldestEntriesToItsBounds(t *testing.T) {
	cache := newIconCache(t)
	cache.maxEntries, cache.maxBytes = 3, 1<<20
	var addresses []string
	for i := 0; i < 5; i++ {
		address := fmt.Sprintf("https://raw.githubusercontent.com/example/icons/main/%d.svg", i)
		addresses = append(addresses, address)
		// Entry 0 is the oldest, entry 4 the newest.
		seedIcon(t, cache, address, cachedIconSVG, time.Duration(10-i)*time.Hour)
	}
	if err := cache.store("https://raw.githubusercontent.com/example/icons/main/new.svg", []byte(cachedIconSVG)); err != nil {
		t.Fatal(err)
	}
	remaining := 0
	for _, address := range addresses {
		if data, _, err := cache.lookup(address, 1<<10); err != nil {
			t.Fatal(err)
		} else if data != nil {
			remaining++
			if address == addresses[0] || address == addresses[1] || address == addresses[2] {
				t.Fatalf("%s is old enough to have been pruned", address)
			}
		}
	}
	if remaining != 2 {
		t.Fatalf("%d older entries remain beside the new one, want 2 (3 in all)", remaining)
	}
	if data, _, err := cache.lookup("https://raw.githubusercontent.com/example/icons/main/new.svg", 1<<10); err != nil || data == nil {
		t.Fatalf("the entry just stored was pruned: %v", err)
	}
}

func TestIconCachePrunesByTotalSize(t *testing.T) {
	cache := newIconCache(t)
	cache.maxEntries, cache.maxBytes = 100, int64(len(cachedIconSVG))*2
	first := "https://raw.githubusercontent.com/example/icons/main/a.svg"
	second := "https://raw.githubusercontent.com/example/icons/main/b.svg"
	seedIcon(t, cache, first, cachedIconSVG, 2*time.Hour)
	seedIcon(t, cache, second, cachedIconSVG, time.Hour)
	if err := cache.store("https://raw.githubusercontent.com/example/icons/main/c.svg", []byte(cachedIconSVG)); err != nil {
		t.Fatal(err)
	}
	if data, _, err := cache.lookup(first, 1<<10); err != nil || data != nil {
		t.Fatalf("the oldest entry survived the size bound: %q, %v", data, err)
	}
	if data, _, err := cache.lookup(second, 1<<10); err != nil || data == nil {
		t.Fatalf("the newer entry was pruned: %q, %v", data, err)
	}
}

func TestIconCacheRemovesAbandonedStagingFiles(t *testing.T) {
	cache := newIconCache(t)
	seedIcon(t, cache, cachedIconURL, cachedIconSVG, 0)
	abandoned := filepath.Join(cache.directory, ".incoming-abandoned")
	recent := filepath.Join(cache.directory, ".incoming-recent")
	for name, age := range map[string]time.Duration{abandoned: 48 * time.Hour, recent: time.Minute} {
		if err := os.WriteFile(name, []byte("partial"), 0o600); err != nil {
			t.Fatal(err)
		}
		dated := iconClock.Add(-age)
		if err := os.Chtimes(name, dated, dated); err != nil {
			t.Fatal(err)
		}
	}
	if err := cache.store("https://raw.githubusercontent.com/example/icons/main/next.svg", []byte(cachedIconSVG)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(abandoned); !os.IsNotExist(err) {
		t.Fatalf("the abandoned staging file stayed (stat error %v)", err)
	}
	if _, err := os.Stat(recent); err != nil {
		t.Fatalf("a staging file another process may still write was removed: %v", err)
	}
}

func TestIconCacheLeavesNoStagingFileBehind(t *testing.T) {
	cache := newIconCache(t)
	seedIcon(t, cache, cachedIconURL, cachedIconSVG, 0)
	entries, err := os.ReadDir(cache.directory)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || strings.HasPrefix(entries[0].Name(), ".incoming-") {
		t.Fatalf("directory = %v, want only the published entry", entries)
	}
}

func TestIconCacheLeavesInstalledPackageUnchanged(t *testing.T) {
	if !installedpackagetest.Run(t) {
		return
	}
	cache, err := UserIconCache()
	if err != nil {
		t.Fatal(err)
	}
	installedpackagetest.Outside(t, cache.directory)
	service, _, reported := iconService(t, cache, cachedIconSVG)
	if data, err := readIcon(t, service, acceptSVG); err != nil || string(data) != cachedIconSVG {
		t.Fatalf("read = %q, %v", data, err)
	}
	path, err := cache.path(cachedIconURL)
	if err != nil {
		t.Fatal(err)
	}
	installedpackagetest.Outside(t, path)
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("the icon was not written to the user cache: %v", err)
	}
	if len(*reported) != 0 {
		t.Fatalf("unexpected reports: %v", *reported)
	}
}
