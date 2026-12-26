package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/buildprocess"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/processledger"
	"github.com/1lck/Lithe-IDEA/desktop/internal/toolchain"
	"github.com/vivaui/viva/ui"
)

const (
	// Bound workspace file enumeration for declarative test discovery and planning
	// so huge repositories cannot stall the background worker or exhaust memory.
	declarativeDiscoveryBatchDirs = 64
	declarativeDiscoveryMaxDirs   = 1024
	declarativeDiscoveryMaxFiles  = 10_000
)

var errDeclarativeOutsideWorkspace = errors.New("declarative path is outside the open workspace")

// declarativeTestItem pairs one Core-discovered workspace or file test item
// with the enabled plugin manifest that owns it.
type declarativeTestItem struct {
	PluginID    string
	LanguageID  string
	FrameworkID string
	Manifest    json.RawMessage
	Item        core.DeclarativeDiscoveredTest
}

// declarativeTestSelection captures one declarative executionProviders[].test
// run so Rerun replays the exact manifest, language, and scope.
type declarativeTestSelection struct {
	pluginID    string
	languageID  string
	frameworkID string
	manifest    json.RawMessage
	scope       core.DeclarativeTestScope
}

func (p *project) declarativeRunProvider(languageID string) (pluginservice.ExecutionProvider, bool) {
	if p == nil || languageID == "" {
		return pluginservice.ExecutionProvider{}, false
	}
	for _, provider := range p.build.executionProviders {
		if provider.HasRun && strings.EqualFold(provider.LanguageID, languageID) {
			return provider, true
		}
	}
	return pluginservice.ExecutionProvider{}, false
}

func (p *project) declarativeRunProviderByID(pluginID, languageID string) (pluginservice.ExecutionProvider, bool) {
	if p == nil || pluginID == "" || languageID == "" {
		return pluginservice.ExecutionProvider{}, false
	}
	for _, provider := range p.build.executionProviders {
		if provider.HasRun && provider.PluginID == pluginID && strings.EqualFold(provider.LanguageID, languageID) {
			return provider, true
		}
	}
	return pluginservice.ExecutionProvider{}, false
}

func (p *project) declarativeTestProviderByID(pluginID, languageID string) (pluginservice.ExecutionProvider, bool) {
	if p == nil || pluginID == "" || languageID == "" {
		return pluginservice.ExecutionProvider{}, false
	}
	for _, provider := range p.build.executionProviders {
		if provider.HasTest && provider.PluginID == pluginID && strings.EqualFold(provider.LanguageID, languageID) {
			return provider, true
		}
	}
	return pluginservice.ExecutionProvider{}, false
}

func (p *project) declarativeTestProviders() []pluginservice.ExecutionProvider {
	if p == nil {
		return nil
	}
	var providers []pluginservice.ExecutionProvider
	for _, provider := range p.build.executionProviders {
		if provider.HasTest {
			providers = append(providers, provider)
		}
	}
	return providers
}

func (p *project) firstDeclarativeWorkspaceTest() (declarativeTestItem, bool) {
	if p == nil {
		return declarativeTestItem{}, false
	}
	for _, item := range p.tests.declarativeItems {
		if item.Item.Kind == "workspace" {
			return item, true
		}
	}
	return declarativeTestItem{}, false
}

func (p *project) hasDeclarativeWorkspaceTest() bool {
	_, ok := p.firstDeclarativeWorkspaceTest()
	return ok
}

func (p *project) resetDeclarativeTests() {
	if p == nil {
		return
	}
	if p.tests.declarativeCancel != nil {
		p.tests.declarativeCancel()
		p.tests.declarativeCancel = nil
	}
	p.tests.declarativeGen++
	p.tests.declarativeItems = nil
	p.tests.declarativeLoading = false
	p.tests.declarativeLoaded = false
	if last := p.tests.last; last != nil && last.declarative != nil {
		if _, ok := p.declarativeTestProviderByID(last.declarative.pluginID, last.declarative.languageID); !ok {
			p.tests.last = nil
		}
	}
}

func (a *App) resolveDeclarativeExecutable(ctx context.Context, root, pluginID string, spec core.DeclarativeExecutable) (string, map[string]string, error) {
	switch {
	case spec.Command != "" && spec.Toolchain == "":
		if a.plugins != nil && a.plugins.Backend != nil {
			exe, err := a.plugins.Backend.ResolveCommand(pluginID, []string{spec.Command})
			return exe, nil, err
		}
		exe, err := pluginhost.ResolveCommand([]string{spec.Command}, exec.LookPath)
		return exe, nil, err
	case spec.Toolchain != "" && spec.Command == "":
		selection, err := a.resolveToolchainSelection(ctx, root, ".", spec.Toolchain, "")
		if err != nil {
			return "", nil, err
		}
		if selection.Executable == "" {
			return "", nil, &toolchain.UnavailableError{Tool: spec.Toolchain, Code: "notFound"}
		}
		return selection.Executable, applyToolchainSelection(nil, selection), nil
	default:
		return "", nil, errors.New("declarative plan executable must name exactly one command or toolchain")
	}
}

func isWithinDeclarativeWorkspace(root, target string) (string, bool) {
	rel, err := filepath.Rel(root, target)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", false
	}
	return rel, true
}

func resolveDeclarativeWorkingDirectory(root, rel string) (string, error) {
	if rel == "" || rel == "." {
		return root, nil
	}
	if filepath.IsAbs(rel) || filepath.VolumeName(rel) != "" || strings.HasPrefix(rel, "/") || strings.HasPrefix(rel, `\`) {
		return "", errDeclarativeOutsideWorkspace
	}
	target := filepath.Join(root, filepath.FromSlash(rel))
	if _, ok := isWithinDeclarativeWorkspace(root, target); !ok {
		return "", errDeclarativeOutsideWorkspace
	}
	return target, nil
}

// startDeclarativeFileRun runs d with an enabled plugin's executionProviders[].run
// template when no build provider entrypoint or editor action matched. It returns
// false when the file has no matching declarative run provider.
func (a *App) startDeclarativeFileRun(p *project, d *document) bool {
	if p == nil || d == nil || d.virtual || d.path == "" || a.kernel == nil {
		return false
	}
	provider, ok := p.declarativeRunProvider(d.languageID)
	if !ok {
		return false
	}
	if _, ok := isWithinDeclarativeWorkspace(p.root, d.path); !ok {
		return false
	}
	if a.refuseRemote(p, "run_current_file") {
		return true
	}
	if p.safeMode() {
		a.askToTrustProject(p, func() { a.startDeclarativeFileRun(p, d) })
		return true
	}
	docPath, pluginID, languageID := d.path, provider.PluginID, d.languageID
	if d.dirty() || d.saving || d.conflicted {
		p.runConfigs.findingEntrypoint = true
		a.saveBeforeClose(p, d, func(ok bool) {
			p.runConfigs.findingEntrypoint = false
			if !ok || a.project != p {
				return
			}
			current, active := p.declarativeRunProviderByID(pluginID, languageID)
			if !active {
				a.operationRejected("title_run_current_file", "provider_unavailable")
				a.notifyError(a.text.Build.TargetMissing)
				return
			}
			a.launchDeclarativeFileRun(p, docPath, languageID, current)
		})
		return true
	}
	a.launchDeclarativeFileRun(p, docPath, languageID, provider)
	return true
}

func (a *App) launchDeclarativeFileRun(p *project, docPath, languageID string, provider pluginservice.ExecutionProvider) {
	rel, ok := isWithinDeclarativeWorkspace(p.root, docPath)
	if !ok {
		msg := i18n.Shared(a.language(), "desktop.build.outsideWorkspace")
		a.operationFailed("title_run_current_file", errDeclarativeOutsideWorkspace)
		a.notifyError(msg)
		return
	}
	relativeSlash := filepath.ToSlash(rel)
	pluginID := provider.PluginID
	runKey := "exec:" + pluginID + ":" + provider.LanguageID + ":" + relativeSlash
	label := filepath.Base(docPath)
	restart := func(a *App, p *project) {
		current, active := p.declarativeRunProviderByID(pluginID, languageID)
		if !active {
			a.operationRejected("title_run_current_file", "provider_unavailable")
			a.notifyError(a.text.Build.TargetMissing)
			return
		}
		a.launchDeclarativeFileRun(p, docPath, languageID, current)
	}
	a.startRun(p, runKey, func(a *App, p *project) {
		op := a.beginRunOperation(p, label, "", runKey, restart)
		kernel := a.kernel
		logs := a.logSink
		a.background(p, 0, func(ctx context.Context) func(*App) {
			bounded, cancel := context.WithTimeout(ctx, runPreparationTimeout)
			defer cancel()
			prepare, release := op.bind(bounded)
			defer release()
			plan, err := kernel.PlanDeclarativeRun(prepare, provider.Manifest, provider.LanguageID, core.DeclarativeRunPlanRequest{
				RelativeFilePath: relativeSlash,
			})
			if err != nil {
				return func(a *App) { a.failDeclarativeFileRun(p, op, err) }
			}
			exe, env, err := a.resolveDeclarativeExecutable(prepare, p.root, provider.PluginID, plan.Executable)
			if err != nil {
				return func(a *App) { a.failDeclarativeFileRun(p, op, err) }
			}
			workdir, err := resolveDeclarativeWorkingDirectory(p.root, plan.WorkingDirectory)
			if err != nil {
				return func(a *App) { a.failDeclarativeFileRun(p, op, err) }
			}
			if prepare.Err() != nil {
				return func(a *App) { a.failDeclarativeFileRun(p, op, prepare.Err()) }
			}
			span := startRunProcessSpan(ctx, logs, exe)
			process, err := buildprocess.Start(ctx, buildprocess.Spec{
				Kind:             processledger.KindRun,
				Executable:       exe,
				Arguments:        plan.Arguments,
				WorkingDirectory: workdir,
				Environment:      env,
			}, func(_ buildprocess.Stream, text string) {
				a.streamBuildOutput(p, op, text)
			})
			if err != nil {
				span.finishStartError(ctx, op, err, err)
				return func(a *App) { a.failDeclarativeFileRun(p, op, err) }
			}
			a.post(func(a *App) { a.attachProcess(p, op, process) })
			waitErr := process.Wait()
			span.finishExit(ctx, op, waitErr, waitErr)
			return func(a *App) { a.finishBuildRun(p, op, waitErr) }
		})
	})
}

func (a *App) failDeclarativeFileRun(p *project, op *buildOperation, err error) {
	if err == nil {
		return
	}
	if !op.cancelled && !errors.Is(err, context.Canceled) && a.project == p && p.build.owns(op) {
		if errors.Is(err, errDeclarativeOutsideWorkspace) {
			a.notifyError(i18n.Shared(a.language(), "desktop.build.outsideWorkspace"))
		} else {
			a.notifyError(a.launchFailureText(err))
		}
	}
	a.finishBuildError(p, op, err)
}

// collectDeclarativeProjectFiles enumerates visible workspace-relative files via
// Core's workspace.listDirectories with bounded BFS limits so Core's hidden and
// visibility rules apply consistently.
func collectDeclarativeProjectFiles(ctx context.Context, kernel Kernel, root string) ([]string, error) {
	queue := []string{""}
	visited := map[string]bool{"": true}
	var files []string
	for len(queue) > 0 && len(files) < declarativeDiscoveryMaxFiles {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		batchLen := min(len(queue), declarativeDiscoveryBatchDirs)
		batch := queue[:batchLen]
		queue = queue[batchLen:]
		listings, err := kernel.ListDirectories(ctx, root, batch)
		if err != nil {
			return nil, err
		}
		for _, listing := range listings {
			for _, child := range listing.Children {
				if child.Path == "" {
					continue
				}
				if child.IsDirectory {
					if listing.Linked || len(visited) >= declarativeDiscoveryMaxDirs || visited[child.Path] {
						continue
					}
					visited[child.Path] = true
					queue = append(queue, child.Path)
					continue
				}
				files = append(files, filepath.ToSlash(child.Path))
				if len(files) >= declarativeDiscoveryMaxFiles {
					break
				}
			}
			if len(files) >= declarativeDiscoveryMaxFiles {
				break
			}
		}
	}
	slices.Sort(files)
	return slices.Compact(files), nil
}

// discoverDeclarativeTests lazily asks Core to evaluate each enabled plugin's
// executionProviders[].test rules against the project's visible files.
func (a *App) discoverDeclarativeTests(p *project) {
	if p == nil || p.remote != nil || a.kernel == nil {
		return
	}
	providers := p.declarativeTestProviders()
	if len(providers) == 0 || p.tests.declarativeLoading || p.tests.declarativeLoaded {
		return
	}
	p.tests.declarativeGen++
	gen := p.tests.declarativeGen
	p.tests.declarativeLoading = true
	kernel := a.kernel
	root := p.root
	p.tests.declarativeCancel = a.background(p, buildRequestTimeout, func(ctx context.Context) func(*App) {
		files, err := collectDeclarativeProjectFiles(ctx, kernel, root)
		if err != nil {
			return func(a *App) {
				if a.project != p || p.tests.declarativeGen != gen {
					return
				}
				p.tests.declarativeLoading = false
				p.tests.declarativeLoaded = true
				p.tests.declarativeCancel = nil
				// log-exempt: 用户取消：关闭项目或重建插件目录时取消发现不算后台故障。
				if !errors.Is(err, context.Canceled) {
					a.backgroundFailed("declarative_test_discovery", err)
				}
			}
		}
		var items []declarativeTestItem
		var failures []error
		for _, provider := range providers {
			found, discoverErr := kernel.DiscoverDeclarativeTests(ctx, provider.Manifest, provider.LanguageID, core.DeclarativeTestDiscoveryRequest{
				RelativeProjectFilePaths: files,
			})
			if discoverErr != nil {
				// log-exempt: 用户取消：取消或重建时停止继续发现，复位加载标记并丢弃旧结果。
				if errors.Is(discoverErr, context.Canceled) {
					return func(a *App) {
						if a.project != p || p.tests.declarativeGen != gen {
							return
						}
						p.tests.declarativeLoading = false
						p.tests.declarativeCancel = nil
					}
				}
				failures = append(failures, discoverErr)
				continue
			}
			for _, item := range found {
				items = append(items, declarativeTestItem{
					PluginID:    provider.PluginID,
					LanguageID:  provider.LanguageID,
					FrameworkID: provider.FrameworkID,
					Manifest:    provider.Manifest,
					Item:        item,
				})
			}
		}
		joinedErr := errors.Join(failures...)
		return func(a *App) {
			if a.project != p || p.tests.declarativeGen != gen {
				return
			}
			p.tests.declarativeLoading = false
			p.tests.declarativeLoaded = true
			p.tests.declarativeCancel = nil
			p.tests.declarativeItems = items
			if joinedErr != nil {
				a.backgroundFailed("declarative_test_discovery", joinedErr)
			}
		}
	})
}

func (a *App) startDeclarativeTest(p *project, item declarativeTestItem) {
	scope := core.DeclarativeTestScope{Kind: "workspace"}
	if item.Item.Kind == "file" {
		scope = core.DeclarativeTestScope{Kind: "file", RelativeFilePath: item.Item.RelativeFilePath}
	}
	a.startTests(p, testSelection{
		declarative: &declarativeTestSelection{
			pluginID:    item.PluginID,
			languageID:  item.LanguageID,
			frameworkID: item.FrameworkID,
			manifest:    item.Manifest,
			scope:       scope,
		},
	})
}

func (a *App) executeDeclarativeTestRun(ctx context.Context, kernel Kernel, p *project, selection testSelection, generation uint64) func(*App) {
	decl := selection.declarative
	files, err := collectDeclarativeProjectFiles(ctx, kernel, p.root)
	if err != nil {
		return func(a *App) { a.finishTestError(p, generation, err) }
	}
	plan, err := kernel.PlanDeclarativeTest(ctx, decl.manifest, decl.languageID, core.DeclarativeTestPlanRequest{
		Scope:                    decl.scope,
		RelativeProjectFilePaths: files,
	})
	if err != nil {
		return func(a *App) { a.finishTestError(p, generation, err) }
	}
	exe, env, err := a.resolveDeclarativeExecutable(ctx, p.root, decl.pluginID, plan.Executable)
	if err != nil {
		return func(a *App) { a.finishTestError(p, generation, err) }
	}
	workdir, err := resolveDeclarativeWorkingDirectory(p.root, plan.WorkingDirectory)
	if err != nil {
		return func(a *App) { a.finishTestError(p, generation, err) }
	}
	decoder := newOutputDecoder(kernel, a.outputEncodingPolicy())
	operation := &testOperation{}
	process, err := buildprocess.Start(ctx, buildprocess.Spec{
		Kind:             processledger.KindBuild,
		Executable:       exe,
		Arguments:        plan.Arguments,
		WorkingDirectory: workdir,
		Environment:      env,
	}, func(_ buildprocess.Stream, text string) {
		a.streamTestOutput(p, generation, decoder, text)
	})
	if err != nil {
		return func(a *App) { a.finishTestError(p, generation, err) }
	}
	operation.process = process
	a.post(func(a *App) {
		if a.project != p || p.tests.generation != generation {
			return
		}
		p.tests.operation = operation
		p.tests.status = a.text.Tests.Running
	})
	waitErr := process.Wait()
	termination, interrupted := testTermination(ctx, operation, waitErr)
	if interrupted {
		return func(a *App) { a.finishTestInterrupted(p, generation, selection, termination) }
	}
	return func(a *App) { a.finishDeclarativeTestRun(p, generation, selection, termination) }
}

func (a *App) finishDeclarativeTestRun(p *project, generation uint64, selection testSelection, termination core.BuildTestTermination) {
	if a.project != p || p.tests.generation != generation {
		return
	}
	suite, caseName := "", ""
	if selection.declarative != nil {
		switch selection.declarative.scope.Kind {
		case "file":
			suite = selection.declarative.scope.RelativeFilePath
		case "testCase":
			caseName = selection.declarative.scope.Identifier
		}
	}
	verdict, err := a.kernel.ResolveBuildTestOutcome(a.operationContext(context.Background()), termination, "", suite, caseName, nil)
	if err != nil {
		a.finishTestError(p, generation, err)
		return
	}
	p.tests.output.seal()
	p.tests.operation = nil
	p.tests.running = false
	p.tests.stopping = false
	p.tests.verdict = verdict
	p.tests.hasResults = true
	p.tests.status = a.testVerdictStatus(verdict, core.BuildTestSummary{})
}

func (a *App) testDeclarativeLoading(_ *testState) {
	ui.Row().FillWidth().Height(panelHeaderHeight - 2).Shrink(0).Items(ui.Center).Gap(8).PadX(10).Children(func() {
		ui.Spinner().Size(testRowIcon, testRowIcon).Shrink(0)
		ui.Text(a.text.Tests.Preparing).Shrink(1).MinWidth(0).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Ellipsis()
	})
}

func (a *App) testDeclarativeList(p *project, s *testState) {
	list := &p.panels.declarativeTests
	list.Key = func(i int) int { return i }
	list.Label = func(i int) string {
		if i < 0 || i >= len(s.declarativeItems) {
			return ""
		}
		return s.declarativeItems[i].Item.Label
	}
	ui.List(list, len(s.declarativeItems), func(row ui.ListRow) {
		if row.Index < 0 || row.Index >= len(s.declarativeItems) {
			return
		}
		item := s.declarativeItems[row.Index]
		icon := icons.ListChecks
		if item.Item.Kind == "file" {
			icon = icons.FileCode
		}
		row.Element.Height(testRowHeight).PadX(10).Items(ui.Center).Gap(6).
			Hover(ui.Look{}.Background(a.colors.Hover)).
			Children(func() {
				ui.Icon(icon).Size(testRowIcon, testRowIcon).Shrink(0).Color(a.colors.Subtle)
				ui.Text(item.Item.Label).Shrink(1).MinWidth(0).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Text).Ellipsis()
			})
	}).Scrollbars().Label(a.text.Tests.Run).FillWidth().Grow(1).Shrink(1).MinHeight(0)
	if i, ok := list.Submitted(); ok && i >= 0 && i < len(s.declarativeItems) {
		item := s.declarativeItems[i]
		ui.After(func() {
			if a.project == p && !s.running {
				a.startDeclarativeTest(p, item)
			}
		})
	}
}
