package agents

// CLIUpdateRequired is the session notice a plugin reports when the active
// CLI and model have a confirmed version incompatibility.
const CLIUpdateRequired = "agents.cliUpdateRequired"

// CLIRecovery identifies the installation and model a plugin diagnosed.
// It is kept in memory so a later launch cannot inherit a stale diagnosis.
type CLIRecovery struct {
	Agent, Workspace, Path, Version, Model string
}

// CLIUpdateNotice is the serial of the newest matching row the update brings, 0 without one.
func (u ViewUpdate) CLIUpdateNotice() uint64 {
	var serial uint64
	note := func(row *Entry) {
		if row.Kind == EntryNotice && row.Code == CLIUpdateRequired {
			serial = max(serial, row.Serial)
		}
	}
	for i := range u.Rows {
		note(&u.Rows[i])
	}
	for _, edit := range u.Edits {
		if edit.Row != nil {
			note(edit.Row)
		}
	}
	return serial
}
