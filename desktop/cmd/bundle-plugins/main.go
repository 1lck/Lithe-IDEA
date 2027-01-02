// Command bundle-plugins turns a catalog and signed packages into build-only
// inputs. No checkout path or runtime-editable catalog ships with the client.
package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/marketplace"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginicons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugininstall"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugintrust"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

// maxIconBytes keeps the icons of every module well inside the 64 KiB index.
const maxIconBytes = 8 << 10

// maxListingBytes bounds a module's listing file and each overview it names, for the same reason.
const maxListingBytes = 4 << 10

type catalog struct {
	SchemaVersion int `json:"schemaVersion"`
	Plugins       []struct {
		ID             string `json:"id"`
		Version        string `json:"version"`
		DefaultBundled bool   `json:"defaultBundled"`
		Optional       bool   `json:"optional,omitempty"`
		UpdateOnly     bool   `json:"updateOnly,omitempty"`
		Target         string `json:"target,omitempty"`
		LocalArchive   string `json:"localArchive"`
		// Icon is the listing's SVG or PNG in the module sources, not a file of the package.
		Icon string `json:"icon,omitempty"`
		// Listing is the module's description of itself, beside the icon and outside the package too.
		Listing string `json:"listing,omitempty"`
	} `json:"plugins"`
}

func main() {
	if len(os.Args) != 4 {
		fmt.Fprintln(os.Stderr, "usage: bundle-plugins CATALOG GOOS-GOARCH OUTPUT")
		os.Exit(2)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	err := stage(ctx, os.Args[1], os.Args[2], os.Args[3])
	cancel()
	if err != nil {
		fmt.Fprintln(os.Stderr, "bundle plugins:", err)
		os.Exit(1)
	}
}

func stage(ctx context.Context, manifest, target, output string) (err error) {
	data, err := os.ReadFile(manifest)
	if err != nil {
		return err
	}
	var list catalog
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&list); err != nil {
		return err
	}
	if decoder.Decode(new(any)) != io.EOF || list.SchemaVersion != 1 || list.Plugins == nil {
		return errors.New("invalid official distribution catalog")
	}
	artifactRoot := os.Getenv("LITHE_OFFICIAL_PLUGIN_ROOT")
	if artifactRoot == "" {
		artifactRoot = filepath.Dir(manifest)
	}
	root, err := os.OpenRoot(artifactRoot)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	iconRoot := os.Getenv("LITHE_OFFICIAL_PLUGIN_ICON_ROOT")
	if iconRoot == "" {
		iconRoot = filepath.Dir(manifest)
	}
	iconFiles, err := os.OpenRoot(iconRoot)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, iconFiles.Close()) }()
	if err := os.Mkdir(output, 0o700); err != nil {
		return err
	}
	work, err := os.MkdirTemp("", "lithe-bundle-review-")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(work)) }()
	kernel := core.NewClient()
	installer := plugininstall.New(kernel, pluginservice.NewReviewer(kernel), plugintrust.New(store.At(work)), pluginhost.Declared())
	index := make([]plugininstall.Bundle, 0, len(list.Plugins))
	// Only the release job or local packager supplies this independent keyring.
	var keys map[string]string
	if raw := os.Getenv("LITHE_PLUGIN_PUBLISHER_KEYS"); raw != "" {
		if err := json.Unmarshal([]byte(raw), &keys); err != nil {
			return fmt.Errorf("LITHE_PLUGIN_PUBLISHER_KEYS: %w", err)
		}
	}
	seen := make(map[string]bool)
	versions := make(map[[2]string]bool)
	for _, entry := range list.Plugins {
		modes := 0
		if entry.DefaultBundled {
			modes++
		}
		if entry.Optional {
			modes++
		}
		if entry.UpdateOnly {
			modes++
		}
		if modes > 1 {
			return fmt.Errorf("conflicting distribution flags for %q", entry.ID)
		}
		if modes == 0 || (entry.Target != "" && entry.Target != target) {
			continue
		}
		key := strings.ToLower(entry.ID)
		identity := [2]string{key, entry.Version}
		if entry.ID == "" || entry.Version == "" || versions[identity] || (!entry.UpdateOnly && seen[key]) {
			return fmt.Errorf("missing or duplicate bundled identity: %q", entry.ID)
		}
		versions[identity] = true
		if !entry.UpdateOnly {
			seen[key] = true
		}
		if _, err := pluginpkg.ValidatePath(entry.LocalArchive); err != nil {
			return err
		}
		name := fmt.Sprintf("%d.zip", len(index))
		archive := filepath.Join(output, name)
		digest, err := stageArchive(ctx, root, filepath.FromSlash(entry.LocalArchive), archive)
		if err != nil {
			return fmt.Errorf("%s: %w", entry.ID, err)
		}
		plan, err := installer.Prepare(ctx, plugininstall.Request{Root: work, ArchivePath: archive, Source: plugintrust.Disk,
			ExpectedID: entry.ID, ExpectedVersion: entry.Version, ArchiveSHA256: digest})
		if err != nil {
			return fmt.Errorf("review %s: %w", entry.ID, err)
		}
		bundle, verifyErr := pluginservice.PinBundle(ctx, plan, keys)
		if err := errors.Join(verifyErr, installer.Discard(plan)); err != nil {
			return fmt.Errorf("verify publisher and package for %s (check LITHE_PLUGIN_PUBLISHER_KEYS): %w", entry.ID, err)
		}
		if entry.UpdateOnly {
			bundle.UpdateOnly = true
			if err := os.Remove(archive); err != nil {
				return err
			}
		} else {
			state, err := kernel.ReadInstalledPluginSettingsState(ctx, plan.Manifest, plan.ID, plan.Version)
			if err != nil {
				return fmt.Errorf("read listing for %s: %w", entry.ID, err)
			}
			bundle.DisplayName, bundle.Vendor = state.Metadata.DisplayName, state.Metadata.Vendor
			bundle.Archive = name
			bundle.Optional = entry.Optional
			if entry.Icon != "" {
				if bundle.Icon, err = readIcon(iconFiles, entry.Icon); err != nil {
					return fmt.Errorf("icon of %s: %w", entry.ID, err)
				}
			}
			if entry.Listing != "" {
				if bundle.Listing, err = readListing(iconFiles.FS(), entry.Listing); err != nil {
					return fmt.Errorf("listing of %s: %w", entry.ID, err)
				}
			}
		}
		index = append(index, bundle)
	}
	encoded, err := json.Marshal(index)
	if err != nil {
		return err
	}
	if len(encoded) > 64<<10 {
		return errors.New("bundled plugin index exceeds 64 KiB")
	}
	return os.WriteFile(filepath.Join(output, "index.json"), encoded, 0o600)
}

// readIcon returns the SVG or PNG at name once the renderer has compiled it, so a listing
// icon the client cannot draw fails the build instead of showing initials.
func readIcon(root *os.Root, name string) ([]byte, error) {
	if _, err := pluginpkg.ValidatePath(name); err != nil {
		return nil, err
	}
	var icon bytes.Buffer
	if err := copyFile(root.FS(), name, &icon, maxIconBytes); err != nil {
		return nil, err
	}
	if _, err := pluginicons.Compile(name, icon.Bytes()); err != nil {
		return nil, err
	}
	return icon.Bytes(), nil
}

// readListing returns the listing at name with the text of the overviews it names in place of
// their file names, which are relative to the listing.
func readListing(files fs.FS, name string) (*plugininstall.Listing, error) {
	read := func(name string) (string, error) {
		if _, err := pluginpkg.ValidatePath(name); err != nil {
			return "", err
		}
		var text bytes.Buffer
		if err := copyFile(files, name, &text, maxListingBytes); err != nil {
			return "", err
		}
		if !utf8.Valid(text.Bytes()) || len(bytes.TrimSpace(text.Bytes())) == 0 {
			return "", fmt.Errorf("%s is empty or not UTF-8", name)
		}
		return text.String(), nil
	}
	data, err := read(name)
	if err != nil {
		return nil, err
	}
	var listing plugininstall.Listing
	decoder := json.NewDecoder(strings.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&listing); err != nil {
		return nil, err
	}
	if decoder.Decode(new(any)) != io.EOF || strings.TrimSpace(listing.Description) == "" {
		return nil, errors.New("a listing is one object with a description")
	}
	if listing.Homepage != "" {
		if home, err := url.Parse(listing.Homepage); err != nil || home.Scheme != "https" || home.Host == "" {
			return nil, fmt.Errorf("homepage %q is not an https address", listing.Homepage)
		}
	}
	directory := path.Dir(name)
	if listing.Overview != "" {
		if listing.Overview, err = read(path.Join(directory, listing.Overview)); err != nil {
			return nil, err
		}
	}
	for language, file := range listing.LocalizedOverviews {
		if listing.LocalizedOverviews[language], err = read(path.Join(directory, file)); err != nil {
			return nil, err
		}
	}
	return &listing, nil
}

func stageArchive(ctx context.Context, root *os.Root, source, dest string) (string, error) {
	info, err := root.Lstat(source)
	if err != nil {
		return "", err
	}
	file, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", err
	}
	hash := sha256.New()
	out := io.MultiWriter(file, hash)
	switch {
	case info.IsDir():
		var dir *os.Root
		dir, err = root.OpenRoot(source)
		if err == nil {
			err = errors.Join(zipDirectory(ctx, dir.FS(), out), dir.Close())
		}
	case info.Mode().IsRegular():
		err = copyFile(root.FS(), filepath.ToSlash(source), out, marketplace.MaxArchiveBytes)
	default:
		err = pluginpkg.ErrSpecialFile
	}
	if err := errors.Join(err, file.Close()); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", hash.Sum(nil)), nil
}

// Keep executable bits but not local timestamps, owners or absolute paths.
func zipDirectory(ctx context.Context, dir fs.FS, out io.Writer) error {
	writer := zip.NewWriter(out)
	var count int
	var size int64
	err := fs.WalkDir(dir, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if !entry.Type().IsRegular() {
			return pluginpkg.ErrSpecialFile
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		count++
		size += info.Size()
		if count > pluginpkg.MaxEntries || size > pluginpkg.MaxExtractedBytes || info.Size() > pluginpkg.MaxFileBytes {
			return pluginpkg.ErrArchiveTooLarge
		}
		header := &zip.FileHeader{Name: name, Method: zip.Deflate}
		header.SetMode(info.Mode().Perm())
		member, err := writer.CreateHeader(header)
		if err != nil {
			return err
		}
		return copyFile(dir, name, member, info.Size())
	})
	return errors.Join(err, writer.Close())
}

func copyFile(dir fs.FS, name string, out io.Writer, limit int64) error {
	file, err := dir.Open(name)
	if err != nil {
		return err
	}
	n, err := io.Copy(out, io.LimitReader(file, limit+1))
	if n > limit {
		err = pluginpkg.ErrArchiveTooLarge
	}
	return errors.Join(err, file.Close())
}
