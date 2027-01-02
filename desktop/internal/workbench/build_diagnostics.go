package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/buildprocess"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/plugindiag"
)

// buildDiagnosticOutputBytes caps captured build output passed to Core
// build.decodeDiagnostics (well under Core's 32 MiB MAX_OUTPUT_BYTES).
const buildDiagnosticOutputBytes = buildOutputBytes

// buildDiagnosticsKernel is the narrow Core capability used to decode build
// output into workspace-relative diagnostics.
type buildDiagnosticsKernel interface {
	DecodeBuildDiagnostics(ctx context.Context, manifest json.RawMessage, buildSystemID string, request core.BuildDecodeDiagnosticsRequest) ([]core.BuildDiagnostic, error)
}

// buildDiagnosticOutput captures bounded stdout and stderr separately so
// concurrent process pipes never interleave mid-line.
type buildDiagnosticOutput struct {
	mu                sync.Mutex
	stdout            strings.Builder
	stderr            strings.Builder
	stdoutEndsNewline bool
	capped            bool
}

func (o *buildDiagnosticOutput) append(stream buildprocess.Stream, text string) {
	if text == "" {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.capped {
		return
	}
	// Reserve one byte when both streams may be present so inserting '\n'
	// between stdout and stderr in text() never exceeds the byte cap.
	sep := 0
	if (o.stdout.Len() > 0 || stream == buildprocess.Stdout) && (o.stderr.Len() > 0 || stream == buildprocess.Stderr) {
		sep = 1
	}
	remaining := buildDiagnosticOutputBytes - o.stdout.Len() - o.stderr.Len() - sep
	if remaining <= 0 {
		o.capped = true
		return
	}
	target := &o.stdout
	if stream == buildprocess.Stderr {
		target = &o.stderr
	}
	if len(text) > remaining {
		o.capped = true
		if cut := strings.LastIndexByte(text[:remaining], '\n'); cut >= 0 {
			text = text[:cut+1]
		} else if target.Len() > 0 {
			return
		} else {
			end := remaining
			for end > 0 && end < len(text) && !utf8.RuneStart(text[end]) {
				end--
			}
			text = text[:end]
		}
	}
	if text == "" {
		return
	}
	target.WriteString(text)
	if stream != buildprocess.Stderr {
		o.stdoutEndsNewline = text[len(text)-1] == '\n'
	}
}

func (o *buildDiagnosticOutput) text() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.stderr.Len() == 0 {
		return o.stdout.String()
	}
	if o.stdout.Len() == 0 {
		return o.stderr.String()
	}
	var combined strings.Builder
	extra := 0
	if !o.stdoutEndsNewline {
		extra = 1
	}
	combined.Grow(o.stdout.Len() + extra + o.stderr.Len())
	combined.WriteString(o.stdout.String())
	if !o.stdoutEndsNewline {
		combined.WriteByte('\n')
	}
	combined.WriteString(o.stderr.String())
	return combined.String()
}

func isBuildDiagnosticsUnavailable(err error) bool {
	var rejected *core.MarketplaceRejection
	return errors.As(err, &rejected) && rejected.Code == core.CodeBuildUnavailable
}

func hasBuildInstance(instances []buildInstance, id string) bool {
	return slices.ContainsFunc(instances, func(inst buildInstance) bool {
		return inst.ID == id
	})
}

func sameBuildInstanceOwner(a, b buildInstance) bool {
	return a.ID == b.ID &&
		a.PluginID == b.PluginID &&
		a.Version == b.Version &&
		a.BuildSystemID == b.BuildSystemID &&
		a.ModelSource == b.ModelSource &&
		a.OptionFingerprint == b.OptionFingerprint
}

func hasMatchingBuildInstanceOwner(instances []buildInstance, target buildInstance) bool {
	return slices.ContainsFunc(instances, func(inst buildInstance) bool {
		return sameBuildInstanceOwner(inst, target)
	})
}

func opStopped(op *buildOperation) bool {
	if op == nil || op.stopped == nil {
		return false
	}
	select {
	case <-op.stopped:
		return true
	default:
		return false
	}
}

func buildDiagnosticSeverity(severity string) plugindiag.Severity {
	switch strings.ToLower(strings.TrimSpace(severity)) {
	case "error":
		return plugindiag.SeverityError
	case "warning":
		return plugindiag.SeverityWarning
	case "hint":
		return plugindiag.SeverityHint
	default:
		return plugindiag.SeverityInformation
	}
}

func buildDiagnosticsSet(root, source string, diagnostics []core.BuildDiagnostic) (*plugindiag.Set, error) {
	byFile := make(map[string][]plugindiag.Diagnostic)
	for _, diag := range diagnostics {
		rel := path.Clean(strings.ReplaceAll(diag.Path, "\\", "/"))
		nativeRel := filepath.FromSlash(rel)
		if rel == "" || rel == "." || rel == ".." || strings.HasPrefix(rel, "../") || strings.HasPrefix(rel, "/") || filepath.IsAbs(nativeRel) || filepath.VolumeName(nativeRel) != "" {
			continue
		}
		if diag.Line < 1 || strings.TrimSpace(diag.Message) == "" {
			continue
		}
		column := 0
		if diag.Column != nil && *diag.Column >= 1 {
			column = *diag.Column - 1
		}
		fileKey := filepath.Clean(filepath.Join(root, filepath.FromSlash(rel)))
		byFile[fileKey] = append(byFile[fileKey], plugindiag.Diagnostic{
			FileKey:     fileKey,
			DisplayPath: rel,
			Line:        diag.Line - 1,
			Column:      column,
			Severity:    buildDiagnosticSeverity(diag.Severity),
			Message:     diag.Message,
			Source:      source,
		})
	}
	files := make([]string, 0, len(byFile))
	for file := range byFile {
		files = append(files, file)
	}
	sort.Strings(files)
	set := plugindiag.NewSet()
	for _, file := range files {
		if err := set.Replace(file, byFile[file]); err != nil {
			return nil, err
		}
	}
	return set, nil
}

// decodeBuildDiagnostics asks Core to extract workspace-relative diagnostics
// from captured build task output. It returns (nil, false) when decoding is
// unavailable, skipped due to cancellation, or failed (fail-closed so existing
// diagnostics remain visible).
func (a *App) decodeBuildDiagnostics(ctx, prepare context.Context, p *project, op *buildOperation, kernel Kernel, instance buildInstance, output string) ([]core.BuildDiagnostic, bool) {
	dec, ok := kernel.(buildDiagnosticsKernel)
	if !ok {
		return nil, false
	}
	for _, err := range []error{prepare.Err(), ctx.Err(), p.ctx.Err()} {
		if errors.Is(err, context.DeadlineExceeded) {
			a.backgroundFailedIn(ctx, "build_diagnostics_decode", p.logError(err))
			return nil, false
		}
	}
	// log-exempt: 用户取消：构建任务被取消或项目已关闭，放弃诊断解码结果。
	if prepare.Err() != nil || ctx.Err() != nil || p.ctx.Err() != nil {
		return nil, false
	}
	decodeBase := core.WithOrigin(p.ctx, core.OriginOf(ctx))
	decodeBounded, cancel := context.WithTimeout(decodeBase, kernelCallTimeout)
	defer cancel()
	decodeCtx, release := op.bind(decodeBounded)
	defer release()
	diagnostics, err := dec.DecodeBuildDiagnostics(decodeCtx, instance.Manifest, instance.BuildSystemID, core.BuildDecodeDiagnosticsRequest{
		WorkspaceRoot: p.root,
		Root:          instance.Root,
		Output:        output,
	})
	if err != nil {
		// log-exempt: 预期的缺失：未声明 diagnostics 的构建系统返回 plugin.build.unavailable，不视作解码失败。
		if isBuildDiagnosticsUnavailable(err) {
			return nil, false
		}
		// log-exempt: 用户取消：构建任务被取消或项目已关闭，放弃诊断解码结果。
		if (errors.Is(p.ctx.Err(), context.Canceled) || opStopped(op) || errors.Is(prepare.Err(), context.Canceled)) && errors.Is(err, context.Canceled) {
			return nil, false
		}
		a.backgroundFailedIn(decodeCtx, "build_diagnostics_decode", p.logError(err))
		return nil, false
	}
	return diagnostics, true
}

// applyBuildDiagnostics atomically replaces one build instance's diagnostics
// on the window thread before the build operation is released.
func (a *App) applyBuildDiagnostics(p *project, op *buildOperation, startGen uint64, instance buildInstance, diagnostics []core.BuildDiagnostic) {
	if a.project != p || !p.build.owns(op) || op.cancelled || p.build.generation != startGen || !hasMatchingBuildInstanceOwner(p.build.instances, instance) {
		return
	}
	if len(diagnostics) == 0 {
		if op.ide != nil {
			op.ide.diagnostics = plugindiag.NewSet()
		}
		if _, exists := a.buildDiagnostics[instance.ID]; exists {
			delete(a.buildDiagnostics, instance.ID)
			if len(a.buildDiagnostics) == 0 {
				a.buildDiagnostics = nil
			}
			a.refreshOpenDocumentMarkers()
			a.markProblemsChanged()
		}
		return
	}
	source := instance.System.DisplayName
	if source == "" {
		source = instance.BuildSystemID
	}
	set, err := buildDiagnosticsSet(p.root, source, diagnostics)
	if err != nil {
		a.backgroundFailed("build_diagnostics", p.logError(err))
		return
	}
	if a.buildDiagnostics == nil {
		a.buildDiagnostics = make(map[string]*plugindiag.Set)
	}
	a.buildDiagnostics[instance.ID] = set
	if op.ide != nil {
		op.ide.diagnostics = set
	}
	a.refreshOpenDocumentMarkers()
	a.markProblemsChanged()
}

// applyFailedRunDiagnostics publishes compiler diagnostics decoded from a
// failed run or run-preparation step without wiping pre-existing Problems
// diagnostics when the failure emitted no compiler diagnostics.
func (a *App) applyFailedRunDiagnostics(p *project, op *buildOperation, startGen uint64, instance buildInstance, diagnostics []core.BuildDiagnostic) {
	if len(diagnostics) > 0 {
		a.applyBuildDiagnostics(p, op, startGen, instance, diagnostics)
		return
	}
	if a.project != p || !p.build.owns(op) || op.cancelled || p.build.generation != startGen || !hasMatchingBuildInstanceOwner(p.build.instances, instance) {
		return
	}
	if op.ide != nil {
		op.ide.diagnostics = plugindiag.NewSet()
	}
}

func (a *App) clearAllBuildDiagnostics() {
	if len(a.buildDiagnostics) == 0 {
		return
	}
	a.buildDiagnostics = nil
	a.refreshOpenDocumentMarkers()
	a.markProblemsChanged()
}

func (a *App) pruneBuildDiagnostics(instances []buildInstance, revokedIDs ...string) {
	if len(a.buildDiagnostics) == 0 {
		return
	}
	removed := false
	for id := range a.buildDiagnostics {
		if !hasBuildInstance(instances, id) || slices.Contains(revokedIDs, id) {
			delete(a.buildDiagnostics, id)
			removed = true
		}
	}
	if len(a.buildDiagnostics) == 0 {
		a.buildDiagnostics = nil
	}
	if removed {
		a.refreshOpenDocumentMarkers()
		a.markProblemsChanged()
	}
}
