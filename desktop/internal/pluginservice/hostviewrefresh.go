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

type nativeViewBinding struct {
	pluginID, workspace string
	notify              func(topic string, payload []byte) bool
}

type viewRefreshRegistry struct {
	mu          sync.Mutex
	byInstance  map[string]*viewRefreshBinding
	nativeViews map[*nativeViewBinding]struct{}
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
	binding := &nativeViewBinding{pluginID: pluginID, workspace: workspace, notify: notify}
	s.viewRefresh.mu.Lock()
	if s.viewRefresh.nativeViews == nil {
		s.viewRefresh.nativeViews = map[*nativeViewBinding]struct{}{}
	}
	s.viewRefresh.nativeViews[binding] = struct{}{}
	s.viewRefresh.mu.Unlock()
	return func() {
		s.viewRefresh.mu.Lock()
		delete(s.viewRefresh.nativeViews, binding)
		s.viewRefresh.mu.Unlock()
	}
}

func (s *Service) notifyNativeViews(pluginID, workspacePath, topic string, payload []byte) int {
	if workspacePath != "" {
		workspacePath = filepath.Clean(workspacePath)
	}
	s.viewRefresh.mu.Lock()
	targets := make([]func(string, []byte) bool, 0, len(s.viewRefresh.nativeViews))
	for binding := range s.viewRefresh.nativeViews {
		if binding.pluginID != pluginID {
			continue
		}
		if workspacePath != "" && binding.workspace != workspacePath {
			continue
		}
		if binding.notify != nil {
			targets = append(targets, binding.notify)
		}
	}
	s.viewRefresh.mu.Unlock()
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
