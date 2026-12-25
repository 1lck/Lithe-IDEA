// Package appearance adapts native configuration files and Viva colors to
// Core's theme rules. Published palettes are immutable and never own files.
package appearance

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/1lck/Lithe-IDEA/desktop/internal/configfile"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/nativeroot"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

// Preferences reads only the theme and editor color settings. The workbench
// settings writer is the only owner allowed to change them.
type Preferences struct {
	Mode   string           `json:"theme,omitempty"`
	Config core.ThemeConfig `json:"themeConfig,omitzero"`
	Editor struct {
		Colors map[string]string `json:"syntaxColors,omitempty"`
	} `json:"editorPreferences,omitzero"`
}

// Sources belongs to one bounded read. The captured identities are used
// again for conditional writes, never exposed as a mutable document to UI.
type Sources struct {
	Input     core.ThemeInput
	Plan      core.ThemeReadPlan
	Overrides configfile.Snapshot
	files     map[string]configfile.Snapshot
	dir       string
}

// Read observes a platform preference root, never an installed application or plugin
// directory. Files outlive all windows. They are not build or signing inputs.
func Read(ctx context.Context, dir string, plugins []core.ThemePlugin, native []*string, systemDark bool) (*Sources, error) {
	var preferences Preferences
	disk := store.At(dir)
	if _, err := disk.Load("settings.json", &preferences); err != nil {
		return nil, err
	}
	// Unknown preferences are preserved by Store. A recognized key with
	// an unreadable type is unsafe to use as a new selection or baseline.
	if err := disk.Unread("settings.json"); err != nil {
		return nil, err
	}
	client := core.NewClient()
	bounds, err := client.ThemeReadPlan(ctx, nil)
	if err != nil {
		return nil, err
	}
	names, err := directoryEntries(dir, bounds)
	if err != nil {
		return nil, err
	}
	plan := bounds
	if len(names) > 0 {
		plan, err = client.ThemeReadPlan(ctx, names)
		if err != nil {
			return nil, err
		}
	}
	s := &Sources{Plan: plan, dir: dir, files: make(map[string]configfile.Snapshot)}
	s.Input = core.ThemeInput{
		Mode: preferences.Mode, Config: preferences.Config, SystemDark: systemDark,
		Files: make(map[string]string), ReadErrors: make(map[string]string),
		Plugins: plugins, NativeANSI: native, SyntaxOverrides: preferences.Editor.Colors,
	}
	remaining := plan.MaxTotal
	read := func(name, id string) (configfile.Snapshot, *string) {
		snap, err := configfile.Capture(ctx, dir, name, min(plan.MaxBytes, remaining))
		var content *string
		if err == nil {
			content, err = snap.Text()
		}
		if err != nil {
			// Return stable facts to Core. A single unreadable file must not
			// prevent validation of another, or turn a failed read into a reset.
			kind := "read"
			switch {
			case errors.Is(err, configfile.ErrTooLarge):
				kind = "size"
			case errors.Is(err, configfile.ErrEncoding):
				kind = "encoding"
			}
			s.Input.ReadErrors[id] = kind
		}
		if content != nil {
			remaining -= int64(len(*content))
		}
		return snap, content
	}
	s.Overrides, s.Input.Overrides = read(plan.Overrides, "overrides.json")
	for _, entry := range plan.Files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if remaining <= 0 {
			return nil, configfile.ErrTooLarge
		}
		snapshot, text := read(entry.Name, entry.ID)
		s.files[entry.Name] = snapshot
		if text != nil {
			s.Input.Files[entry.ID] = *text
		}
	}
	return s, ctx.Err()
}

func directoryEntries(dir string, plan core.ThemeReadPlan) (names []string, err error) {
	// log-exempt: 预期的缺失：首次使用时配置目录或主题子目录可能尚未创建。
	root, err := nativeroot.Open(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	info, err := root.Lstat(plan.Directory)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, configfile.ErrTarget
	}
	folder, err := root.Open(plan.Directory)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, folder.Close()) }()
	current, err := folder.Stat()
	if err != nil {
		return nil, err
	}
	if !os.SameFile(current, info) {
		return nil, configfile.ErrConflict
	}
	names, err = folder.Readdirnames(plan.MaxEntries + 1)
	// log-exempt: 预期的缺失：空目录没有候选主题。
	if errors.Is(err, io.EOF) {
		return names, nil
	}
	return names, err
}

// ReadDocument reads only the explicit input operand. For a local file,
// also return the ID from Core's directory plan. Comparing captured files
// handles case-insensitive names and alternate spellings of the parent.
func (s *Sources) ReadDocument(ctx context.Context, path string) (text *string, localID string, err error) {
	path, err = filepath.Abs(path)
	if err != nil {
		return nil, "", err
	}
	snap, err := configfile.Capture(ctx, filepath.Dir(path), filepath.Base(path), s.Plan.MaxBytes)
	if err != nil {
		return nil, "", err
	}
	if !snap.Exists() {
		return nil, "", os.ErrNotExist
	}
	text, err = snap.Text()
	if err != nil {
		return nil, "", err
	}
	revision := snap.Revision()
	for _, entry := range s.Plan.Files {
		file := s.files[entry.Name]
		if file.Path() == path || file.Revision().Equal(revision) {
			return text, entry.ID, nil
		}
	}
	return text, "", nil
}

// Write uses the exact baseline read by the caller. A new file must still
// be absent at commit. Replacements retain permissions and check the bytes.
func (s *Sources) Write(ctx context.Context, plan core.ThemeEdit, check func() error) (err error) {
	if !plan.OK || plan.Target == "" {
		return configfile.ErrTarget
	}
	snapshot, found := s.files[plan.Target]
	if plan.Target == s.Plan.Overrides {
		snapshot, found = s.Overrides, true
	} else {
		if filepath.Dir(filepath.FromSlash(plan.Target)) != s.Plan.Directory {
			return configfile.ErrTarget
		}
		if !found {
			if plan.Remove {
				return configfile.ErrConflict
			}
			// configfile.Replace creates missing parents inside the open
			// preference root only after confirming the captured absence.
			snapshot, err = configfile.Capture(ctx, s.dir, plan.Target, s.Plan.MaxBytes)
			if err != nil {
				return err
			}
			if snapshot.Exists() {
				return configfile.ErrConflict
			}
			// Recheck the proposed directory through Core. Even ignored
			// files created since the initial scan consume entry slots.
			names, err := directoryEntries(s.dir, s.Plan)
			if err != nil {
				return err
			}
			if _, err = core.NewClient().ThemeReadPlan(ctx, append(names, filepath.Base(plan.Target))); err != nil {
				return err
			}
		}
	}
	if plan.Remove {
		_, err = snapshot.Remove(ctx, check)
	} else {
		_, err = snapshot.Replace(ctx, []byte(plan.Content), check)
	}
	if err != nil {
		return fmt.Errorf("theme publication: %w", err)
	}
	return nil
}
