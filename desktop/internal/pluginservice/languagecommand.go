package pluginservice

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// ExecuteLanguageCommand sends workspace/executeCommand to a running language
// server on behalf of the host itself and waits for the server's answer.
//
// This is the host's own use of the server, as when it asks a debug server's
// language server for the port of a debug session. It is not a plugin backend's
// request, so Core's plugin-owned session policy does not apply; the server's
// own executeCommand capability does. The answer is the command's result, which
// may be null.
func (s *Service) ExecuteLanguageCommand(ctx context.Context, session *LanguageSession, command string, arguments []any, timeout time.Duration) (json.RawMessage, error) {
	if session == nil {
		return nil, ErrBackendUnavailable
	}
	if arguments == nil {
		arguments = []any{}
	}
	payload, err := json.Marshal(map[string]any{"command": command, "arguments": arguments})
	if err != nil {
		return nil, err
	}
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	event, err := s.awaitLanguageRequest(ctx, session, core.PluginSemanticRequest{
		Operation: "executeCommand", Command: payload,
	})
	if err != nil {
		return nil, err
	}
	return decodeCompletion(event)
}

// QueryLanguageLocations asks the synchronized session without touching editor gestures.
// No protocol method, command payload or operation ID comes from the external caller.
func (s *Service) QueryLanguageLocations(ctx context.Context, session *LanguageSession, operation, uri string, position core.PluginDocumentPosition) ([]core.PluginSemanticLocation, error) {
	if operation != "definition" && operation != "references" {
		return nil, ErrBackendUnavailable
	}
	event, err := s.languageQuery(ctx, session, core.PluginSemanticRequest{
		Operation: operation, URI: uri, Position: &position,
	})
	if err != nil {
		return nil, err
	}
	return core.PluginSemanticLocations(event)
}

// QueryDocumentSymbols returns the server's tree without opening an outline view.
func (s *Service) QueryDocumentSymbols(ctx context.Context, session *LanguageSession, uri string) ([]core.DocumentSymbol, error) {
	event, err := s.languageQuery(ctx, session, core.PluginSemanticRequest{Operation: "documentSymbols", URI: uri})
	if err != nil {
		return nil, err
	}
	return core.PluginDocumentSymbols(event)
}

// QueryWorkspaceSymbols uses the existing session and never starts an indexer.
func (s *Service) QueryWorkspaceSymbols(ctx context.Context, session *LanguageSession, query string) ([]core.WorkspaceSymbol, error) {
	event, err := s.languageQuery(ctx, session, core.PluginSemanticRequest{Operation: "workspaceSymbols", Query: query})
	if err != nil {
		return nil, err
	}
	return core.PluginWorkspaceSymbols(event)
}

func (s *Service) languageQuery(ctx context.Context, session *LanguageSession, r core.PluginSemanticRequest) (core.BackendEvent, error) {
	if session == nil {
		return core.BackendEvent{}, ErrBackendUnavailable
	}
	event, err := s.awaitLanguageRequest(ctx, session, r)
	if err != nil {
		return core.BackendEvent{}, err
	}
	if event.Type == "" {
		return core.BackendEvent{}, ErrBackendUnavailable
	}
	if len(event.Error) != 0 && string(event.Error) != "null" {
		return core.BackendEvent{}, decodeEventError(event.Error)
	}
	return event, nil
}

// awaitLanguageRequest owns one reply slot for this request, including an early
// completion delivered while Core is still returning from Request.
func (s *Service) awaitLanguageRequest(ctx context.Context, session *LanguageSession, request core.PluginSemanticRequest) (core.BackendEvent, error) {
	operation := fmt.Sprintf("host-command-%d", nextLanguageOperation.Add(1))
	request.OperationID = operation
	completed := make(chan core.BackendEvent, 1)
	session.mu.Lock()
	if session.ended {
		session.mu.Unlock()
		return core.BackendEvent{}, ErrBackendUnavailable
	}
	if session.waiters == nil {
		session.waiters = make(map[string]chan core.BackendEvent)
	}
	// Registered before the request is sent, so an answer that arrives at once
	// cannot be missed.
	session.waiters[operation] = completed
	session.mu.Unlock()
	defer func() {
		session.mu.Lock()
		delete(session.waiters, operation)
		session.mu.Unlock()
	}()
	if _, err := s.Backend.Request(ctx, session.Session, request); err != nil {
		return core.BackendEvent{}, err
	}
	select {
	case event := <-completed:
		return event, nil
	case <-ctx.Done():
		cancelCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		err := s.kernel.CancelPluginOperation(cancelCtx, session.Session.ID, operation)
		return core.BackendEvent{}, errors.Join(ctx.Err(), err)
	}
}
