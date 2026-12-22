package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sort"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// buildSyncFingerprintKernel is the narrow Core capability used to compute
// build model sync fingerprints and watch path lists.
type buildSyncFingerprintKernel interface {
	BuildSyncFingerprint(ctx context.Context, manifest json.RawMessage, buildSystemID string, request core.BuildSyncFingerprintRequest) (core.BuildSyncFingerprint, error)
}

// buildSyncBaseline captures the applied inputs and digest of an instance's
// currently loaded model so an async refresh can detect external staleness
// without committing pending option edits.
type buildSyncBaseline struct {
	PluginID          string
	Version           string
	BuildSystemID     string
	ModelSource       string
	Root              string
	Manifest          json.RawMessage
	Options           map[string]json.RawMessage
	OptionFingerprint string
	Projects          []string
	ModelLoaded       bool
	ModelLoadSeq      uint64
	ModelVersion      uint64
	HasPendingOptions bool
	Fingerprint       string
}

func buildProjectPaths(projects []core.BuildProject) []string {
	if len(projects) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(projects))
	out := make([]string, 0, len(projects))
	for _, proj := range projects {
		if proj.Path == "" || proj.Path == "." || proj.Path == "./" {
			if _, dup := seen["."]; !dup {
				seen["."] = struct{}{}
				out = append(out, ".")
			}
			continue
		}
		rel := normalizeWatchRelPath(proj.Path)
		if rel == "" {
			continue
		}
		if _, dup := seen[rel]; dup {
			continue
		}
		seen[rel] = struct{}{}
		out = append(out, rel)
	}
	sort.Strings(out)
	return out
}

func normalizeSyncWatchPaths(paths []string) []string {
	if len(paths) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(paths))
	out := make([]string, 0, len(paths))
	for _, raw := range paths {
		rel := normalizeWatchRelPath(raw)
		if rel == "" {
			continue
		}
		if _, dup := seen[rel]; dup {
			continue
		}
		seen[rel] = struct{}{}
		out = append(out, rel)
	}
	sort.Strings(out)
	return out
}

func computeBuildSyncFingerprint(ctx context.Context, kernel Kernel, workspaceRoot string, inst buildInstance, projects []string) (core.BuildSyncFingerprint, bool, error) {
	if workspaceRoot == "" || len(inst.Manifest) == 0 || inst.BuildSystemID == "" {
		return core.BuildSyncFingerprint{}, false, nil
	}
	syncKernel, ok := kernel.(buildSyncFingerprintKernel)
	if !ok {
		return core.BuildSyncFingerprint{}, false, nil
	}
	root := inst.Root
	if root == "" {
		root = "."
	}
	res, err := syncKernel.BuildSyncFingerprint(ctx, inst.Manifest, inst.BuildSystemID, core.BuildSyncFingerprintRequest{
		WorkspaceRoot: workspaceRoot,
		Root:          root,
		Projects:      projects,
		Options:       inst.Options,
	})
	if err != nil {
		return core.BuildSyncFingerprint{}, false, err
	}
	res.Watch = normalizeSyncWatchPaths(res.Watch)
	return res, true, nil
}

func buildSyncWatchPathSet(instances []buildInstance) map[string]struct{} {
	var set map[string]struct{}
	for i := range instances {
		for _, rel := range instances[i].syncWatch {
			if rel == "" {
				continue
			}
			if set == nil {
				set = make(map[string]struct{})
			}
			set[rel] = struct{}{}
		}
	}
	return set
}

func syncWatchPathsUnder(dir string, watchPaths map[string]struct{}) []string {
	if dir == "" || len(watchPaths) == 0 {
		return nil
	}
	prefix := dir + "/"
	var out []string
	for rel := range watchPaths {
		if len(rel) > len(prefix) && rel[:len(prefix)] == prefix {
			out = append(out, rel)
		}
	}
	sort.Strings(out)
	return out
}

func instanceMatchesWatchedFile(inst buildInstance, relative, base string) bool {
	return slices.Contains(inst.syncWatch, relative) ||
		slices.Contains(inst.Markers, relative) ||
		slices.Contains(inst.Markers, base)
}

func allPathsCoveredBySyncWatch(paths, syncWatch []string) bool {
	if len(paths) == 0 || len(syncWatch) == 0 {
		return false
	}
	for _, rel := range paths {
		if !slices.Contains(syncWatch, rel) {
			return false
		}
	}
	return true
}

func snapshotBuildSyncBaselines(instances []buildInstance) map[string]buildSyncBaseline {
	if len(instances) == 0 {
		return nil
	}
	out := make(map[string]buildSyncBaseline, len(instances))
	for _, inst := range instances {
		var projects []string
		if inst.modelLoaded {
			projects = buildProjectPaths(inst.Model.Projects)
		}
		out[inst.ID] = buildSyncBaseline{
			PluginID:          inst.PluginID,
			Version:           inst.Version,
			BuildSystemID:     inst.BuildSystemID,
			ModelSource:       inst.ModelSource,
			Root:              inst.Root,
			Manifest:          inst.Manifest,
			Options:           inst.Options,
			OptionFingerprint: inst.OptionFingerprint,
			Projects:          projects,
			ModelLoaded:       inst.modelLoaded,
			ModelLoadSeq:      inst.modelLoadSeq,
			ModelVersion:      inst.modelVersion,
			HasPendingOptions: inst.pendingOptions != nil,
			Fingerprint:       inst.syncFingerprint,
		}
	}
	return out
}

func computeCurrentBuildSyncFingerprints(ctx context.Context, kernel Kernel, workspaceRoot string, detected []buildInstance, baselines map[string]buildSyncBaseline) (map[string]core.BuildSyncFingerprint, error) {
	if len(detected) == 0 || len(baselines) == 0 {
		return nil, nil
	}
	var results map[string]core.BuildSyncFingerprint
	var errs []error
	for _, inst := range detected {
		base, ok := baselines[inst.ID]
		if !ok {
			continue
		}
		sameOwner := base.PluginID == inst.PluginID &&
			base.Version == inst.Version &&
			base.BuildSystemID == inst.BuildSystemID &&
			base.ModelSource == inst.ModelSource
		if !sameOwner {
			continue
		}
		if base.ModelSource == "" || !base.ModelLoaded || base.Fingerprint == "" {
			continue
		}
		if base.ModelSource == "static" && !base.HasPendingOptions {
			continue
		}
		target := inst
		target.Root = base.Root
		target.Manifest = base.Manifest
		target.Options = base.Options
		res, computed, err := computeBuildSyncFingerprint(ctx, kernel, workspaceRoot, target, base.Projects)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if !computed {
			continue
		}
		if results == nil {
			results = make(map[string]core.BuildSyncFingerprint, len(detected))
		}
		results[inst.ID] = res
	}
	return results, errors.Join(errs...)
}

func preferSyncWatchPaths(primary, fallback []string) []string {
	if len(primary) > 0 {
		return primary
	}
	return fallback
}

func mergeExpectedWatch(existing, incoming []string) []string {
	if len(incoming) == 0 {
		return existing
	}
	merged := slices.Clone(existing)
	for _, rel := range incoming {
		if !slices.Contains(merged, rel) {
			merged = append(merged, rel)
		}
	}
	sort.Strings(merged)
	return merged
}

func syncBaselineMatchesInstance(baselines map[string]buildSyncBaseline, inst buildInstance) bool {
	if len(baselines) == 0 || inst.syncFingerprint == "" {
		return false
	}
	base, ok := baselines[inst.ID]
	if !ok {
		return false
	}
	return base.ModelLoaded &&
		base.Fingerprint != "" &&
		inst.modelLoadSeq == base.ModelLoadSeq &&
		inst.modelVersion == base.ModelVersion &&
		inst.syncFingerprint == base.Fingerprint
}
