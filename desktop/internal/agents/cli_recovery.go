package agents

// CLIUpdateRequired is the session notice a plugin reports when the active
// CLI and model have a confirmed version incompatibility.
const CLIUpdateRequired = "agents.cliUpdateRequired"

// CLIRecovery identifies the installation and model a plugin diagnosed.
// It is kept in memory so a later launch cannot inherit a stale diagnosis.
type CLIRecovery struct {
	Agent, Workspace, Path, Version, Model string
}

// CLIUpdateNotice locates the newest matching row in a projection update.
// Projected notices in the compact event stream carry only their kind.
func (b ProjectionBatch) CLIUpdateNotice() uint64 {
	var serial uint64
	for _, page := range b.Pages {
		for _, row := range page.Rows {
			if row.Kind == EntryNotice && row.Code == CLIUpdateRequired {
				serial = max(serial, row.Serial)
			}
		}
		for _, edit := range page.Edits {
			if row := edit.Row; row != nil && row.Kind == EntryNotice && row.Code == CLIUpdateRequired {
				serial = max(serial, row.Serial)
			}
		}
	}
	return serial
}
