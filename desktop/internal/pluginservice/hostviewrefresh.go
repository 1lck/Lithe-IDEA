package pluginservice

import (
	"path/filepath"
	"sync"

	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
)

type viewRefreshBinding struct {
	pluginID, sessionID, contextID string
	wake                           func()
}

type nativeViewScope struct {
	root, pluginID string
	local          *Service // unassembled services have no shared installation
}

func (s *Service) nativeScope(pluginID string) nativeViewScope {
	key := nativeViewScope{root: s.normalizedRoot, pluginID: pluginID}
	if key.root == "" {
		key.local = s
	}
	return key
}

type nativeViewBinding struct {
	workspace string
	notify    func(topic string, payload []byte) bool
}

// Each project has its own Service, but native notifications follow the installation.
// Only mounted views are retained. Ordinary refresh callbacks stay session-local.
var nativeViews = struct {
	sync.Mutex
	byScope map[nativeViewScope]map[*nativeViewBinding]struct{}
}{byScope: make(map[nativeViewScope]map[*nativeViewBinding]struct{})}

type viewRefreshRegistry struct {
	mu         sync.Mutex
	byInstance map[string]*viewRefreshBinding
}

// WatchView registers a thread-safe invalidation callback for one visible view.
func (s *Service) WatchView(pluginID, instance string, wake func()) func() {
	s.viewRefresh.mu.Lock()
	if s.viewRefresh.byInstance == nil {
		s.viewRefresh.byInstance = map[string]*viewRefreshBinding{}
	}
	binding := &viewRefreshBinding{pluginID: pluginID, wake: wake}
	s.viewRefresh.byInstance[instance] = binding
	s.viewRefresh.mu.Unlock()
	return func() {
		s.viewRefresh.mu.Lock()
		if s.viewRefresh.byInstance[instance] == binding {
			delete(s.viewRefresh.byInstance, instance)
		}
		s.viewRefresh.mu.Unlock()
	}
}

// WatchNativeView registers a thread-safe backend notification callback for one
// open native library view. workspace is empty for views not tied to a workspace
// (such as application-level settings regions).
func (s *Service) WatchNativeView(pluginID, workspace string, notify func(topic string, payload []byte) bool) func() {
	if workspace != "" {
		workspace = filepath.Clean(workspace)
	}
	key := s.nativeScope(pluginID)
	binding := &nativeViewBinding{workspace: workspace, notify: notify}
	nativeViews.Lock()
	if nativeViews.byScope[key] == nil {
		nativeViews.byScope[key] = make(map[*nativeViewBinding]struct{})
	}
	nativeViews.byScope[key][binding] = struct{}{}
	nativeViews.Unlock()
	return func() {
		nativeViews.Lock()
		delete(nativeViews.byScope[key], binding)
		if len(nativeViews.byScope[key]) == 0 {
			delete(nativeViews.byScope, key)
		}
		nativeViews.Unlock()
	}
}

func (s *Service) notifyNativeViews(pluginID, workspacePath, topic string, payload []byte) int {
	if workspacePath != "" {
		workspacePath = filepath.Clean(workspacePath)
	}
	nativeViews.Lock()
	bindings := nativeViews.byScope[s.nativeScope(pluginID)]
	targets := make([]func(string, []byte) bool, 0, len(bindings))
	for binding := range bindings {
		if workspacePath != "" && binding.workspace != workspacePath {
			continue
		}
		if binding.notify != nil {
			targets = append(targets, binding.notify)
		}
	}
	nativeViews.Unlock()
	notified := 0
	for _, notify := range targets {
		if notify(topic, payload) {
			notified++
		}
	}
	return notified
}

func (s *Service) bindView(pluginID, sessionID, contextID, instance string) {
	s.viewRefresh.mu.Lock()
	defer s.viewRefresh.mu.Unlock()
	if binding := s.viewRefresh.byInstance[instance]; binding != nil && binding.pluginID == pluginID {
		binding.sessionID = sessionID
		binding.contextID = contextID
	}
}
func (s *Service) refreshView(caller pluginhost.Caller, contextID, instance string) bool {
	s.viewRefresh.mu.Lock()
	binding := s.viewRefresh.byInstance[instance]
	if binding == nil || binding.pluginID != caller.PluginID || binding.sessionID != caller.SessionID || binding.contextID != contextID {
		s.viewRefresh.mu.Unlock()
		return false
	}
	s.viewRefresh.mu.Unlock()
	binding.wake()
	return true
}
