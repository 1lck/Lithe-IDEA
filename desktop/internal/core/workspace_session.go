package core

import "context"

// WorkspaceSession holds the ordered project roots and active tab of a workbench window.
type WorkspaceSession struct {
	Projects []string `json:"projects"`
	Active   string   `json:"active,omitempty"`
}

// WorkspaceSessionRestoreRequest supplies saved tabs, existing directory probes, and launch
// flags so Core can decide whether startup reopens the saved session.
type WorkspaceSessionRestoreRequest struct {
	Saved            WorkspaceSession `json:"saved"`
	ExistingProjects []string         `json:"existingProjects"`
	OpenPath         string           `json:"openPath,omitempty"`
	OpenFile         string           `json:"openFile,omitempty"`
	NewWindow        bool             `json:"newWindow,omitempty"`
}

// WorkspaceSessionRestorePlan is Core's startup restoration plan.
type WorkspaceSessionRestorePlan struct {
	Restore  bool     `json:"restore"`
	Projects []string `json:"projects"`
	Active   string   `json:"active,omitempty"`
}

// NormalizeWorkspaceSession deduplicates and bounds a window's workspace session and resolves its active tab.
func (c *Client) NormalizeWorkspaceSession(ctx context.Context, session WorkspaceSession) (WorkspaceSession, error) {
	var result WorkspaceSession
	err := c.Execute(ctx, "workbench.workspaceSession.normalize", WorkspaceSession{
		Projects: nonNil(session.Projects),
		Active:   session.Active,
	}, &result)
	return result, err
}

// PlanWorkspaceSessionRestore determines which saved project tabs to reopen at startup.
func (c *Client) PlanWorkspaceSessionRestore(ctx context.Context, req WorkspaceSessionRestoreRequest) (WorkspaceSessionRestorePlan, error) {
	req.Saved.Projects = nonNil(req.Saved.Projects)
	req.ExistingProjects = nonNil(req.ExistingProjects)
	var result WorkspaceSessionRestorePlan
	err := c.Execute(ctx, "workbench.workspaceSession.planRestore", req, &result)
	return result, err
}
