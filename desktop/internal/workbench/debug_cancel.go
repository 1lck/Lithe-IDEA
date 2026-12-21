package workbench

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// Core failure codes produced by debug.cancelOperation.
const (
	debugOperationCancelled = "cancelled"
	debugOperationTimedOut  = "timedOut"
)

type debugOpScope uint8

const (
	debugOpScopeFrame debugOpScope = iota
	debugOpScopeStack
	debugOpScopeThreads
	debugOpScopeSession
)

type debugPendingOp struct {
	scope       debugOpScope
	dispatching bool
	sent        bool
	stopTimer   func()
}

func (s *debugSession) nextOperationID(label string) string {
	return fmt.Sprintf("%s-%s-%d", s.id, label, s.opSeq.Add(1))
}

func (s *debugSession) registerOp(operationID string, scope debugOpScope) bool {
	if s == nil || operationID == "" {
		return false
	}
	s.opsMu.Lock()
	defer s.opsMu.Unlock()
	if s.opsClosed {
		return false
	}
	if s.ops == nil {
		s.ops = make(map[string]*debugPendingOp)
	}
	s.ops[operationID] = &debugPendingOp{scope: scope}
	return true
}

func (s *debugSession) beginOpDispatch(operationID string) bool {
	if s == nil || operationID == "" {
		return false
	}
	s.opsMu.Lock()
	defer s.opsMu.Unlock()
	op := s.ops[operationID]
	if s.opsClosed || op == nil {
		return false
	}
	op.dispatching = true
	return true
}

func (s *debugSession) markOpSent(operationID string, startTimer func() func()) {
	if s == nil || operationID == "" {
		return
	}
	s.opsMu.Lock()
	op := s.ops[operationID]
	if s.opsClosed || op == nil {
		s.opsMu.Unlock()
		return
	}
	op.sent = true
	s.opsMu.Unlock()

	var stop func()
	if startTimer != nil {
		stop = startTimer()
	}
	if stop == nil {
		return
	}
	s.opsMu.Lock()
	if s.opsClosed || s.ops[operationID] != op {
		s.opsMu.Unlock()
		stop()
		return
	}
	op.stopTimer = stop
	s.opsMu.Unlock()
}

func (s *debugSession) finishOp(operationID string) {
	if s == nil || operationID == "" {
		return
	}
	s.opsMu.Lock()
	op := s.ops[operationID]
	if op == nil {
		s.opsMu.Unlock()
		return
	}
	delete(s.ops, operationID)
	stop := op.stopTimer
	s.opsMu.Unlock()
	if stop != nil {
		stop()
	}
}

func (s *debugSession) finishOpsFromUpdate(update core.DebugUpdate) {
	if s == nil {
		return
	}
	for _, event := range update.Events {
		if (event.Type == "operationCompleted" || event.Type == "operationFailed") && event.OperationID != "" {
			s.finishOp(event.OperationID)
		}
	}
}

func (s *debugSession) takeCancelOps(scopes ...debugOpScope) []string {
	if s == nil || len(scopes) == 0 {
		return nil
	}
	var ids []string
	var stops []func()
	s.opsMu.Lock()
	for id, op := range s.ops {
		if !slices.Contains(scopes, op.scope) {
			continue
		}
		delete(s.ops, id)
		if op.stopTimer != nil {
			stops = append(stops, op.stopTimer)
		}
		if op.dispatching || op.sent {
			ids = append(ids, id)
		}
	}
	s.opsMu.Unlock()
	for _, stop := range stops {
		stop()
	}
	return ids
}

func (s *debugSession) takeSingleCancelOp(operationID string) bool {
	if s == nil || operationID == "" {
		return false
	}
	s.opsMu.Lock()
	op := s.ops[operationID]
	if op == nil {
		s.opsMu.Unlock()
		return false
	}
	delete(s.ops, operationID)
	needCore := op.dispatching || op.sent
	stop := op.stopTimer
	s.opsMu.Unlock()
	if stop != nil {
		stop()
	}
	return needCore
}

func (s *debugSession) stopAllOps() {
	if s == nil {
		return
	}
	var stops []func()
	s.opsMu.Lock()
	s.opsClosed = true
	for id, op := range s.ops {
		if op.stopTimer != nil {
			stops = append(stops, op.stopTimer)
		}
		delete(s.ops, id)
	}
	s.opsMu.Unlock()
	for _, stop := range stops {
		stop()
	}
}

func updateFinishesDebugOperation(update core.DebugUpdate, operationID string) bool {
	for _, event := range update.Events {
		if (event.Type == "operationCompleted" || event.Type == "operationFailed") && event.OperationID == operationID {
			return true
		}
	}
	return false
}

func (a *App) startDebugOperationTimer(p *project, session *debugSession, operationID string) func() {
	fire := func() {
		a.post(func(a *App) {
			a.cancelDebugOperation(p, session, operationID, core.DebugCancellationTimedOut)
		})
	}
	if a.debugOperationWatch != nil {
		return a.debugOperationWatch(operationID, debugOperationTimeout, fire)
	}
	timer := time.AfterFunc(debugOperationTimeout, fire)
	var stopAfter func() bool
	if session.ctx != nil {
		stopAfter = context.AfterFunc(session.ctx, func() { timer.Stop() })
	}
	return func() {
		timer.Stop()
		if stopAfter != nil {
			stopAfter()
		}
	}
}

func (a *App) cancelDebugOperations(p *project, session *debugSession, scopes ...debugOpScope) {
	if p == nil || session == nil {
		return
	}
	for _, id := range session.takeCancelOps(scopes...) {
		a.dispatchCancelDebugOperation(p, session, id, core.DebugCancellationCancelled)
	}
}

func (a *App) cancelDebugOperation(p *project, session *debugSession, operationID string, reason core.DebugCancellationReason) {
	if p == nil || session == nil || a.project != p || !p.debug.hasSession(session) || session.stopped.Load() || !session.created {
		return
	}
	if !session.takeSingleCancelOp(operationID) {
		return
	}
	a.dispatchCancelDebugOperation(p, session, operationID, reason)
}

func (a *App) dispatchCancelDebugOperation(p *project, session *debugSession, operationID string, reason core.DebugCancellationReason) {
	if p == nil || session == nil || session.stopped.Load() || !session.created {
		return
	}
	a.background(p, debugOperationTimeout, func(ctx context.Context) func(*App) {
		session.operationMu.Lock()
		defer session.operationMu.Unlock()
		if session.stopped.Load() || !session.created {
			return nil
		}
		update, err := a.kernel.CancelDebugOperation(ctx, session.id, operationID, reason)
		if err != nil {
			// log-exempt: 用户取消：调试会话已停止或操作上下文已取消，无需继续取消单个请求。
			if session.stopped.Load() || errors.Is(err, context.Canceled) {
				return nil
			}
			return func(a *App) {
				a.backgroundFailed("debug_cancel_operation", err)
				if reason != core.DebugCancellationTimedOut || a.project != p || !p.debug.hasSession(session) {
					return
				}
				defer p.debug.bindSession(session)()
				handlers, ok := p.debug.vars.pending[operationID]
				if !ok {
					return
				}
				delete(p.debug.vars.pending, operationID)
				a.finishDebugOperationError(p, session, handlers, err)
			}
		}
		if len(update.OutboundFrames) > 0 {
			if writeErr := session.writeFrames(update.OutboundFrames); writeErr != nil {
				// log-exempt: 预期的缺失：调试会话已停止，不再向已关闭通道写入取消请求帧。
				if session.stopped.Load() {
					return nil
				}
				return func(a *App) { a.finishDebugError(p, session, writeErr) }
			}
		}
		if len(update.Events) > 0 {
			a.postDebugUpdate(p, session, update)
		}
		return nil
	})
}
