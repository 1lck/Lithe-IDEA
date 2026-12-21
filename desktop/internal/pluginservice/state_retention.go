package pluginservice

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
)

const stateRetentionTimeout = 10 * time.Second

type stateRetentionLockEntry struct {
	mu   sync.Mutex
	refs int
}

var stateRetentionLocks struct {
	mu    sync.Mutex
	paths map[string]*stateRetentionLockEntry
}

// lockStateRetentionParent serializes workspace-state enumeration and deletion
// across windows sharing the same plugin state directory while keeping map
// entries bounded to active operations.
func lockStateRetentionParent(parent string) func() {
	key := filepath.Clean(parent)
	stateRetentionLocks.mu.Lock()
	if stateRetentionLocks.paths == nil {
		stateRetentionLocks.paths = make(map[string]*stateRetentionLockEntry)
	}
	entry := stateRetentionLocks.paths[key]
	if entry == nil {
		entry = &stateRetentionLockEntry{}
		stateRetentionLocks.paths[key] = entry
	}
	entry.refs++
	stateRetentionLocks.mu.Unlock()
	entry.mu.Lock()
	return func() {
		entry.mu.Unlock()
		stateRetentionLocks.mu.Lock()
		entry.refs--
		if entry.refs == 0 {
			delete(stateRetentionLocks.paths, key)
		}
		stateRetentionLocks.mu.Unlock()
	}
}

func (s *Service) nowTime() time.Time {
	if s != nil && s.now != nil {
		return s.now()
	}
	return time.Now()
}

func unixSecondsClamped(t time.Time) uint64 {
	seconds := t.Unix()
	if seconds < 0 {
		return 0
	}
	return uint64(seconds)
}

func isSingleStateComponent(name string) bool {
	return name != "" && len(name) <= 255 && name != "." && name != ".." && !strings.ContainsAny(name, "/\\\x00")
}

func languageServerWorkspaceStatesDir(root, pluginID, languageID string) (string, error) {
	if root == "" || pluginID == "" || !isSingleStateComponent(languageID) {
		return "", errors.New("invalid language server workspace state path")
	}
	base := filepath.Clean(pluginpkg.StateRoot(root, pluginID))
	dir := filepath.Join(base, "servers", languageID, "workspaces")
	rel, err := filepath.Rel(base, dir)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", errors.New("language server workspace state directory escapes plugin state root")
	}
	return dir, nil
}

func languageServerWorkspaceStateDir(root, pluginID, languageID, workspacePath string) (string, error) {
	if workspacePath == "" {
		return "", errors.New("empty workspace path for language server state")
	}
	parent, err := languageServerWorkspaceStatesDir(root, pluginID, languageID)
	if err != nil {
		return "", err
	}
	return filepath.Join(parent, WorkspaceKey(workspacePath)), nil
}

// declaredLanguageServerStateRetention extracts the workspace retention policy
// from a Core-validated plugin manifest without re-validating policy bounds.
func declaredLanguageServerStateRetention(manifest json.RawMessage, languageID string) (core.LanguageServerStateRetention, bool) {
	if len(manifest) == 0 || languageID == "" {
		return core.LanguageServerStateRetention{}, false
	}
	var decoded struct {
		LanguageServers []struct {
			LanguageID string `json:"languageID"`
			State      *struct {
				Scope     string                             `json:"scope"`
				Retention *core.LanguageServerStateRetention `json:"retention"`
			} `json:"state"`
		} `json:"languageServers"`
	}
	if err := json.Unmarshal(manifest, &decoded); err != nil {
		return core.LanguageServerStateRetention{}, false
	}
	for _, server := range decoded.LanguageServers {
		if server.LanguageID == languageID && server.State != nil && server.State.Scope == "workspace" && server.State.Retention != nil {
			return *server.State.Retention, true
		}
	}
	return core.LanguageServerStateRetention{}, false
}

func (s *Service) reportStateRetentionFailed(ctx context.Context, err error) {
	if err == nil {
		return
	}
	// log-exempt: 用户取消：工作区关闭或调用方取消了语言服务器启动。
	if errors.Is(err, context.Canceled) {
		return
	}
	if s != nil && s.StateRetentionFailed != nil {
		s.StateRetentionFailed(ctx, err)
	}
}

// touchLanguageServerWorkspaceState refreshes the directory's own modification
// time on each start so retention sees active use even when the server only
// writes into subdirectories.
func (s *Service) touchLanguageServerWorkspaceState(ctx context.Context, directory string) {
	now := s.nowTime()
	err := os.Chtimes(directory, now, now)
	if err == nil {
		return
	}
	// log-exempt: 预期的缺失：工作区状态目录尚未创建或已被移除。
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	s.reportStateRetentionFailed(ctx, err)
}

func (s *Service) activeLanguageServerWorkspaceKeys(pluginID, languageID string, extraWorkspaces ...string) []string {
	keys := make(map[string]struct{})
	add := func(workspacePath string) {
		if workspacePath != "" {
			keys[WorkspaceKey(workspacePath)] = struct{}{}
		}
	}
	for _, workspacePath := range extraWorkspaces {
		add(workspacePath)
	}
	if s != nil && s.Contexts != nil {
		for _, workspacePath := range s.Contexts.workspaceRoots() {
			add(workspacePath)
		}
	}
	if s != nil {
		s.lsMu.Lock()
		for _, session := range s.lsSessions {
			if session.PluginID == pluginID && session.LanguageID == languageID {
				add(session.workspace)
			}
		}
		s.lsMu.Unlock()
	}
	result := make([]string, 0, len(keys))
	for key := range keys {
		result = append(result, key)
	}
	slices.Sort(result)
	return result
}

// PruneLanguageServerState lists real per-workspace state directories under the
// host-owned plugin state storage, asks Core which inactive entries have
// expired, and deletes only directories it observed and that remain inactive.
func (s *Service) PruneLanguageServerState(ctx context.Context, pluginID, languageID string, retention core.LanguageServerStateRetention, extraActiveWorkspaces ...string) ([]string, error) {
	if s == nil || s.kernel == nil || s.Root == "" {
		return nil, nil
	}
	parent, err := languageServerWorkspaceStatesDir(s.Root, pluginID, languageID)
	if err != nil {
		return nil, err
	}
	unlock := lockStateRetentionParent(parent)
	defer unlock()

	dirEntries, err := os.ReadDir(parent)
	if err != nil {
		// log-exempt: 预期的缺失：该语言服务器尚未创建任何工作区状态目录。
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var (
		entries []core.LanguageServerStateEntry
		errs    []error
	)
	listed := make(map[string]bool, len(dirEntries))
	for _, de := range dirEntries {
		name := de.Name()
		if !isSingleStateComponent(name) {
			continue
		}
		if kind := de.Type(); kind != 0 && (kind&(os.ModeSymlink|os.ModeIrregular) != 0 || !de.IsDir()) {
			continue
		}
		info, statErr := os.Lstat(filepath.Join(parent, name))
		if statErr != nil {
			// log-exempt: 预期的缺失：状态目录在枚举期间已被移除。
			if errors.Is(statErr, fs.ErrNotExist) {
				continue
			}
			errs = append(errs, statErr)
			continue
		}
		if !info.IsDir() || info.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
			continue
		}
		listed[name] = true
		entries = append(entries, core.LanguageServerStateEntry{
			Name:                    name,
			LastModifiedUnixSeconds: unixSecondsClamped(info.ModTime()),
		})
	}
	if len(entries) == 0 {
		return nil, errors.Join(errs...)
	}

	activeNames := s.activeLanguageServerWorkspaceKeys(pluginID, languageID, extraActiveWorkspaces...)
	activeSet := make(map[string]bool, len(activeNames))
	for _, key := range activeNames {
		activeSet[key] = true
	}
	expired, err := s.kernel.PlanLanguageServerStateRetention(ctx, core.LanguageServerStateRetentionRequest{
		Retention:      retention,
		NowUnixSeconds: unixSecondsClamped(s.nowTime()),
		Entries:        entries,
		ActiveNames:    activeNames,
	})
	if err != nil {
		return nil, errors.Join(append(errs, err)...)
	}

	cleanParent := filepath.Clean(parent)
	var removed []string
	for _, name := range expired {
		if !isSingleStateComponent(name) || !listed[name] || activeSet[name] {
			continue
		}
		target := filepath.Join(cleanParent, name)
		if filepath.Clean(filepath.Dir(target)) != cleanParent {
			continue
		}
		info, statErr := os.Lstat(target)
		if statErr != nil {
			// log-exempt: 预期的缺失：过期工作区状态目录在删除前已不存在。
			if errors.Is(statErr, fs.ErrNotExist) {
				continue
			}
			errs = append(errs, statErr)
			continue
		}
		if !info.IsDir() || info.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
			continue
		}
		if rmErr := os.RemoveAll(target); rmErr != nil {
			errs = append(errs, rmErr)
			continue
		}
		removed = append(removed, name)
	}
	return removed, errors.Join(errs...)
}

func (s *Service) pruneLanguageServerState(ctx context.Context, pluginID, languageID string, retention core.LanguageServerStateRetention, activeWorkspace string) {
	pruneCtx, cancel := context.WithTimeout(ctx, stateRetentionTimeout)
	defer cancel()
	if _, err := s.PruneLanguageServerState(pruneCtx, pluginID, languageID, retention, activeWorkspace); err != nil {
		s.reportStateRetentionFailed(ctx, err)
	}
}

// ResetLanguageServerState deletes one workspace's language server state
// directory inside the host-owned plugin state storage. Symlinks and irregular
// entries are refused without touching their targets.
func (s *Service) ResetLanguageServerState(pluginID, languageID, workspacePath string) error {
	if s == nil || s.Root == "" {
		return errors.New("plugin service has no state root")
	}
	parent, err := languageServerWorkspaceStatesDir(s.Root, pluginID, languageID)
	if err != nil {
		return err
	}
	target, err := languageServerWorkspaceStateDir(s.Root, pluginID, languageID, workspacePath)
	if err != nil {
		return err
	}
	unlock := lockStateRetentionParent(parent)
	defer unlock()

	info, err := os.Lstat(target)
	if err != nil {
		// log-exempt: 预期的缺失：该工作区尚未创建语言服务器状态目录。
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	if !info.IsDir() || info.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
		return fmt.Errorf("refusing to reset non-directory language server state entry")
	}
	return os.RemoveAll(target)
}
