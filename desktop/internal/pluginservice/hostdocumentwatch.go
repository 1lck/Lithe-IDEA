package pluginservice

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
)

const methodDocumentsWatch = pluginhost.MethodPrefix + "documents/watch"

// maxDocumentWatches is how many documents one backend session follows at a time.
const maxDocumentWatches = 64

// DocumentWatchHost follows an open document of the window. changed is called with each new state
// after the one WatchDocument found, and with nil once the document closed, after which it is not
// called again. It must return at once. stop ends the watch from any thread, more than once.
type DocumentWatchHost interface {
	WatchDocument(ctx context.Context, root, documentID string, changed func(*DocumentSummary)) (stop func(), err error)
}

// documentFeed holds what a backend has yet to be told about a document: only the latest state, so
// a slow backend gets fewer notifications and never a queue of them.
type documentFeed struct {
	mu     sync.Mutex
	latest *DocumentSummary
	closed bool
	wake   chan struct{}
}

func (f *documentFeed) changed(summary *DocumentSummary) {
	f.mu.Lock()
	f.latest, f.closed = summary, f.closed || summary == nil
	f.mu.Unlock()
	select {
	case f.wake <- struct{}{}:
	default:
	}
}

// take returns the next event, nil when there is none, and whether it is the last one.
func (f *documentFeed) take() (event map[string]any, last bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return map[string]any{"closed": true}, true
	}
	if f.latest == nil {
		return nil, false
	}
	event, f.latest = map[string]any{"document": *f.latest}, nil
	return event, false
}

func (s *Service) registerDocumentWatch(host DocumentWatchHost) error {
	return s.HostServices.Register(methodDocumentsWatch, func(ctx context.Context, params json.RawMessage) (json.RawMessage, *pluginhost.Failure) {
		return s.handleDocumentWatch(ctx, host, params)
	})
}

func (s *Service) handleDocumentWatch(ctx context.Context, host DocumentWatchHost, params json.RawMessage) (json.RawMessage, *pluginhost.Failure) {
	request, refusal := decodeDocumentParams(params)
	if refusal != nil {
		return nil, refusal
	}
	caller, workspace, refusal := s.workspaceRequest(ctx, request.Context)
	if refusal != nil {
		return nil, refusal
	}
	_, session, refusal := s.buildCaller(ctx)
	if refusal != nil {
		return nil, refusal
	}
	feed := &documentFeed{wake: make(chan struct{}, 1)}
	lifetime, cancel := context.WithCancel(context.WithoutCancel(ctx))
	id := s.resources.register(caller, workspace.ContextID, cancel, maxDocumentWatches, documentPool, false)
	if id == "" {
		cancel()
		return nil, failure(CodeLimitExceeded, "The backend already watches 64 documents.")
	}
	stop, err := host.WatchDocument(ctx, workspace.Path, request.DocumentID, feed.changed)
	if err != nil {
		s.resources.dispose(caller, id)
		return nil, hostFailureOf(err)
	}
	// The session or the workspace may have ended before the resource was there to be released.
	if _, err := s.Contexts.Lookup(request.Context); err != nil || session.isEnded() || ctx.Err() != nil {
		stop()
		s.resources.dispose(caller, id)
		return nil, failure(pluginhost.CodeCancelled, "The document watch request ended.")
	}
	go func() {
		defer s.resources.dispose(caller, id)
		defer stop()
		for sequence := uint64(1); ; {
			select {
			case <-lifetime.Done():
				return
			case <-feed.wake:
			}
			event, last := feed.take()
			if event == nil {
				continue
			}
			if !s.sendSubscriptionEvent(lifetime, caller, id, sequence, event) || last {
				return
			}
			sequence++
		}
	}()
	return marshalResult(map[string]string{"subscriptionID": id})
}

// sendSubscriptionEvent sends one event of subscription id and reports whether the backend got it.
func (s *Service) sendSubscriptionEvent(lifetime context.Context, caller pluginhost.Caller, id string, sequence uint64, event map[string]any) bool {
	ctx, cancel := context.WithTimeout(lifetime, 5*time.Second)
	defer cancel()
	sent, err := s.kernel.SendPluginHostNotification(ctx, caller.SessionID, notifySubscription,
		mustMarshal(map[string]any{"subscriptionID": id, "sequence": sequence, "event": event}))
	// log-exempt: 同一次失败已经记录过：Core records delivery failure; session closure is cancellation.
	return err == nil && sent
}
