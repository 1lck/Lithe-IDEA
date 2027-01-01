package workbench

import "errors"

// A run starts through the Run window's own
// configuration path (startRunConfiguration), so the same saves, launch options and build
// provider apply. These methods never disclose environment values or launch arguments.

// workspaceActionRunList lists the saved run configurations with their readiness. Only identity,
// name and whether the run can start now are returned.
func workspaceActionRunList(p *project) any {
	configurations := make([]map[string]any, 0, len(p.runConfigs.list))
	for _, configuration := range p.runConfigs.list {
		configurations = append(configurations, map[string]any{
			"configurationID": configuration.ID,
			"name":            configuration.Name,
			"category":        configuration.Category,
			"ready":           p.runConfigurationReady(configuration),
		})
	}
	return map[string]any{"configurations": configurations, "loading": p.runConfigs.loading}
}

// workspaceActionRunStart starts a run configuration through the Run window and returns the execution
// it reserved. A refused start reserves nothing and is answered with the refusal's code.
func (a *App) workspaceActionRunStart(p *project, configurationID string) (*workspaceOperation, any) {
	a.performed("run.configuration.run", surfacePlugin)
	operation, err := a.startRunConfiguration(p, configurationID)
	if err != nil {
		return nil, workspaceActionRefusal(err)
	}
	return operation.ide, nil
}

// workspaceActionRunRestart starts again the run configuration of one run operation, as a new execution
// with a new ID. A build execution has no configuration to reuse, and an execution that is still
// active must be stopped first, so a restart never runs two executions of the window at once.
func (a *App) workspaceActionRunRestart(p *project, operationID string) (*workspaceOperation, any) {
	operation, failure := p.workspaceOperationByID(operationID)
	if failure != nil {
		return nil, failure
	}
	if operation.ConfigurationID == "" {
		return nil, workspaceActionFailure("NOT_AVAILABLE", "This operation was not started from a run configuration")
	}
	if !operation.terminal() {
		return nil, workspaceActionFailure("BUSY", "The operation is still active; stop it first")
	}
	return a.workspaceActionRunStart(p, operation.ConfigurationID)
}

// workspaceActionRefusal is the failure of a refused start: its own code when the window refused it,
// OPERATION_FAILED for anything else.
func workspaceActionRefusal(err error) any {
	var refusal *buildRefusal
	if errors.As(err, &refusal) {
		return workspaceActionFailure(refusal.code, refusal.message)
	}
	return workspaceActionFailure("OPERATION_FAILED", err.Error())
}
