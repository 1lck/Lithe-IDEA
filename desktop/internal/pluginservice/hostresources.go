package pluginservice

import (
	"context"
	"encoding/json"
	"strconv"
	"sync"

	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
)

// hostResource is something a backend holds in the host: a subscription, a
// content provider, a terminal handle. The session that created it owns it, and
// so does the workspace context it was made for, so ending either one releases it.
type hostResource struct {
	id        string
	pluginID  string
	sessionID string
	contextID string
	// pool is the limit the resource counts against, empty for none.
	pool string
	// Passive UI decorations are cleared on teardown but must not keep a backend alive.
	passive bool
	// dispose releases the resource. It runs once, without the registry lock.
	dispose func()
}

// The limits of hostResource.pool.
const (
	nativePool   = "native"
	documentPool = "document"
	downloadPool = "download"
	themePool    = "theme"
	retainPool   = "workspace-retain"
)

// hostResources is the registry of backend-owned resources.
//
// A subscription ID must stay in the key alphabet and be unguessable across
// plugins only in the sense that another plugin cannot dispose it: ownership is
// checked against the caller, not hidden in the ID.
type hostResources struct {
	mu   sync.Mutex
	next uint64
	byID map[string]*hostResource
}

func newHostResources() *hostResources {
	return &hostResources{byID: make(map[string]*hostResource)}
}

// add records a resource and returns its subscription ID.
func (r *hostResources) add(caller pluginhost.Caller, contextID string, dispose func()) string {
	return r.register(caller, contextID, dispose, 0, "", false)
}

// addLimited caps limited resources held by one backend session for callers that
// allocate a native registration, which all count together. A zero limit
// preserves uncapped callers.
func (r *hostResources) addLimited(caller pluginhost.Caller, contextID string, dispose func(), limit int) string {
	return r.register(caller, contextID, dispose, limit, nativePool, false)
}

// addUniqueForContext records at most one non-passive resource per (session,
// context, pool). It returns empty when that lease is already held.
func (r *hostResources) addUniqueForContext(caller pluginhost.Caller, contextID, pool string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, resource := range r.byID {
		if resource.pool == pool && resource.sessionID == caller.SessionID && resource.contextID == contextID {
			return ""
		}
	}
	r.next++
	id := "s-" + strconv.FormatUint(r.next, 10)
	r.byID[id] = &hostResource{id: id, pluginID: caller.PluginID, sessionID: caller.SessionID, contextID: contextID, pool: pool}
	return id
}

func (r *hostResources) register(caller pluginhost.Caller, contextID string, dispose func(), limit int, pool string, passive bool) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if limit <= 0 {
		pool = ""
	} else {
		count := 0
		for _, resource := range r.byID {
			if resource.pool == pool && resource.sessionID == caller.SessionID {
				count++
			}
		}
		if count >= limit {
			return ""
		}
	}
	r.next++
	id := "s-" + strconv.FormatUint(r.next, 10)
	r.byID[id] = &hostResource{id: id, pluginID: caller.PluginID, sessionID: caller.SessionID, contextID: contextID, pool: pool, passive: passive, dispose: dispose}
	return id
}

// dispose releases one resource the caller owns. Disposing an unknown, foreign or
// already disposed ID succeeds without effect, as the contract asks.
func (r *hostResources) dispose(caller pluginhost.Caller, id string) {
	r.mu.Lock()
	resource := r.byID[id]
	if resource == nil || resource.pluginID != caller.PluginID || resource.sessionID != caller.SessionID {
		r.mu.Unlock()
		return
	}
	delete(r.byID, id)
	r.mu.Unlock()
	if resource.dispose != nil {
		resource.dispose()
	}
}

// forget drops a lease whose owner has already performed its cleanup.
func (r *hostResources) forget(caller pluginhost.Caller, id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if resource := r.byID[id]; resource != nil && resource.pluginID == caller.PluginID && resource.sessionID == caller.SessionID {
		delete(r.byID, id)
	}
}

func (r *hostResources) releaseWhere(match func(*hostResource) bool) {
	r.mu.Lock()
	var released []*hostResource
	for id, resource := range r.byID {
		if match(resource) {
			released = append(released, resource)
			delete(r.byID, id)
		}
	}
	r.mu.Unlock()
	for _, resource := range released {
		if resource.dispose != nil {
			resource.dispose()
		}
	}
}

// hasSession reports whether the backend owns resources that keep it alive.
func (r *hostResources) hasSession(sessionID string) bool {
	if r == nil || sessionID == "" {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, resource := range r.byID {
		if resource.sessionID == sessionID && !resource.passive {
			return true
		}
	}
	return false
}

// releaseSession releases everything a backend session created.
func (r *hostResources) releaseSession(sessionID string) {
	r.releaseWhere(func(resource *hostResource) bool { return resource.sessionID == sessionID })
}

// releaseContext releases everything made for a closed workspace context.
func (r *hostResources) releaseContext(contextID string) {
	r.releaseWhere(func(resource *hostResource) bool { return resource.contextID != "" && resource.contextID == contextID })
}

type disposeParams struct {
	SubscriptionID string `json:"subscriptionID"`
}

// handleDisposeSubscription releases a subscription of the calling session.
func (s *Service) handleDisposeSubscription(ctx context.Context, params json.RawMessage) (json.RawMessage, *pluginhost.Failure) {
	caller, ok := pluginhost.CallerFrom(ctx)
	if !ok {
		return nil, failure(pluginhost.CodeHostFailure, "the request has no calling plugin")
	}
	var request disposeParams
	if err := decodeStrict(params, &request); err != nil {
		return nil, invalidParams(err)
	}
	s.resources.dispose(caller, request.SubscriptionID)
	if s.Host != nil {
		if session := s.Host.Running(caller.PluginID); session != nil && session.Session.ID == caller.SessionID {
			session.touch()
		}
	}
	return nil, nil
}
