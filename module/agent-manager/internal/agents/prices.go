package agents

import (
	"bytes"
	"compress/gzip"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// To refresh the bundled models.dev snapshot:
//
//	curl -fsSL https://models.dev/api.json | gzip -9n > desktop/internal/agents/bundled/models-dev-api.json.gz
//
// and update bundledPricesAt to the UTC timestamp of that fetch.
//
//go:embed bundled/models-dev-api.json.gz
var bundledPricesGz []byte

// bundledPricesAt is the UTC timestamp when bundled/models-dev-api.json.gz was fetched from
// models.dev. It dates the seeded file so older caches are upgraded and stale checks still
// refresh from models.dev once the snapshot ages past pricesRefreshInterval.
var bundledPricesAt = time.Date(2026, 12, 15, 16, 3, 32, 0, time.UTC)

// PricesFileName is the cached models.dev api.json filename stored inside the session record cache
// directory.
const PricesFileName = "models-dev-api.json"

const (
	// pricesRefreshInterval is how long a cached models.dev table stays fresh before a background
	// refresh is attempted.
	pricesRefreshInterval = 24 * time.Hour

	// maxPricesBytes matches Rust Core's MAX_PRICE_TABLE_BYTES (32 MiB).
	maxPricesBytes = 32 << 20
)

// modelsDevPricesURL is the upstream models.dev catalog endpoint; overridden in tests.
var modelsDevPricesURL = "https://models.dev/api.json"

// EnsurePricesFile ensures cacheDir contains a models.dev price table file, seeding or upgrading
// it from the bundled snapshot when missing, empty, or older than the snapshot. It returns the
// file path and whether the cached file is older than pricesRefreshInterval relative to now.
func EnsurePricesFile(cacheDir string, now time.Time) (path string, stale bool, err error) {
	if cacheDir == "" {
		return "", false, errors.New("agents: price cache directory is empty")
	}
	if err := os.MkdirAll(cacheDir, 0o700); err != nil {
		return "", false, fmt.Errorf("agents: create price cache directory: %w", err)
	}
	path = filepath.Join(cacheDir, PricesFileName)
	info, statErr := os.Stat(path)
	needsSeed := statErr != nil || info.Size() == 0 || info.ModTime().Before(bundledPricesAt)
	if needsSeed {
		raw, err := unpackBundledPrices()
		if err != nil {
			return "", false, err
		}
		if err := writePricesAtomically(path, raw, bundledPricesAt); err != nil {
			return "", false, err
		}
		return path, now.Sub(bundledPricesAt) >= pricesRefreshInterval, nil
	}
	return path, now.Sub(info.ModTime()) >= pricesRefreshInterval, nil
}

// RefreshPricesFile downloads the latest models.dev api.json into cacheDir when the cached copy is
// missing or older than pricesRefreshInterval. Invalid or oversized responses leave any existing
// cached file untouched.
func RefreshPricesFile(ctx context.Context, cacheDir string, client *http.Client, now time.Time) (path string, updated bool, err error) {
	if cacheDir == "" {
		return "", false, errors.New("agents: price cache directory is empty")
	}
	path = filepath.Join(cacheDir, PricesFileName)
	if info, statErr := os.Stat(path); statErr == nil && info.Size() > 0 && now.Sub(info.ModTime()) < pricesRefreshInterval {
		return path, false, nil
	}
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, modelsDevPricesURL, nil)
	if err != nil {
		return path, false, fmt.Errorf("agents: build prices request: %w", err)
	}
	req.Header.Set("User-Agent", "Lithe")
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return path, false, fmt.Errorf("agents: fetch models.dev prices: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return path, false, fmt.Errorf("agents: fetch models.dev prices: HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxPricesBytes+1))
	if err != nil {
		return path, false, fmt.Errorf("agents: read models.dev prices: %w", err)
	}
	if len(body) > maxPricesBytes {
		return path, false, fmt.Errorf("agents: models.dev prices exceed %d bytes", maxPricesBytes)
	}
	if err := validatePricesJSON(body); err != nil {
		return path, false, err
	}
	if err := os.MkdirAll(cacheDir, 0o700); err != nil {
		return path, false, fmt.Errorf("agents: create price cache directory: %w", err)
	}
	if err := writePricesAtomically(path, body, now); err != nil {
		return path, false, err
	}
	return path, true, nil
}

func unpackBundledPrices() ([]byte, error) {
	reader, err := gzip.NewReader(bytes.NewReader(bundledPricesGz))
	if err != nil {
		return nil, fmt.Errorf("agents: open bundled price snapshot: %w", err)
	}
	defer reader.Close()
	raw, err := io.ReadAll(io.LimitReader(reader, maxPricesBytes+1))
	if err != nil {
		return nil, fmt.Errorf("agents: unpack bundled price snapshot: %w", err)
	}
	if len(raw) > maxPricesBytes {
		return nil, fmt.Errorf("agents: bundled price snapshot exceeds %d bytes", maxPricesBytes)
	}
	if err := validatePricesJSON(raw); err != nil {
		return nil, err
	}
	return raw, nil
}

func validatePricesJSON(raw []byte) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' || !json.Valid(trimmed) {
		return errors.New("agents: price table payload is not a valid JSON object")
	}
	return nil
}

func writePricesAtomically(target string, data []byte, mtime time.Time) error {
	dir := filepath.Dir(target)
	tmp, err := os.CreateTemp(dir, ".models-dev-api-*.tmp")
	if err != nil {
		return fmt.Errorf("agents: create temp price file: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			// log-exempt: cleanup：best-effort removal of abandoned temp file on write failure
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		// log-exempt: cleanup：close failed temp file before returning write error
		_ = tmp.Close()
		return fmt.Errorf("agents: write temp price file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("agents: close temp price file: %w", err)
	}
	if !mtime.IsZero() {
		if err := os.Chtimes(tmpPath, mtime, mtime); err != nil {
			return fmt.Errorf("agents: timestamp temp price file: %w", err)
		}
	}
	if err := os.Rename(tmpPath, target); err != nil {
		return fmt.Errorf("agents: replace price file: %w", err)
	}
	cleanup = false
	return nil
}
