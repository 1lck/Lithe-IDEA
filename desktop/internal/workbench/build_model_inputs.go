package workbench

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"sync"

	"github.com/1lck/Lithe-IDEA/desktop/internal/buildprovider"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
)

// errBuildModelInputsRevoked aborts an in-flight consumer request whose shared
// producer inputs changed during this workspace activation.
var errBuildModelInputsRevoked = errors.New("shared build model inputs changed")

type modelInputLease struct {
	slots  []core.BuildModelInputSlot
	cancel context.CancelFunc
}

// modelInputRevisionTracker assigns monotonically increasing workspace-activation
// revisions per shared producer slot and cancels active consumer leases on change.
// Cancellation callbacks are always returned to be invoked outside the mutex.
type modelInputRevisionTracker struct {
	mu        sync.RWMutex
	seq       uint64
	baseRev   uint64
	slotRevs  map[core.BuildModelInputSlot]uint64
	revoked   bool
	nextLease uint64
	leases    map[uint64]modelInputLease
}

func newModelInputRevisionTracker(initialSeq uint64) *modelInputRevisionTracker {
	if initialSeq == 0 {
		initialSeq = 1
	}
	return &modelInputRevisionTracker{
		seq:      initialSeq,
		baseRev:  initialSeq,
		slotRevs: make(map[core.BuildModelInputSlot]uint64),
		leases:   make(map[uint64]modelInputLease),
	}
}

func (t *modelInputRevisionTracker) revisionForLocked(slots []core.BuildModelInputSlot) uint64 {
	rev := t.baseRev
	for _, slot := range slots {
		if r := t.slotRevs[slot]; r > rev {
			rev = r
		}
	}
	return rev
}

func (t *modelInputRevisionTracker) revisionFor(slots []core.BuildModelInputSlot) uint64 {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.revisionForLocked(slots)
}

func (t *modelInputRevisionTracker) currentSeq() uint64 {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.seq
}

func (t *modelInputRevisionTracker) isCurrent(slots []core.BuildModelInputSlot, revision uint64) bool {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return !t.revoked && t.revisionForLocked(slots) == revision
}

func (t *modelInputRevisionTracker) register(slots []core.BuildModelInputSlot, revision uint64, cancel context.CancelFunc) (uint64, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.revoked || t.revisionForLocked(slots) != revision {
		return 0, false
	}
	t.nextLease++
	id := t.nextLease
	t.leases[id] = modelInputLease{
		slots:  slices.Clone(slots),
		cancel: cancel,
	}
	return id, true
}

func (t *modelInputRevisionTracker) unregister(id uint64) {
	if id == 0 {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.leases, id)
}

func (t *modelInputRevisionTracker) bumpSlots(slots ...core.BuildModelInputSlot) []context.CancelFunc {
	if len(slots) == 0 {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.seq++
	for _, slot := range slots {
		t.slotRevs[slot] = t.seq
	}
	var cancels []context.CancelFunc
	for id, lease := range t.leases {
		if modelInputSlotsOverlap(lease.slots, slots) {
			if lease.cancel != nil {
				cancels = append(cancels, lease.cancel)
			}
			delete(t.leases, id)
		}
	}
	return cancels
}

func (t *modelInputRevisionTracker) revokeAll() []context.CancelFunc {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.revoked = true
	var cancels []context.CancelFunc
	for id, lease := range t.leases {
		if lease.cancel != nil {
			cancels = append(cancels, lease.cancel)
		}
		delete(t.leases, id)
	}
	return cancels
}

func invokeCancels(cancels []context.CancelFunc) {
	for _, cancel := range cancels {
		cancel()
	}
}

func modelInputSlotsOverlap(a, b []core.BuildModelInputSlot) bool {
	for _, left := range a {
		if slices.Contains(b, left) {
			return true
		}
	}
	return false
}

func (s *buildState) ensureModelInputsTracker() *modelInputRevisionTracker {
	if s.modelInputsTracker == nil {
		s.modelInputsTracker = newModelInputRevisionTracker(s.modelInputSeq)
	}
	return s.modelInputsTracker
}

// buildModelInputProducer holds one enabled plugin's manifest and the IDs of its
// build systems that opted into modelSharing. Plugins with zero detected instances
// remain recorded here so Core reports state "available" with instances [].
type buildModelInputProducer struct {
	pluginID       string
	version        string
	manifest       json.RawMessage
	sharingSystems map[string]bool
}

func collectModelInputProducers(plugins []pluginservice.BuildPlugin, manifests []json.RawMessage) map[string]buildModelInputProducer {
	var producers map[string]buildModelInputProducer
	for index, plugin := range plugins {
		var sharing map[string]bool
		for systemID, system := range plugin.Systems {
			if system.ModelSharing {
				if sharing == nil {
					sharing = make(map[string]bool)
				}
				sharing[systemID] = true
			}
		}
		if len(sharing) == 0 {
			continue
		}
		if producers == nil {
			producers = make(map[string]buildModelInputProducer)
		}
		manifest := plugin.Manifest
		if index < len(manifests) && len(manifests[index]) > 0 {
			manifest = manifests[index]
		}
		producers[plugin.PluginID] = buildModelInputProducer{
			pluginID:       plugin.PluginID,
			version:        plugin.Version,
			manifest:       slices.Clone(manifest),
			sharingSystems: sharing,
		}
	}
	return producers
}

type buildModelInputInstanceCapture struct {
	buildSystemID string
	root          string
	state         string
	model         core.BuildModel
	options       map[string]json.RawMessage
}

type buildModelInputSourceCapture struct {
	manifest  json.RawMessage
	instances []buildModelInputInstanceCapture
}

// buildModelInputCapture is taken on the window thread and marshaled off the
// window thread right before calling Core build.resolveModelInputs.
type buildModelInputCapture struct {
	needed        bool
	tracker       *modelInputRevisionTracker
	revision      uint64
	manifest      json.RawMessage
	buildSystemID string
	slots         []core.BuildModelInputSlot
	sources       []buildModelInputSourceCapture
}

func (c buildModelInputCapture) isCurrent() bool {
	if !c.needed {
		return true
	}
	if c.tracker == nil {
		return false
	}
	return c.tracker.isCurrent(c.slots, c.revision)
}

func producerInstanceInputState(inst buildInstance) string {
	switch {
	case inst.modelLoading:
		return core.BuildModelInputStateLoading
	case inst.modelReloadPending || inst.pendingOptions != nil || inst.modelStale:
		return core.BuildModelInputStateStale
	case inst.modelError != "" || inst.modelStopped || inst.modelUntrusted:
		return core.BuildModelInputStateFailed
	case inst.modelLoaded:
		return core.BuildModelInputStateReady
	default:
		// Never auto-activate or forward stale data for an unloaded producer.
		return core.BuildModelInputStateStale
	}
}

func cloneBuildModelForCapture(model core.BuildModel) core.BuildModel {
	out := core.BuildModel{
		Truncated: model.Truncated,
	}
	if len(model.Projects) > 0 {
		out.Projects = make([]core.BuildProject, len(model.Projects))
		for i, proj := range model.Projects {
			proj.Properties = maps.Clone(proj.Properties)
			out.Projects[i] = proj
		}
	}
	if len(model.Targets) > 0 {
		out.Targets = make([]core.BuildTarget, len(model.Targets))
		for i, target := range model.Targets {
			target.Tags = slices.Clone(target.Tags)
			target.Properties = maps.Clone(target.Properties)
			out.Targets[i] = target
		}
	}
	if len(model.ContentRoots) > 0 {
		out.ContentRoots = make([]json.RawMessage, len(model.ContentRoots))
		for i, root := range model.ContentRoots {
			out.ContentRoots[i] = slices.Clone(root)
		}
	}
	if len(model.OptionValues) > 0 {
		out.OptionValues = make(map[string][]string, len(model.OptionValues))
		for key, values := range model.OptionValues {
			out.OptionValues[key] = slices.Clone(values)
		}
	}
	if len(model.OptionExcludePrefixes) > 0 {
		out.OptionExcludePrefixes = maps.Clone(model.OptionExcludePrefixes)
	}
	return out
}

func cloneRawOptionMap(options map[string]json.RawMessage) map[string]json.RawMessage {
	if len(options) == 0 {
		return nil
	}
	cloned := make(map[string]json.RawMessage, len(options))
	for key, val := range options {
		cloned[key] = slices.Clone(val)
	}
	return cloned
}

// captureBuildModelInputs snapshots all declared producer inputs for instance on the window thread.
func (p *project) captureBuildModelInputs(instance buildInstance) buildModelInputCapture {
	if p == nil || len(instance.System.ModelInputs) == 0 {
		return buildModelInputCapture{}
	}
	slots := slices.Clone(instance.System.ModelInputs)
	tracker := p.build.ensureModelInputsTracker()
	revision := tracker.revisionFor(slots)

	seenPlugins := make(map[string]bool, len(slots))
	var sources []buildModelInputSourceCapture
	for _, slot := range slots {
		if seenPlugins[slot.PluginID] {
			continue
		}
		seenPlugins[slot.PluginID] = true
		producer, ok := p.build.modelInputProducers[slot.PluginID]
		if !ok {
			continue
		}
		source := buildModelInputSourceCapture{
			manifest: slices.Clone(producer.manifest),
		}
		for _, inst := range p.build.instances {
			if inst.PluginID != slot.PluginID || !producer.sharingSystems[inst.BuildSystemID] {
				continue
			}
			state := producerInstanceInputState(inst)
			captured := buildModelInputInstanceCapture{
				buildSystemID: inst.BuildSystemID,
				root:          inst.Root,
				state:         state,
			}
			if state == core.BuildModelInputStateReady {
				captured.model = cloneBuildModelForCapture(inst.Model)
				captured.options = cloneRawOptionMap(inst.Options)
			}
			source.instances = append(source.instances, captured)
		}
		sources = append(sources, source)
	}
	return buildModelInputCapture{
		needed:        true,
		tracker:       tracker,
		revision:      revision,
		manifest:      slices.Clone(instance.Manifest),
		buildSystemID: instance.BuildSystemID,
		slots:         slots,
		sources:       sources,
	}
}

func (p *project) buildModelInputRevision(instance buildInstance) uint64 {
	if p == nil || len(instance.System.ModelInputs) == 0 {
		return 0
	}
	return p.build.ensureModelInputsTracker().revisionFor(instance.System.ModelInputs)
}

// bindBuildModelInputs registers a cancellation lease for capture. Call releaseLeaseOnly before
// starting a native application so subsequent producer changes cannot stop an already-launched process.
func bindBuildModelInputs(ctx context.Context, capture buildModelInputCapture) (bound context.Context, release func(), releaseLeaseOnly func(), err error) {
	noop := func() {}
	if !capture.needed {
		return ctx, noop, noop, nil
	}
	if capture.tracker == nil {
		return nil, noop, noop, errBuildModelInputsRevoked
	}
	child, cancel := context.WithCancel(ctx)
	leaseID, current := capture.tracker.register(capture.slots, capture.revision, cancel)
	if !current {
		cancel()
		return nil, noop, noop, errBuildModelInputsRevoked
	}
	var once sync.Once
	releaseLeaseOnly = func() {
		once.Do(func() {
			capture.tracker.unregister(leaseID)
		})
	}
	release = func() {
		releaseLeaseOnly()
		cancel()
	}
	return child, release, releaseLeaseOnly, nil
}

// resolveBuildModelInputs marshals ready producer models and invokes Core build.resolveModelInputs
// off the window thread, checking revision currency both before and after the Core call.
func resolveBuildModelInputs(ctx context.Context, kernel Kernel, capture buildModelInputCapture) (json.RawMessage, error) {
	if !capture.needed {
		return nil, nil
	}
	if !capture.isCurrent() {
		return nil, errBuildModelInputsRevoked
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	sources := make([]core.BuildModelInputSource, 0, len(capture.sources))
	for _, src := range capture.sources {
		instances := make([]core.BuildModelInputInstance, 0, len(src.instances))
		for _, inst := range src.instances {
			wire := core.BuildModelInputInstance{
				BuildSystemID: inst.buildSystemID,
				Root:          inst.root,
				State:         inst.state,
			}
			if inst.state == core.BuildModelInputStateReady {
				encoded, err := core.MarshalBuildModelForInput(inst.model)
				if err != nil {
					return nil, err
				}
				wire.Model = encoded
				wire.Options = inst.options
			}
			instances = append(instances, wire)
		}
		sources = append(sources, core.BuildModelInputSource{
			Manifest:  src.manifest,
			Instances: instances,
		})
	}
	snapshot, err := kernel.ResolveBuildModelInputs(ctx, capture.manifest, capture.buildSystemID, core.BuildResolveModelInputsRequest{
		Revision: capture.revision,
		Sources:  sources,
	})
	if err != nil {
		if !capture.isCurrent() {
			return nil, errBuildModelInputsRevoked
		}
		return nil, err
	}
	if !capture.isCurrent() {
		return nil, errBuildModelInputsRevoked
	}
	return snapshot, nil
}

// attachBuildProviderCancel cancels an in-flight provider RPC whenever ctx is cancelled
// (user stop, project close, or shared model input revocation).
func attachBuildProviderCancel(ctx context.Context, a *App, p *project, client *buildprovider.Client, operation *buildprovider.Operation) func() {
	if client == nil || operation == nil {
		return func() {}
	}
	stop := context.AfterFunc(ctx, func() {
		cancelCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), buildStopTimeout)
		defer cancel()
		a.cancelBuildProviderRequest(cancelCtx, p, client, operation)
	})
	return func() { stop() }
}

func (o *buildOperation) setModelInputs(slots []core.BuildModelInputSlot) {
	if o == nil || len(slots) == 0 {
		return
	}
	o.modelInputSlots = slices.Clone(slots)
}

func (o *buildOperation) beginLaunch() bool {
	if o == nil {
		return false
	}
	return o.launchState.CompareAndSwap(0, 1)
}

func (o *buildOperation) revokeIfPreparing() bool {
	if o == nil {
		return false
	}
	return o.launchState.CompareAndSwap(0, 2)
}

func (a *App) notifyModelInputProducerChanged(p *project, slots ...core.BuildModelInputSlot) {
	if p == nil || len(slots) == 0 {
		return
	}
	unique := make([]core.BuildModelInputSlot, 0, len(slots))
	for _, slot := range slots {
		if slot.PluginID == "" || slot.BuildSystemID == "" {
			continue
		}
		if !slices.Contains(unique, slot) {
			unique = append(unique, slot)
		}
	}
	if len(unique) == 0 {
		return
	}
	cancels := p.build.ensureModelInputsTracker().bumpSlots(unique...)
	invokeCancels(cancels)
	a.revokeModelInputConsumers(p, unique)
}

func (a *App) revokeModelInputConsumers(p *project, changedSlots []core.BuildModelInputSlot) {
	if p == nil || len(changedSlots) == 0 {
		return
	}
	var unloadedAny bool
	var canceledConsumerLoad bool
	revokedIDs := make(map[string]bool)
	for index := range p.build.instances {
		inst := &p.build.instances[index]
		if !modelInputSlotsOverlap(inst.System.ModelInputs, changedSlots) {
			continue
		}
		revokedIDs[inst.ID] = true
		if inst.ModelSource == "" || inst.ModelSource == "static" {
			// Static models do not receive modelInputs during model loading;
			// their provider deps, tests, operations, and native configs are still revoked below.
			continue
		}
		if inst.modelLoading {
			if inst.modelCancel != nil {
				cancel := inst.modelCancel
				inst.modelCancel = nil
				cancel()
			}
			inst.modelLoadSeq++
			inst.modelLoading = false
			inst.modelReloadPending = false
			inst.modelStale = true
			canceledConsumerLoad = true
		}
		if inst.modelLoaded {
			p.unloadBuildModel(inst)
			inst.Model = core.BuildModel{}
			inst.trees.whole, inst.trees.filtered = nil, nil
			inst.modelStale = true
			unloadedAny = true
		}
	}
	for key, deps := range p.build.dependencies {
		if revokedIDs[deps.instanceID] || modelInputSlotsOverlap(deps.slots, changedSlots) {
			deps.generation++
			if deps.cancel != nil {
				cancel := deps.cancel
				deps.cancel = nil
				cancel()
			}
			delete(p.build.dependencies, key)
		}
	}
	for id := range revokedIDs {
		p.revokeBuildTests(id)
	}
	if p.tests.running && (revokedIDs[p.tests.instanceID] || modelInputSlotsOverlap(p.tests.modelInputSlots, changedSlots)) {
		p.tests.generation++
		if op := p.tests.operation; op != nil {
			op.stopped.Store(true)
			op.stop()
		}
		if p.tests.cancel != nil {
			cancel := p.tests.cancel
			p.tests.cancel = nil
			cancel()
		}
		p.tests.output.seal()
		p.tests.operation = nil
		p.tests.running = false
		p.tests.stopping = false
		p.tests.verdict = core.BuildTestVerdict{Outcome: "cancelled"}
		p.tests.clearResults()
		p.tests.status = a.text.Tests.Cancelled
		a.completePluginTest(p, "cancelled")
	}
	if op := p.build.operation; op != nil && modelInputSlotsOverlap(op.modelInputSlots, changedSlots) {
		a.stopOperation(p, op)
	}
	for _, op := range slices.Clone(p.build.running) {
		// Never stop or cancel a native application that has entered launch or is already running.
		if op != nil && modelInputSlotsOverlap(op.modelInputSlots, changedSlots) && op.revokeIfPreparing() {
			a.stopOperation(p, op)
		}
	}
	a.publishBuildNativeConfigs(p)
	if unloadedAny {
		a.refreshRunConfigurations(p)
		a.settleTitleAction(p)
	} else if canceledConsumerLoad {
		p.runConfigs.pending = titleActionNone
		p.runConfigs.pendingCurrentFile = titleActionNone
	}
}

type producerInstanceStateKey struct {
	buildSystemID string
	root          string
	state         string
	version       string
	optionFP      string
	syncFP        string
	modelVersion  uint64
	rawModel      []byte
	rawOptions    []byte
	marshalErr    string
}

func snapshotProducerSlots(producers map[string]buildModelInputProducer, instances []buildInstance, onErr func(error)) map[core.BuildModelInputSlot]producerSlotState {
	result := make(map[core.BuildModelInputSlot]producerSlotState)
	for pluginID, producer := range producers {
		for systemID := range producer.sharingSystems {
			slot := core.BuildModelInputSlot{PluginID: pluginID, BuildSystemID: systemID}
			state := producerSlotState{
				version:  producer.version,
				manifest: slices.Clone(producer.manifest),
			}
			for _, inst := range instances {
				if inst.PluginID != pluginID || inst.BuildSystemID != systemID {
					continue
				}
				var marshalErrs []error
				rawOpts, optsErr := json.Marshal(inst.Options)
				if optsErr != nil {
					marshalErrs = append(marshalErrs, optsErr)
				}
				var rawModel []byte
				if len(inst.BuildInstance.Model) > 0 {
					rawModel = slices.Clone(inst.BuildInstance.Model)
				} else if inst.modelLoaded {
					var modelErr error
					rawModel, modelErr = core.MarshalBuildModelForInput(inst.Model)
					if modelErr != nil {
						marshalErrs = append(marshalErrs, modelErr)
					}
				}
				var marshalErrText string
				if joined := errors.Join(marshalErrs...); joined != nil {
					marshalErrText = joined.Error()
					if onErr != nil {
						onErr(joined)
					}
				}
				state.instances = append(state.instances, producerInstanceStateKey{
					buildSystemID: inst.BuildSystemID,
					root:          inst.Root,
					state:         producerInstanceInputState(inst),
					version:       inst.Version,
					optionFP:      inst.OptionFingerprint,
					syncFP:        inst.syncFingerprint,
					modelVersion:  inst.modelVersion,
					rawModel:      rawModel,
					rawOptions:    rawOpts,
					marshalErr:    marshalErrText,
				})
			}
			slices.SortFunc(state.instances, func(a, b producerInstanceStateKey) int {
				if a.root < b.root {
					return -1
				}
				if a.root > b.root {
					return 1
				}
				return 0
			})
			result[slot] = state
		}
	}
	return result
}

type producerSlotState struct {
	version   string
	manifest  []byte
	instances []producerInstanceStateKey
}

func (s producerSlotState) equal(other producerSlotState) bool {
	if s.version != other.version || !bytes.Equal(s.manifest, other.manifest) || len(s.instances) != len(other.instances) {
		return false
	}
	for i := range s.instances {
		a, b := s.instances[i], other.instances[i]
		if a.buildSystemID != b.buildSystemID ||
			a.root != b.root ||
			a.state != b.state ||
			a.version != b.version ||
			a.optionFP != b.optionFP ||
			a.syncFP != b.syncFP ||
			a.modelVersion != b.modelVersion ||
			a.marshalErr != b.marshalErr ||
			!bytes.Equal(a.rawModel, b.rawModel) ||
			!bytes.Equal(a.rawOptions, b.rawOptions) {
			return false
		}
	}
	return true
}

func diffProducerSlots(before, after map[core.BuildModelInputSlot]producerSlotState) []core.BuildModelInputSlot {
	var changed []core.BuildModelInputSlot
	for slot, prev := range before {
		next, ok := after[slot]
		if !ok || !prev.equal(next) {
			changed = append(changed, slot)
		}
	}
	for slot := range after {
		if _, ok := before[slot]; !ok {
			changed = append(changed, slot)
		}
	}
	return changed
}
