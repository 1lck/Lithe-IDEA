package workbench

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/plugindiag"
)

// workspaceOperation is the IDE identity and state of one Build window execution, a task or a
// run, whether the window or a tool call started it. The project keeps only the latest one:
// a new execution expires the previous ID, as a reopened project expires all of them.
// State is preparing, running, stopping, completed, failed or cancelled; ExitCode stays nil
// unless the execution reported one. Every field belongs to the window thread except
// the two completion channels, created with the record and closed once.
type workspaceOperation struct {
	ID       string
	Label    string
	State    string
	ExitCode *int
	// ConfigurationID names the run configuration a run started, so restart can reuse it.
	// Build executions leave it empty.
	ConfigurationID string
	// failure is why an execution that never launched failed; a start reports it.
	failure string
	// diagnostics holds decoded structured compiler diagnostics captured for this execution.
	diagnostics *plugindiag.Set
	// output is the console of the execution's Run window session. endSequence is the number
	// of its lines when the execution ended, -1 while it is active.
	output      *outputBuffer
	endSequence int
	// launched is closed when the execution leaves preparation, however it does.
	launched chan struct{}
	finished chan struct{}
}

// terminal reports whether the execution ended.
func (o *workspaceOperation) terminal() bool {
	return o != nil && (o.State == "completed" || o.State == "failed" || o.State == "cancelled")
}

// leavePreparing releases a start waiting for the execution's launch.
func (o *workspaceOperation) leavePreparing() {
	if o.State == "preparing" {
		close(o.launched)
	}
}

// start marks a prepared execution as running: its process or provider request exists.
func (o *workspaceOperation) start() {
	if o == nil || o.State != "preparing" {
		return
	}
	o.leavePreparing()
	o.State = "running"
}

// stopping marks an active execution as asked to stop. Its terminal event settles it.
func (o *workspaceOperation) stopping() {
	if o == nil || o.terminal() {
		return
	}
	o.leavePreparing()
	o.State = "stopping"
}

// settle ends the execution with its final state and exit code, end being the sequence after
// its last output line. failure is kept for a failed execution that never launched. A settled
// execution keeps its first ending.
func (o *workspaceOperation) settle(state string, exitCode *int, end int, failure string) {
	if o == nil || o.terminal() {
		return
	}
	o.leavePreparing()
	o.State, o.ExitCode, o.endSequence = state, exitCode, end
	close(o.finished)
	if state == "failed" {
		o.failure = failure
	}
}

// recordWorkspaceOperation gives a new execution of the project its IDE identity and makes it the
// latest one. kind is "build" or "run". IDs carry the project's epoch, so an ID of a project
// that was closed and reopened is recognised as expired, never as an execution of this one.
func (p *project) recordWorkspaceOperation(kind, label, configuration string) *workspaceOperation {
	if p.workspaceAction.epoch == "" {
		var random [6]byte
		_, _ = rand.Read(random[:])
		p.workspaceAction.epoch = hex.EncodeToString(random[:])
	}
	p.workspaceAction.nextOperation++
	operation := &workspaceOperation{
		ID:              fmt.Sprintf("ide-%s-%s-%d", kind, p.workspaceAction.epoch, p.workspaceAction.nextOperation),
		Label:           label,
		State:           "preparing",
		ConfigurationID: configuration,
		endSequence:     -1,
		launched:        make(chan struct{}),
		finished:        make(chan struct{}),
	}
	p.workspaceAction.current = operation
	return operation
}

// workspaceOperationByID finds the execution id names. Only the latest execution is retained: an
// ID this client issued earlier, in this project or before it was reopened, is expired, and
// anything else is unknown.
func (p *project) workspaceOperationByID(id string) (*workspaceOperation, map[string]any) {
	if current := p.workspaceAction.current; current != nil && current.ID == id {
		return current, nil
	}
	if p.workspaceAction.issued(id) {
		return nil, workspaceActionFailure("OPERATION_EXPIRED", "The operation was replaced by a newer execution or its project was reopened")
	}
	return nil, workspaceActionFailure("NOT_FOUND", "Unknown operation")
}

// issued reports whether id has the shape of an operation ID this client issues and was
// issued: in this project when it carries the project's epoch, or before a reopen otherwise.
func (s *workspaceExecutions) issued(id string) bool {
	rest, ok := strings.CutPrefix(id, "ide-")
	if !ok {
		return false
	}
	kind, rest, ok := strings.Cut(rest, "-")
	if !ok || kind != "build" && kind != "run" {
		return false
	}
	epoch, number, ok := strings.Cut(rest, "-")
	n, err := strconv.Atoi(number)
	if !ok || err != nil || n < 1 || strconv.Itoa(n) != number || len(epoch) != 12 {
		return false
	}
	if _, err := hex.DecodeString(epoch); err != nil {
		return false
	}
	return epoch != s.epoch || n <= s.nextOperation
}

func (operation *workspaceOperation) snapshot() map[string]any {
	entry := map[string]any{
		"operationID": operation.ID,
		"label":       operation.Label,
		"state":       operation.State,
		"exitCode":    nil,
	}
	if operation.ExitCode != nil {
		entry["exitCode"] = *operation.ExitCode
	}
	if operation.ConfigurationID != "" {
		entry["configurationID"] = operation.ConfigurationID
	}
	if operation.terminal() {
		var errorCount int
		if operation.diagnostics != nil {
			errorCount = countDiagnosticErrors(operation.diagnostics)
			entry["errorCount"] = errorCount
		}
		switch operation.State {
		case "cancelled":
			entry["failureKind"] = "cancelled"
		case "failed":
			if operation.diagnostics != nil && errorCount > 0 {
				entry["failureKind"] = "diagnostics"
			} else {
				entry["failureKind"] = "execution"
			}
			if operation.failure != "" {
				entry["message"] = operation.failure
			}
		}
	}
	return entry
}

// dispatchWorkspaceAction runs one authorized workspace action and returns its result. The result is either the
// action's value or the shared failure shape.
func (a *App) dispatchWorkspaceAction(ctx context.Context, conn *workspaceAccess, name string, arguments json.RawMessage) any {
	switch name {
	case workspaceDiagnostics, workspaceCheckChanges, "symbols/query":
		return a.queryWorkspace(ctx, conn, name, arguments)
	case "build/inspect":
		return a.workspaceBuildPage(ctx, conn, arguments)
	case "build/reload":
		var args struct {
			InstanceID string `json:"instanceID"`
		}
		if err := workspaceActionDecodeArguments(arguments, &args); err != nil || args.InstanceID == "" {
			return workspaceActionFailure("INVALID_ARGUMENTS", "instanceID is required")
		}
		return a.onWorkspaceProject(ctx, conn, func(p *project) any {
			for index := range p.build.instances {
				if p.build.instances[index].ID != args.InstanceID {
					continue
				}
				a.reloadBuildModel(p, index)
				return map[string]any{"instanceID": args.InstanceID, "reloading": true}
			}
			return workspaceActionFailure("NOT_FOUND", "Unknown build instance")
		})
	case "build/setOption":
		var args struct {
			InstanceID string          `json:"instanceID"`
			OptionID   string          `json:"optionID"`
			Value      json.RawMessage `json:"value"`
		}
		if err := workspaceActionDecodeArguments(arguments, &args); err != nil || args.InstanceID == "" || args.OptionID == "" {
			return workspaceActionFailure("INVALID_ARGUMENTS", "instanceID and optionID are required")
		}
		return a.onWorkspaceProjectLater(ctx, conn, func(p *project) (<-chan any, any) {
			return a.workspaceActionBuildConfigure(p, args.InstanceID, args.OptionID, args.Value)
		})
	case "build/execute":
		var args workspaceActionBuildExecuteArguments
		if err := workspaceActionDecodeArguments(arguments, &args); err != nil {
			return workspaceActionFailure("INVALID_ARGUMENTS", "The arguments are not valid")
		}
		if args.InstanceID == "" || (args.TaskID == "") == (args.ModelTaskID == "") {
			return workspaceActionFailure("INVALID_ARGUMENTS", "instanceID and exactly one of taskID or modelTaskID are required")
		}
		if args.ModelTaskID != "" && args.TargetID != "" {
			return workspaceActionFailure("INVALID_ARGUMENTS", "A target cannot be supplied with a model task")
		}
		return a.awaitWorkspaceLaunch(ctx, conn, "build", args.WaitMilliseconds, func(p *project) (*workspaceOperation, any) {
			return a.workspaceActionBuildExecute(p, args)
		})
	case "run/listConfigurations":
		return a.onWorkspaceProject(ctx, conn, func(p *project) any { return workspaceActionRunList(p) })
	case "run/startConfiguration":
		var args struct {
			WaitMilliseconds *int   `json:"waitMilliseconds"`
			ConfigurationID  string `json:"configurationID"`
		}
		if err := workspaceActionDecodeArguments(arguments, &args); err != nil || args.ConfigurationID == "" {
			return workspaceActionFailure("INVALID_ARGUMENTS", "configurationID is required")
		}
		return a.awaitWorkspaceLaunch(ctx, conn, "run", args.WaitMilliseconds, func(p *project) (*workspaceOperation, any) {
			return a.workspaceActionRunStart(p, args.ConfigurationID)
		})
	case "run/restartOperation":
		var args struct {
			WaitMilliseconds *int   `json:"waitMilliseconds"`
			OperationID      string `json:"operationID"`
		}
		if err := workspaceActionDecodeArguments(arguments, &args); err != nil || args.OperationID == "" {
			return workspaceActionFailure("INVALID_ARGUMENTS", "operationID is required")
		}
		return a.awaitWorkspaceLaunch(ctx, conn, "run", args.WaitMilliseconds, func(p *project) (*workspaceOperation, any) {
			return a.workspaceActionRunRestart(p, args.OperationID)
		})
	case "operations/list":
		return a.onWorkspaceProject(ctx, conn, func(p *project) any {
			operations := []map[string]any{}
			if operation := p.workspaceAction.current; operation != nil {
				operations = append(operations, operation.snapshot())
			}
			return map[string]any{"operations": operations}
		})
	case "operations/readOutput":
		var args workspaceOutputQuery
		if err := workspaceActionDecodeArguments(arguments, &args); err != nil || args.OperationID == "" {
			return workspaceActionFailure("INVALID_ARGUMENTS", "operationID is required")
		}
		return a.workspaceOperationOutput(ctx, conn, args)
	case "operations/stop":
		var args struct {
			OperationID string `json:"operationID"`
		}
		if err := workspaceActionDecodeArguments(arguments, &args); err != nil || args.OperationID == "" {
			return workspaceActionFailure("INVALID_ARGUMENTS", "operationID is required")
		}
		return a.onWorkspaceProject(ctx, conn, func(p *project) any {
			return a.workspaceOperationStop(p, args.OperationID)
		})
	}
	return workspaceActionFailure("NOT_SUPPORTED", "Unsupported workspace action")
}

// workspaceActionDecodeArguments decodes an action's arguments; empty or null is an empty object.
func workspaceActionDecodeArguments(arguments json.RawMessage, target any) error {
	if len(arguments) == 0 || string(arguments) == "null" {
		return nil
	}
	return json.Unmarshal(arguments, target)
}

// onWorkspaceProject runs fn on the window thread for the project the connection belongs to
// and waits for its answer. A closed or replaced project is refused instead of acting on
// whatever is open now.
func (a *App) onWorkspaceProject(ctx context.Context, conn *workspaceAccess, fn func(*project) any) any {
	answer := make(chan any, 1)
	a.post(func(a *App) {
		// The window may wake after dispatch timed out or the connection was revoked.
		deadline, bounded := ctx.Deadline()
		if ctx.Err() != nil || (bounded && !time.Now().Before(deadline)) {
			answer <- workspaceActionTimeout()
			return
		}
		p := a.project
		if p == nil || p.pluginContext != conn.ref || filepath.Clean(p.root) != filepath.Clean(conn.workspaceKey) {
			answer <- workspaceActionFailure("WORKSPACE_CLOSED", "The connected project is not open")
			return
		}
		if p.standalone || p.remote != nil || !p.trust.allowed() {
			answer <- workspaceActionFailure("PERMISSION_DENIED", "A trusted local workspace is required")
			return
		}
		answer <- fn(p)
	})
	select {
	case result := <-answer:
		return result
	case <-ctx.Done():
		return workspaceActionTimeout()
	}
}

// workspaceActionTimeout is the failure of a call that did not finish before its deadline. A mutation
// may still take effect, so the caller inspects the operations before retrying.
func workspaceActionTimeout() map[string]any {
	return workspaceActionFailure("TIMEOUT", "The request did not finish before its deadline")
}

// onWorkspaceProjectLater runs fn on the window thread like onWorkspaceProject and then waits for the
// answer fn's work sends later on the channel it returned. fn answers at once with a failure
// instead when it refuses the call.
func (a *App) onWorkspaceProjectLater(ctx context.Context, conn *workspaceAccess, fn func(*project) (<-chan any, any)) any {
	answer := a.onWorkspaceProject(ctx, conn, func(p *project) any {
		later, failure := fn(p)
		if failure != nil {
			return failure
		}
		return later
	})
	later, ok := answer.(<-chan any)
	if !ok {
		return answer
	}
	select {
	case result := <-later:
		return result
	case <-ctx.Done():
		return workspaceActionTimeout()
	}
}

// Resolve the wait mode before reserving anything. Waiting never blocks the window
// thread and a deadline never cancels or repeats an execution.
func (a *App) awaitWorkspaceLaunch(ctx context.Context, conn *workspaceAccess, kind string, milliseconds *int, start func(*project) (*workspaceOperation, any)) any {
	var plan struct {
		Until        string
		Milliseconds int
	}
	request := map[string]any{"operation": "workspaceExecutionWait", "kind": kind, "waitMilliseconds": milliseconds}
	if err := a.kernel.PluginWorkflow(ctx, request, &plan); err != nil {
		return a.workspaceProjectionFailure(ctx, err)
	}
	answer := a.onWorkspaceProject(ctx, conn, func(p *project) any {
		operation, failure := start(p)
		if failure != nil {
			return failure
		}
		if plan.Until == "reserved" {
			return operation.snapshot()
		}
		return operation
	})
	operation, ok := answer.(*workspaceOperation)
	if !ok {
		return answer
	}
	ready := operation.launched
	if plan.Until == "finished" {
		ready = operation.finished
	}
	timer := time.NewTimer(time.Duration(plan.Milliseconds) * time.Millisecond)
	defer timer.Stop()
	select {
	case <-ready:
	case <-timer.C:
	case <-ctx.Done():
		return workspaceActionTimeout()
	}
	type finishedCompletion struct {
		status      map[string]any
		diagnostics *plugindiag.Set
		failure     string
		state       string
	}
	reply := a.onWorkspaceProject(ctx, conn, func(p *project) any {
		if p.workspaceAction.current != operation {
			return workspaceActionFailure("OPERATION_EXPIRED", "The operation was replaced by a newer execution")
		}
		result := operation.snapshot()
		if plan.Until == "finished" {
			result["finished"] = operation.terminal()
			if operation.terminal() {
				return finishedCompletion{
					status:      result,
					diagnostics: operation.diagnostics,
					failure:     operation.failure,
					state:       operation.State,
				}
			}
		} else if operation.State == "failed" && operation.failure != "" {
			return workspaceActionFailure("LAUNCH_FAILED", operation.failure)
		}
		return result
	})
	done, ok := reply.(finishedCompletion)
	if !ok {
		return reply
	}
	if done.diagnostics != nil {
		attached := a.attachOperationDiagnostics(ctx, done.status, done.diagnostics, "", plugindiag.SeverityError, 5)
		status, ok := attached.(map[string]any)
		if !ok {
			return attached
		}
		done.status = status
	}
	if done.state == "failed" && done.failure != "" {
		count, _ := done.status["errorCount"].(int)
		if count == 0 {
			return workspaceActionFailure("LAUNCH_FAILED", done.failure)
		}
	}
	return done.status
}

// workspaceOperationStop asks the execution id names to stop: the Build window's operation or one
// of the runs. An execution that already ended, or is already stopping, is answered with its
// state unchanged.
func (a *App) workspaceOperationStop(p *project, id string) any {
	operation, failure := p.workspaceOperationByID(id)
	if failure != nil {
		return failure
	}
	if !operation.terminal() && operation.State != "stopping" {
		live := p.build.latest()
		for _, op := range append([]*buildOperation{p.build.operation}, p.build.running...) {
			if op != nil && op.ide == operation {
				live = op
			}
		}
		if live == nil || live.ide != operation {
			return workspaceActionFailure("OPERATION_EXPIRED", "The operation is no longer the window's execution")
		}
		a.stopOperation(p, live)
	}
	return map[string]any{"operationID": operation.ID, "state": operation.State}
}

// workspaceActionBuildExecuteArguments is the build/execute input.
type workspaceActionBuildExecuteArguments struct {
	WaitMilliseconds *int     `json:"waitMilliseconds"`
	InstanceID       string   `json:"instanceID"`
	TaskID           string   `json:"taskID"`
	ProjectID        string   `json:"projectID"`
	TargetID         string   `json:"targetID"`
	ModelTaskID      string   `json:"modelTaskID"`
	UserArguments    []string `json:"userArguments"`
}

// workspaceActionBuildExecute starts one declared or model task through the Build window's own
// execution path and returns the execution it reserved.
func (a *App) workspaceActionBuildExecute(p *project, args workspaceActionBuildExecuteArguments) (*workspaceOperation, any) {
	index := -1
	for i := range p.build.instances {
		if p.build.instances[i].ID == args.InstanceID {
			index = i
			break
		}
	}
	if index < 0 {
		return nil, workspaceActionFailure("NOT_FOUND", "Unknown build instance")
	}
	if p.build.operation != nil {
		return nil, workspaceActionRefusal(errBuildBusy)
	}
	instance := &p.build.instances[index]
	// A model task names a decoded task; the model must be loaded before it can be
	// chosen. Declared tasks need no model.
	taskID := args.TaskID
	if args.ModelTaskID != "" {
		if !instance.modelLoaded {
			return nil, workspaceActionFailure("NOT_READY", "Reload the build plugin model before running a model task")
		}
		taskID = args.ModelTaskID
	}
	task, modelTask := buildTaskByID(instance, taskID)
	if task == nil && modelTask == nil {
		return nil, workspaceActionFailure("NOT_FOUND", "Unknown build task")
	}
	if task != nil && task.RequiresUserArguments && len(args.UserArguments) == 0 {
		return nil, workspaceActionFailure("INVALID_ARGUMENTS", "This task requires user arguments")
	}
	// Make the requested instance the Build window's selection so the shared run path
	// prepares that plugin's model and tool, not whatever the window selected before.
	a.selectBuildInstance(p, index)
	a.performed("build.task.run", surfacePlugin)
	operation, err := a.runBuildTask(p, args.ProjectID, args.TargetID, taskID, args.UserArguments)
	if err != nil {
		return nil, workspaceActionRefusal(err)
	}
	return operation.ide, nil
}

// workspaceActionBuildLabel names one execution in the operations list.
func workspaceActionBuildLabel(instance *buildInstance, taskID string) string {
	if instance == nil {
		return taskID
	}
	if instance.DisplayName != "" {
		return instance.DisplayName + ": " + taskID
	}
	return instance.BuildSystemID + ": " + taskID
}
