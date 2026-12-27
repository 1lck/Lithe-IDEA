package agents

import "github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/sessions"

// The recorded calls and what they add up to are what package sessions works out of the files.
type (
	ByteRange         = sessions.ByteRange
	CallRecord        = sessions.CallRecord
	CallTokens        = sessions.Tokens
	CallCost          = sessions.Cost
	CallSpeed         = sessions.Speed
	Price             = sessions.Rates
	Tokens            = sessions.Totals
	CostTotal         = sessions.CostTotal
	GroupKey          = sessions.GroupKey
	Summary           = sessions.Summary
	SpeedSummary      = sessions.SpeedSummary
	FirstTokenSummary = sessions.FirstTokenSummary
	SpeedRank         = sessions.SpeedRank
	MessageCount      = sessions.MessageCount
	SessionFigures    = sessions.SessionFigures
	SessionTotals     = sessions.SessionTotals
	Quantiles         = sessions.Quantiles
	CalendarOffset    = sessions.CalendarOffset
)

// The categories of a directory that is not a project folder.
const (
	FolderRoot      = string(sessions.FolderRoot)
	FolderTemporary = string(sessions.FolderTemporary)
	FolderHidden    = string(sessions.FolderHidden)
)
