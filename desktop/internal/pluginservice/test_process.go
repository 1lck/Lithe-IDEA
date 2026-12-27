package pluginservice

import (
	"context"

	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
)

// A test process is a normal host-owned run scoped to one invocation of a
// registered standalone runner. Reusing the workspace after it has closed,
// or restarting the same plugin, must not inherit the old invocation.
type testRunnerOwner struct {
	caller    pluginhost.Caller
	workspace ContextRef
	ctx       context.Context
}

func (r *Runs) bindTestRunner(ctx context.Context, id string, caller pluginhost.Caller, workspace ContextRef) func() {
	child, cancel := context.WithCancel(ctx)
	r.mu.Lock()
	if r.testRunners == nil {
		r.testRunners = make(map[string]testRunnerOwner)
	}
	// IDs are allocated once per invocation from Service.testSequence.
	r.testRunners[id] = testRunnerOwner{caller: caller, workspace: workspace, ctx: child}
	r.mu.Unlock()
	return func() {
		r.mu.Lock()
		delete(r.testRunners, id)
		r.mu.Unlock()
		cancel()
	}
}

func (r *Runs) testRunnerContext(id string, caller pluginhost.Caller, workspace ContextRef) context.Context {
	r.mu.Lock()
	owner, ok := r.testRunners[id]
	r.mu.Unlock()
	if !ok || caller != owner.caller || workspace != owner.workspace || owner.ctx.Err() != nil {
		return nil
	}
	return owner.ctx
}
