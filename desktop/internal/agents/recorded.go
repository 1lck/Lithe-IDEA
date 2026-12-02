package agents

import "slices"

// Recorded turns occupy the reserved range in the shared projection contract.
const recordTurnFloor uint64 = 1 << 61

func RecordedTurn(turn uint64) bool { return turn >= recordTurnFloor }

// HideHistory stops displaying revoked records before the asynchronous Core purge completes.
func (t *Transcript) HideHistory(ticket uint64) {
	t.minimumTicket = ticket
	t.Entries = slices.DeleteFunc(t.Entries, func(e Entry) bool { return RecordedTurn(e.Turn) })
	t.Files = ProjectedFiles{}
}
