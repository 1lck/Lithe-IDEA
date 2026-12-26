package aiwindow

import (
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/vivaui/viva/app"
)

// ReportCLIRecovery shares the active diagnosis between the workbench and the
// provider page. A notice observed by another workspace can replace it.
func (c *Controller) ReportCLIRecovery(recovery agents.CLIRecovery) {
	c.mu.Lock()
	if c.recoveries == nil {
		c.recoveries = make(map[string]agents.CLIRecovery)
	}
	c.recoveries[recovery.Agent] = recovery
	c.mu.Unlock()
	c.Invalidate()
}

func (c *Controller) CLIRecovery(agent string) (agents.CLIRecovery, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	recovery, ok := c.recoveries[agent]
	return recovery, ok
}

func (c *Controller) clearCLIRecovery(recovery agents.CLIRecovery) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if current, ok := c.recoveries[recovery.Agent]; ok && current == recovery {
		delete(c.recoveries, recovery.Agent)
	}
}

// OpenCLIRecovery opens the existing confirmation dialog for the installation
// the failed conversation used. The caller must be on a window thread.
func (c *Controller) OpenCLIRecovery(application *app.Application, recovery agents.CLIRecovery) error {
	if err := c.Open(application, PageAgents); err != nil {
		return err
	}
	c.mu.Lock()
	current := c.current
	c.mu.Unlock()
	if current != nil {
		current.model.post(func() { current.model.askRecoveryUpdate(recovery) })
	}
	return nil
}

func (m *Model) modelCLIRecovery(agent, model string) (agents.CLIRecovery, bool) {
	if m.opts.cliRecovery == nil || m.opts.CLIs == nil {
		return agents.CLIRecovery{}, false
	}
	owner, exists := m.agent(agent)
	if !exists || !owner.MayRun || !owner.Updatable {
		return agents.CLIRecovery{}, false
	}
	recovery, ok := m.opts.cliRecovery(agent)
	return recovery, ok && recovery.Model == model
}

func (m *Model) askRecoveryUpdate(recovery agents.CLIRecovery) {
	active, ok := m.modelCLIRecovery(recovery.Agent, recovery.Model)
	if !ok || active != recovery {
		return
	}
	m.askUpdateFor([]string{recovery.Agent}, recovery)
}
