package workbench

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/buildconfig"
	"github.com/1lck/Lithe-IDEA/desktop/internal/buildprovider"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/installedpackage"
	"github.com/1lck/Lithe-IDEA/desktop/internal/settingswindow"
)

type nativeConfigPublished struct {
	project             *project
	projectKey          string
	trusted             bool
	optionsRevision     uint64
	modelInputRevisions map[string]uint64
	instances           map[string]buildInstance
}

type buildNativeConfigHost struct {
	app *App
}

func (a *App) workspaceBuildNativeConfigs(p *project) ([]settingswindow.WorkspaceBuildNativeConfig, *nativeConfigPublished) {
	if p == nil {
		return nil, nil
	}
	if p.nativeConfigID == 0 {
		a.nativeConfigProjectSeq++
		p.nativeConfigID = a.nativeConfigProjectSeq
	}
	projectKey := fmt.Sprintf("project-%d", p.nativeConfigID)
	trusted := p.trust.allowed()
	rev := p.build.optionsRevision
	var out []settingswindow.WorkspaceBuildNativeConfig
	var byID map[string]buildInstance
	var inputRevs map[string]uint64
	for i := range p.build.instances {
		instance := p.build.instances[i]
		if !instance.System.NativeConfiguration {
			continue
		}
		if byID == nil {
			byID = make(map[string]buildInstance)
			inputRevs = make(map[string]uint64)
		}
		inputRev := p.buildModelInputRevision(instance)
		byID[instance.ID] = instance
		inputRevs[instance.ID] = inputRev
		out = append(out, settingswindow.WorkspaceBuildNativeConfig{
			InstanceID:         instance.ID,
			PluginID:           instance.PluginID,
			BuildSystemID:      instance.BuildSystemID,
			Name:               buildSystemName(&instance),
			Root:               buildRootDetail(&instance),
			ProjectKey:         projectKey,
			OptionsRevision:    rev,
			ModelInputRevision: inputRev,
			Trusted:            trusted,
		})
	}
	return out, &nativeConfigPublished{
		project:             p,
		projectKey:          projectKey,
		trusted:             trusted,
		optionsRevision:     rev,
		modelInputRevisions: inputRevs,
		instances:           byID,
	}
}

func (a *App) publishBuildNativeConfigs(p *project) {
	configs, published := a.workspaceBuildNativeConfigs(p)
	a.nativeConfigPublished.Store(published)
	if a.settingsWindow != nil {
		a.settingsWindow.SetWorkspaceBuildNativeConfigs(configs)
	}
}

func (h buildNativeConfigHost) IsBuildNativeConfigurationStale(session settingswindow.BuildNativeConfigSession) bool {
	pub := h.app.nativeConfigPublished.Load()
	if pub == nil || pub.project == nil {
		return true
	}
	if pub.projectKey != session.Target.ProjectKey || pub.optionsRevision != session.Target.OptionsRevision || pub.trusted != session.Target.Trusted {
		return true
	}
	if _, ok := pub.instances[session.Target.InstanceID]; !ok {
		return true
	}
	return pub.modelInputRevisions[session.Target.InstanceID] != session.Target.ModelInputRevision
}

func (h buildNativeConfigHost) ReadBuildNativeConfiguration(ctx context.Context, instanceID string, allowProjectTool, userInitiated bool) (settingswindow.BuildNativeConfigSession, error) {
	if userInitiated {
		ctx = h.app.performedIn(ctx, "build.nativeConfiguration.read", surfaceButton)
	}
	session, err := h.read(ctx, instanceID, allowProjectTool)
	h.recordError(ctx, "build_native_configuration_read", err)
	return session, err
}

func (h buildNativeConfigHost) SaveBuildNativeConfiguration(ctx context.Context, session settingswindow.BuildNativeConfigSession, edits core.BuildConfigurationEdits) (settingswindow.BuildNativeConfigSession, error) {
	ctx = h.app.performedIn(ctx, "build.nativeConfiguration.save", surfaceButton)
	updated, err := h.save(ctx, session, edits)
	h.recordError(ctx, "build_native_configuration_save", err)
	return updated, err
}

func (h buildNativeConfigHost) recordError(ctx context.Context, operation string, err error) {
	if err == nil || errors.Is(err, buildconfig.ErrExplicitReadRequired) {
		return
	}
	if errors.Is(err, buildconfig.ErrStale) {
		h.app.operationRejectedIn(ctx, operation, "stale_snapshot")
		return
	}
	var rejection *core.MarketplaceRejection
	if errors.As(err, &rejection) && rejection.Code == core.BuildUntrustedWorkspace {
		h.app.operationRejectedIn(ctx, operation, "untrusted_workspace")
		return
	}
	if safeErr := buildLogError(err); safeErr != nil {
		h.app.operationFailedIn(ctx, operation, safeErr)
	}
	// log-exempt: 用户取消：取消读取或保存原生构建配置不记为操作失败。
}

func (h buildNativeConfigHost) logCaptureWarnings(ctx context.Context, warnings []error) {
	for _, warning := range warnings {
		if safeErr := buildLogError(warning); safeErr != nil {
			h.app.backgroundFailedIn(ctx, "build_native_configuration_capture", safeErr)
		}
		// log-exempt: 用户取消：取消快照采集不记为后台故障。
	}
}

type nativeConfigCallSnapshot struct {
	project            *project
	projectKey         string
	instance           buildInstance
	optionsRevision    uint64
	modelInputRevision uint64
	modelInputCapture  buildModelInputCapture
	trusted            bool
	kernel             Kernel
	messages           i18n.BuildMessages
	pluginsRoot        string
}

func (h buildNativeConfigHost) snapshot(ctx context.Context, instanceID string) (nativeConfigCallSnapshot, error) {
	reply := make(chan nativeConfigCallSnapshot, 1)
	h.app.post(func(a *App) {
		p := a.project
		if p == nil {
			reply <- nativeConfigCallSnapshot{}
			return
		}
		if p.nativeConfigID == 0 {
			a.nativeConfigProjectSeq++
			p.nativeConfigID = a.nativeConfigProjectSeq
		}
		var found buildInstance
		var inputCapture buildModelInputCapture
		var inputRev uint64
		if inst := p.buildInstanceByID(instanceID); inst != nil {
			found = *inst
			inputCapture = p.captureBuildModelInputs(found)
			inputRev = inputCapture.revision
		}
		pluginsRoot := ""
		if a.plugins != nil {
			pluginsRoot = a.plugins.Root
		}
		reply <- nativeConfigCallSnapshot{
			project:            p,
			projectKey:         fmt.Sprintf("project-%d", p.nativeConfigID),
			instance:           found,
			optionsRevision:    p.build.optionsRevision,
			modelInputRevision: inputRev,
			modelInputCapture:  inputCapture,
			trusted:            p.trust.allowed(),
			kernel:             a.kernel,
			messages:           a.text.Build,
			pluginsRoot:        pluginsRoot,
		}
	})
	select {
	case snap := <-reply:
		if snap.project == nil || snap.instance.ID == "" || !snap.instance.System.NativeConfiguration || snap.kernel == nil {
			return nativeConfigCallSnapshot{}, buildconfig.ErrStale
		}
		return snap, nil
	case <-ctx.Done():
		return nativeConfigCallSnapshot{}, ctx.Err()
	}
}

func (h buildNativeConfigHost) protectedRoots(pluginsRoot string) ([]string, error) {
	roots := make([]string, 0, 2)
	if installation, err := installedpackage.Root(); err == nil && installation != "" {
		roots = append(roots, installation)
	} else if err != nil {
		return nil, err
	}
	if pluginsRoot != "" {
		roots = append(roots, pluginsRoot)
	}
	return roots, nil
}

func (h buildNativeConfigHost) resolveTool(ctx context.Context, snap nativeConfigCallSnapshot, allowProjectTool bool) (buildExecution, error) {
	if !snap.trusted {
		untrusted := &core.MarketplaceRejection{Code: core.BuildUntrustedWorkspace, Message: "workspace is not trusted"}
		return h.app.resolveBuildExecutableWithPolicy(ctx, snap.kernel, snap.project, snap.instance, snap.messages, nil, false, untrusted)
	}
	return h.app.resolveBuildExecutableWithPolicy(ctx, snap.kernel, snap.project, snap.instance, snap.messages, nil, allowProjectTool, buildconfig.ErrExplicitReadRequired)
}

func (h buildNativeConfigHost) read(ctx context.Context, instanceID string, allowProjectTool bool) (settingswindow.BuildNativeConfigSession, error) {
	snap, err := h.snapshot(ctx, instanceID)
	if err != nil {
		return settingswindow.BuildNativeConfigSession{}, err
	}
	boundCtx, releaseInputs, _, err := bindBuildModelInputs(ctx, snap.modelInputCapture)
	if err != nil {
		return settingswindow.BuildNativeConfigSession{}, buildconfig.ErrStale
	}
	defer releaseInputs()
	modelInputs, err := resolveBuildModelInputs(boundCtx, snap.kernel, snap.modelInputCapture)
	if err != nil {
		if errors.Is(err, errBuildModelInputsRevoked) {
			return settingswindow.BuildNativeConfigSession{}, buildconfig.ErrStale
		}
		return settingswindow.BuildNativeConfigSession{}, err
	}
	if !snap.trusted {
		// Let Core issue BuildUntrustedWorkspace before resolving or probing any build tool.
		_, planErr := snap.kernel.PlanBuildConfiguration(boundCtx, snap.instance.Manifest, snap.instance.BuildSystemID, core.BuildPlanRequest{
			Root:               snap.instance.Root,
			Options:            snap.instance.Options,
			PluginDirectory:    snap.instance.PackageDirectory,
			WorkspaceRoot:      snap.project.root,
			ModelInputs:        modelInputs,
			ProjectCodeAllowed: false,
		})
		if planErr != nil {
			return settingswindow.BuildNativeConfigSession{}, planErr
		}
	}
	execution, err := h.resolveTool(boundCtx, snap, allowProjectTool)
	if err != nil {
		return settingswindow.BuildNativeConfigSession{}, err
	}
	stateDir := buildStateDirectory(snap.pluginsRoot, snap.project.root, snap.instance)
	canonicalStateDir, err := buildconfig.CanonicalPath(stateDir)
	if err != nil {
		return settingswindow.BuildNativeConfigSession{}, err
	}
	request := core.BuildPlanRequest{
		Root:                    snap.instance.Root,
		Options:                 snap.instance.Options,
		PluginDirectory:         snap.instance.PackageDirectory,
		WorkspaceStateDirectory: canonicalStateDir,
		WorkspaceRoot:           snap.project.root,
		ModelInputs:             modelInputs,
		ProjectCodeAllowed:      snap.trusted,
	}
	if execution.Executable != "" {
		request.Tool = &core.BuildTool{Executable: execution.Executable, Environment: execution.Environment}
	}
	plan, err := snap.kernel.PlanBuildConfiguration(boundCtx, snap.instance.Manifest, snap.instance.BuildSystemID, request)
	if err != nil {
		return settingswindow.BuildNativeConfigSession{}, err
	}
	if plan.Provider == nil {
		return settingswindow.BuildNativeConfigSession{}, errors.New("build system answered with a command plan")
	}
	if err := h.verifyCurrent(boundCtx, snap.projectKey, snap.instance.ID, snap.optionsRevision, snap.modelInputRevision, snap.trusted); err != nil {
		return settingswindow.BuildNativeConfigSession{}, err
	}
	client, err := h.app.buildProvider(boundCtx, snap.kernel, snap.project, snap.instance)
	if err != nil {
		return settingswindow.BuildNativeConfigSession{}, err
	}
	if err := h.verifyCurrent(boundCtx, snap.projectKey, snap.instance.ID, snap.optionsRevision, snap.modelInputRevision, snap.trusted); err != nil {
		return settingswindow.BuildNativeConfigSession{}, err
	}
	rawResult, err := runBuildProviderOperation(boundCtx, client, plan.Provider, buildRequestTimeout)
	if err != nil {
		if !snap.modelInputCapture.isCurrent() {
			return settingswindow.BuildNativeConfigSession{}, buildconfig.ErrStale
		}
		return settingswindow.BuildNativeConfigSession{}, err
	}
	if !snap.modelInputCapture.isCurrent() {
		return settingswindow.BuildNativeConfigSession{}, buildconfig.ErrStale
	}
	decoded, err := snap.kernel.DecodeBuildConfiguration(boundCtx, snap.instance.Manifest, snap.instance.BuildSystemID, rawResult)
	if err != nil {
		if !snap.modelInputCapture.isCurrent() {
			return settingswindow.BuildNativeConfigSession{}, buildconfig.ErrStale
		}
		return settingswindow.BuildNativeConfigSession{}, err
	}
	protected, err := h.protectedRoots(snap.pluginsRoot)
	if err != nil {
		return settingswindow.BuildNativeConfigSession{}, err
	}
	captured, err := buildconfig.CaptureSnapshot(boundCtx, decoded, protected)
	if err != nil {
		return settingswindow.BuildNativeConfigSession{}, err
	}
	h.logCaptureWarnings(boundCtx, captured.Warnings)
	if err := h.verifyCurrent(boundCtx, snap.projectKey, snap.instance.ID, snap.optionsRevision, snap.modelInputRevision, snap.trusted); err != nil {
		return settingswindow.BuildNativeConfigSession{}, err
	}
	return settingswindow.BuildNativeConfigSession{
		Target: settingswindow.WorkspaceBuildNativeConfig{
			InstanceID:         snap.instance.ID,
			PluginID:           snap.instance.PluginID,
			BuildSystemID:      snap.instance.BuildSystemID,
			Name:               buildSystemName(&snap.instance),
			Root:               buildRootDetail(&snap.instance),
			ProjectKey:         snap.projectKey,
			OptionsRevision:    snap.optionsRevision,
			ModelInputRevision: snap.modelInputRevision,
			Trusted:            snap.trusted,
		},
		Captured: captured,
	}, nil
}

func (h buildNativeConfigHost) save(ctx context.Context, session settingswindow.BuildNativeConfigSession, edits core.BuildConfigurationEdits) (settingswindow.BuildNativeConfigSession, error) {
	if err := h.verifyCurrent(ctx, session.Target.ProjectKey, session.Target.InstanceID, session.Target.OptionsRevision, session.Target.ModelInputRevision, session.Target.Trusted); err != nil {
		return session, err
	}
	snap, err := h.snapshot(ctx, session.Target.InstanceID)
	if err != nil {
		return session, err
	}
	if snap.projectKey != session.Target.ProjectKey || snap.optionsRevision != session.Target.OptionsRevision || snap.modelInputRevision != session.Target.ModelInputRevision || snap.trusted != session.Target.Trusted {
		return session, buildconfig.ErrStale
	}
	boundCtx, releaseInputs, _, err := bindBuildModelInputs(ctx, snap.modelInputCapture)
	if err != nil {
		return session, buildconfig.ErrStale
	}
	defer releaseInputs()
	modelInputs, err := resolveBuildModelInputs(boundCtx, snap.kernel, snap.modelInputCapture)
	if err != nil {
		if errors.Is(err, errBuildModelInputsRevoked) {
			return session, buildconfig.ErrStale
		}
		return session, err
	}
	if !snap.trusted {
		_, planErr := snap.kernel.PlanBuildConfigurationEdit(boundCtx, snap.instance.Manifest, snap.instance.BuildSystemID, core.BuildConfigurationEditPlanRequest{
			BuildPlanRequest: core.BuildPlanRequest{
				Root:               snap.instance.Root,
				Options:            snap.instance.Options,
				PluginDirectory:    snap.instance.PackageDirectory,
				WorkspaceRoot:      snap.project.root,
				ModelInputs:        modelInputs,
				ProjectCodeAllowed: false,
			},
			Snapshot: session.Captured.Snapshot,
			Edits:    edits,
		})
		if planErr != nil {
			return session, planErr
		}
	}
	protected, err := h.protectedRoots(snap.pluginsRoot)
	if err != nil {
		return session, err
	}
	stateDir := buildStateDirectory(snap.pluginsRoot, snap.project.root, snap.instance)
	staging, err := buildconfig.Prepare(boundCtx, session.Captured, edits, stateDir, protected)
	if err != nil {
		return session, err
	}
	if staging == nil {
		return session, nil
	}
	defer func() {
		if rmErr := buildconfig.Discard(staging); rmErr != nil {
			if safeErr := buildLogError(rmErr); safeErr != nil {
				h.app.backgroundFailedIn(ctx, "build_native_configuration_discard", safeErr)
			}
			// log-exempt: 用户取消：取消清理暂存文件不记为后台故障。
		}
	}()

	execution, err := h.resolveTool(boundCtx, snap, true)
	if err != nil {
		return session, err
	}
	request := core.BuildConfigurationEditPlanRequest{
		BuildPlanRequest: core.BuildPlanRequest{
			Root:                    snap.instance.Root,
			Options:                 snap.instance.Options,
			PluginDirectory:         snap.instance.PackageDirectory,
			WorkspaceStateDirectory: staging.CanonicalStateDir,
			WorkspaceRoot:           snap.project.root,
			OutputFile:              staging.OutputFile,
			ModelInputs:             modelInputs,
			ProjectCodeAllowed:      snap.trusted,
		},
		Snapshot: session.Captured.Snapshot,
		Edits:    edits,
	}
	if execution.Executable != "" {
		request.Tool = &core.BuildTool{Executable: execution.Executable, Environment: execution.Environment}
	}
	plan, err := snap.kernel.PlanBuildConfigurationEdit(boundCtx, snap.instance.Manifest, snap.instance.BuildSystemID, request)
	if err != nil {
		return session, err
	}
	if plan.Provider == nil {
		return session, errors.New("build system answered with a command plan")
	}
	if err := h.verifyCurrent(boundCtx, snap.projectKey, snap.instance.ID, snap.optionsRevision, snap.modelInputRevision, snap.trusted); err != nil {
		return session, err
	}
	client, err := h.app.buildProvider(boundCtx, snap.kernel, snap.project, snap.instance)
	if err != nil {
		return session, err
	}
	if err := h.verifyCurrent(boundCtx, snap.projectKey, snap.instance.ID, snap.optionsRevision, snap.modelInputRevision, snap.trusted); err != nil {
		return session, err
	}
	rawResult, err := runBuildProviderOperation(boundCtx, client, plan.Provider, buildRequestTimeout)
	if err != nil {
		if !snap.modelInputCapture.isCurrent() {
			return session, buildconfig.ErrStale
		}
		return session, err
	}
	if !snap.modelInputCapture.isCurrent() {
		return session, buildconfig.ErrStale
	}
	receipt, err := snap.kernel.DecodeBuildConfigurationEdit(boundCtx, snap.instance.Manifest, snap.instance.BuildSystemID, core.BuildConfigurationDecodeEditRequest{
		Snapshot: session.Captured.Snapshot,
		Edits:    edits,
		Result:   rawResult,
	})
	if err != nil {
		if !snap.modelInputCapture.isCurrent() {
			return session, buildconfig.ErrStale
		}
		return session, err
	}
	prepared, err := buildconfig.Complete(boundCtx, staging, receipt)
	if err != nil {
		return session, err
	}
	if prepared == nil {
		return h.read(ctx, session.Target.InstanceID, true)
	}
	committed, commitErr := buildconfig.Commit(boundCtx, prepared, func() error {
		if h.IsBuildNativeConfigurationStale(session) || !snap.modelInputCapture.isCurrent() {
			return buildconfig.ErrStale
		}
		return boundCtx.Err()
	})
	if commitErr != nil {
		if committed {
			return session, errors.Join(buildconfig.ErrCommitted, commitErr)
		}
		return session, commitErr
	}
	h.invalidateInstanceAfterNativeConfigSave(snap.project, snap.instance.ID)
	updated, readErr := h.read(ctx, session.Target.InstanceID, true)
	if readErr != nil {
		return session, errors.Join(buildconfig.ErrCommitted, readErr)
	}
	if !verifyReadBackRevision(updated.Captured, edits.SourceID, prepared.TargetPath, prepared.Revision) {
		return updated, errors.Join(buildconfig.ErrCommitted, buildconfig.ErrConflict)
	}
	return updated, nil
}

func verifyReadBackRevision(captured buildconfig.CapturedSnapshot, sourceID, targetPath, wantRevision string) bool {
	for _, src := range captured.Sources {
		if src.Source.ID != sourceID {
			continue
		}
		return buildconfig.SamePath(src.CanonicalPath, targetPath) && src.Source.Revision == wantRevision
	}
	return false
}

func (h buildNativeConfigHost) verifyCurrent(ctx context.Context, projectKey, instanceID string, optionsRevision, modelInputRevision uint64, trusted bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	pub := h.app.nativeConfigPublished.Load()
	if pub == nil || pub.project == nil {
		return buildconfig.ErrStale
	}
	if pub.projectKey != projectKey || pub.optionsRevision != optionsRevision || pub.trusted != trusted {
		return buildconfig.ErrStale
	}
	if _, ok := pub.instances[instanceID]; !ok {
		return buildconfig.ErrStale
	}
	if pub.modelInputRevisions[instanceID] != modelInputRevision {
		return buildconfig.ErrStale
	}
	return nil
}

func (h buildNativeConfigHost) invalidateInstanceAfterNativeConfigSave(p *project, instanceID string) {
	h.app.post(func(a *App) {
		if a.project != p {
			return
		}
		var slot core.BuildModelInputSlot
		if inst := p.buildInstanceByID(instanceID); inst != nil {
			inst.modelLoaded = false
			inst.modelError = ""
			inst.syncFingerprint = ""
			inst.syncWatch = nil
			inst.modelVersion++
			if inst.System.ModelSharing {
				inst.modelStale = true
				slot = core.BuildModelInputSlot{PluginID: inst.PluginID, BuildSystemID: inst.BuildSystemID}
			}
		}
		p.reloadBuildDependencies()
		p.revokeBuildTests(instanceID)
		if slot.PluginID != "" {
			a.notifyModelInputProducerChanged(p, slot)
		}
	})
}

func runBuildProviderOperation(ctx context.Context, client *buildprovider.Client, req *core.BuildProviderRequest, timeout time.Duration) ([]byte, error) {
	operation, err := client.Execute(ctx, req.Method, req.Params, int(timeout/time.Millisecond))
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() {
		cancelCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		// log-exempt: 取消尽力通知已结束或关闭的会话。
		_ = client.Cancel(cancelCtx, operation)
	})
	defer stop()
	return operation.Wait(ctx)
}
