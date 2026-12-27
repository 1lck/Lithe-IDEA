package sessions

import (
	"cmp"
	"slices"
)

// MaxCostliest is how many sessions SessionFigures lists.
const MaxCostliest = 50

// SessionFigures are the figures per session of calls. A session counts only its calls among them.
// Tokens leave out reasoning, which is part of the output, and UncachedTokens the prompt cache too. A
// duration is from the start of the first call to the end of the last. CostUSD covers the sessions
// with a priced call.
type SessionFigures struct {
	Count          uint64          `json:"count"`
	Calls          *Quantiles      `json:"calls,omitempty"`
	Tokens         *Quantiles      `json:"tokens,omitempty"`
	UncachedTokens *Quantiles      `json:"uncachedTokens,omitempty"`
	CostUSD        *Quantiles      `json:"costUSD,omitempty"`
	DurationMs     *Quantiles      `json:"durationMs,omitempty"`
	Costliest      []SessionTotals `json:"costliest"`
}

// Quantiles are of the nearest rank, so each is the value of a real session.
type Quantiles struct {
	Sessions uint64  `json:"sessions"`
	Mean     float64 `json:"mean"`
	P50      float64 `json:"p50"`
	P90      float64 `json:"p90"`
	P99      float64 `json:"p99"`
	Max      float64 `json:"max"`
}

func quantilesOf(values []float64) *Quantiles {
	n := len(values)
	if n == 0 {
		return nil
	}
	slices.Sort(values)
	sum := 0.0
	for _, value := range values {
		sum += value
	}
	at := func(percent int) float64 { return values[max((percent*n+99)/100, 1)-1] }
	return &Quantiles{uint64(n), sum / float64(n), at(50), at(90), at(99), values[n-1]}
}

// SessionTotals adds up the calls of a session.
type SessionTotals struct {
	Agent          string     `json:"agent"`
	SessionID      string     `json:"sessionID"`
	Cwd            string     `json:"cwd,omitempty"`
	Calls          uint64     `json:"calls"`
	Tokens         Totals     `json:"tokens"`
	Cost           *CostTotal `json:"cost,omitempty"`
	FirstStartedAt int64      `json:"firstStartedAtMs"`
	LastEndedAt    int64      `json:"lastEndedAtMs"`
}

type sessionTally struct {
	tally
	cwd   string
	ended int64
}

type sessionTallies map[[2]string]*sessionTally

func (s sessionTallies) add(entry *CallEntry, prices *PriceTable) {
	call := &entry.Call
	key := [2]string{entry.Agent, call.SessionID}
	sum := s[key]
	if sum == nil {
		sum = &sessionTally{*newTally(), entry.CWD, call.StartedAtMs}
		s[key] = sum
	}
	sum.add(entry, prices)
	sum.ended = max(sum.ended, call.StartedAtMs+int64(count(call.DurationMs)))
}

func (s sessionTallies) figures(prices *PriceTable, costliest int) SessionFigures {
	figures := SessionFigures{Count: uint64(len(s)), Costliest: []SessionTotals{}}
	var calls, tokens, uncached, costs, durations []float64
	for key, sum := range s {
		calls = append(calls, float64(sum.Calls))
		tokens = append(tokens, float64(sum.Tokens.Total()))
		uncached = append(uncached, float64(sum.Tokens.Input+sum.Tokens.Output))
		durations = append(durations, float64(sum.ended-sum.First))
		if sum.Priced > 0 {
			costs = append(costs, sum.USD)
			figures.Costliest = append(figures.Costliest, SessionTotals{key[0], key[1], sum.cwd, sum.Calls, sum.Tokens, sum.cost(prices), sum.First, sum.ended})
		}
	}
	figures.Calls, figures.Tokens, figures.UncachedTokens = quantilesOf(calls), quantilesOf(tokens), quantilesOf(uncached)
	figures.CostUSD, figures.DurationMs = quantilesOf(costs), quantilesOf(durations)
	slices.SortFunc(figures.Costliest, func(a, b SessionTotals) int {
		return cmp.Or(cmp.Compare(b.Cost.USD, a.Cost.USD), cmp.Compare(a.Agent, b.Agent), cmp.Compare(a.SessionID, b.SessionID))
	})
	figures.Costliest = figures.Costliest[:min(len(figures.Costliest), costliest, MaxCostliest)]
	return figures
}
