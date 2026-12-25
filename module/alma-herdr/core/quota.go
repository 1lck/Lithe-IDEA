package core

import "time"

// QuotaRead is how far a read of the quotas may go. Nobody is asked behind the
// user's back: that takes a look at the panel.
type QuotaRead int

const (
	QuotaKept    QuotaRead = iota // what is noted on this computer
	QuotaLook                     // the CLIs ask their vendors
	QuotaRefresh                  // and so does the gateway
)

// QuotaAccount is what is left on one account that agents run on.
type QuotaAccount struct {
	ID       string // names it in the preferences, without the address in it
	Provider string // claude, codex, agy, or the vendor a gateway names
	Icon     string // the mark a gateway names, such as "deepseek-color"
	Name     string
	Account  string // whose it is
	Plan     string
	Balance  string
	AsOf     time.Time // the figures are from then; zero for current ones
	Windows  []QuotaWindow
}

// QuotaWindow is one allowance of an account: Used percent of it is spent.
type QuotaWindow struct {
	Name      string // "5 hours", "7 days", "7 days · Opus", or the vendor's own
	Group     string // the models that share it
	Used      float64
	Display   string // the vendor's own count, such as "7.48 / 50"
	Text      string // words in place of a share
	Unlimited bool
	ResetsAt  time.Time
}
