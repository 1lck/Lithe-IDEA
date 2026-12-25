// Package quota tells what is left on the accounts the agents of this computer
// run on. It is Alma's (server-go/internal/quotas, see catalog/LICENSE.alma), but
// for one thing: it does not take a CLI's login to ask the vendor itself. The
// figures are those that the CLIs write down or print, and those of a Magpie
// gateway.
//
// It answers with what it has and reads again behind the answer, so that views can
// ask often.
package quota

import (
	"context"
	"hash/fnv"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"alma-herdr/catalog"
	"alma-herdr/core"
)

const (
	answerWait  = 1500 * time.Millisecond // how long an answer waits for reads
	refreshWait = 20 * time.Second        // the same when the user asks for new figures
	refreshGap  = 20 * time.Second        // between two of those
	readLimit   = 90 * time.Second
	staleAfter  = 15 * time.Minute // from when on figures are dated
	sameReset   = 2 * time.Minute  // how far apart two reads of one reset may be
)

// account is one login, as a source tells of it.
type account struct {
	core.QuotaAccount
	logins []string // the addresses it goes by, for finding it twice
	own    bool     // read here, not told by a gateway
	// seen is when the figures are from, where that is not the read; unsure says
	// that the account may have been used since without a trace here.
	seen   time.Time
	unsure bool
}

// source is one place accounts are read from.
type source struct {
	name  string
	every time.Duration // how long an answer stands
	// due says, once every is over, whether a read can tell anything new since the
	// last one; nil is always.
	due func(last time.Time) bool
	// read reads the accounts; ok=false keeps the ones known.
	read func(ctx context.Context, refresh bool) (accounts []account, ok bool)
}

type kept struct {
	at       time.Time // of the last read
	told     time.Time // of the last one that answered
	accounts []account
	reading  chan struct{} // closed when the read under way ends
}

// Service has the accounts of one home folder.
type Service struct {
	sources []source
	now     func() time.Time

	mu   sync.Mutex
	kept map[string]*kept
}

var (
	servicesMu sync.Mutex
	services   = map[string]*Service{}
)

// Of is the service for home, the same one for every window of this program; ""
// is the home of the user. For another one nothing but its files is read: the CLIs
// and the gateway of this computer would tell of the user's.
func Of(home string) *Service {
	servicesMu.Lock()
	defer servicesMu.Unlock()
	if s := services[home]; s != nil {
		return s
	}
	s := newService(home)
	services[home] = s
	return s
}

func newService(home string) *Service {
	if home != "" {
		return &Service{now: time.Now, sources: []source{
			claudeSource(filepath.Join(home, ".claude.json")),
			codexSource([]string{filepath.Join(home, ".codex")}),
		}}
	}
	home, _ = os.UserHomeDir()
	claude, codex := filepath.Join(home, ".claude.json"), []string{filepath.Join(home, ".codex")}
	if dir := os.Getenv("CLAUDE_CONFIG_DIR"); dir != "" {
		claude = filepath.Join(dir, ".claude.json")
	}
	if dir := os.Getenv("CODEX_HOME"); dir != "" && filepath.Clean(dir) != codex[0] {
		codex = append(codex, dir)
	}
	return &Service{now: time.Now, sources: []source{
		claudeSource(claude),
		codexSource(codex),
		agySource(filepath.Join(home, ".gemini", "antigravity-cli"), catalog.AgyUsage),
		magpieSource(magpieAddress),
	}}
}

// start begins a read of src when one is due, and gives the one under way.
func (s *Service) start(src source, refresh bool) chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.kept == nil {
		s.kept = map[string]*kept{}
	}
	k := s.kept[src.name]
	if k == nil {
		k = &kept{}
		s.kept[src.name] = k
	}
	if k.reading != nil {
		return k.reading
	}
	now := s.now()
	if !k.at.IsZero() {
		age := now.Sub(k.at)
		switch {
		case refresh:
			if age < refreshGap {
				return nil
			}
		case age < src.every, src.due != nil && !src.due(k.at):
			return nil
		}
	}
	done := make(chan struct{})
	k.reading = done
	go func() {
		// Not the context of the answer that began it, which may be long gone.
		ctx, cancel := context.WithTimeout(context.Background(), readLimit)
		defer cancel()
		accounts, ok := src.read(ctx, refresh)
		s.mu.Lock()
		defer s.mu.Unlock()
		k.at, k.reading = now, nil
		if ok {
			k.accounts, k.told = accounts, now
		}
		close(done)
	}()
	return done
}

// Accounts are the accounts with something to tell; pending says that a read is
// still under way. refresh asks for new figures now.
func (s *Service) Accounts(ctx context.Context, refresh bool) (out []core.QuotaAccount, pending bool) {
	wait := answerWait
	if refresh {
		wait = refreshWait
	}
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	var reads []chan struct{}
	for _, src := range s.sources {
		if ch := s.start(src, refresh); ch != nil {
			reads = append(reads, ch)
		}
	}
	for _, ch := range reads {
		select {
		case <-ch:
		case <-ctx.Done():
			select {
			case <-ch:
			default:
				pending = true
			}
		}
	}

	now := s.now()
	var all []account
	s.mu.Lock()
	for _, src := range s.sources {
		k := s.kept[src.name]
		for _, a := range k.accounts {
			switch {
			case !a.AsOf.IsZero():
			case !a.seen.IsZero() && now.Sub(a.seen) > staleAfter:
				a.AsOf = a.seen
			case k.at.Sub(k.told) > staleAfter:
				a.AsOf = k.told // the source has stopped answering
			}
			if a = a.at(now); a.tells() {
				all = append(all, a)
			}
		}
	}
	s.mu.Unlock()
	ids := map[string]int{}
	for _, a := range once(all) {
		a.ID = a.id()
		if ids[a.ID]++; ids[a.ID] > 1 {
			a.ID += "#" + strconv.Itoa(ids[a.ID]) // two that nothing tells apart
		}
		out = append(out, a.QuotaAccount)
	}
	return out, pending
}

// tells reports a figure: rows of words alone are not worth a line.
func (a account) tells() bool {
	return a.Balance != "" || slices.ContainsFunc(a.Windows, func(w core.QuotaWindow) bool { return w.Text == "" })
}

// at is the account at now: a window whose reset has passed since the read is
// whole again, unless it may have been used since.
func (a account) at(now time.Time) account {
	var windows []core.QuotaWindow
	for _, w := range a.Windows {
		if !w.ResetsAt.IsZero() && !w.ResetsAt.After(now) && w.Text == "" {
			if a.unsure && !a.AsOf.IsZero() {
				continue
			}
			w.Used, w.Display, w.ResetsAt = 0, "", time.Time{}
		}
		windows = append(windows, w)
	}
	a.Windows = windows
	return a
}

// once leaves out the logins that are told of twice, here and by a gateway: the
// gateway's stays, which has the plan and the address, unless only its figures
// are of an earlier time.
func once(all []account) (out []account) {
	drop := make([]bool, len(all))
	for i, own := range all {
		for j, told := range all {
			if !own.own || told.own || vendor(own.Provider) != vendor(told.Provider) || !sameLogin(own, told) {
				continue
			}
			if own.AsOf.IsZero() && !told.AsOf.IsZero() {
				drop[j] = true
			} else {
				drop[i] = true
			}
		}
	}
	for i, a := range all {
		if !drop[i] {
			out = append(out, a)
		}
	}
	return out
}

// vendor is the maker behind a provider; the agy login goes by several names.
func vendor(provider string) string {
	switch provider {
	case "agy-tui", "antigravity":
		return "agy"
	}
	return provider
}

func sameLogin(a, b account) bool {
	for _, x := range a.logins {
		if slices.ContainsFunc(b.logins, func(y string) bool { return strings.EqualFold(x, y) }) {
			return true
		}
	}
	return resetTogether(a, b)
}

// resetTogether reports two accounts with a window that resets at the same moment,
// which are one login read twice.
func resetTogether(a, b account) bool {
	for _, x := range a.Windows {
		for _, y := range b.Windows {
			if !x.ResetsAt.IsZero() && !y.ResetsAt.IsZero() && x.ResetsAt.Sub(y.ResetsAt).Abs() <= sameReset {
				return true
			}
		}
	}
	return false
}

// id is a hash: the address stays out of the preferences.
func (a account) id() string {
	h := fnv.New64a()
	h.Write([]byte(a.Provider + "\n" + a.Name + "\n" + strings.ToLower(a.Account)))
	return a.Provider + ":" + strconv.FormatUint(h.Sum64(), 36)
}
