package quota

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"alma-herdr/core"
)

func modTime(path string) time.Time {
	if fi, err := os.Stat(path); err == nil {
		return fi.ModTime()
	}
	return time.Time{}
}

// parseTime is the time in s, zero for none.
func parseTime(s string) time.Time {
	for _, layout := range []string{time.RFC3339Nano, time.DateOnly} {
		if t, err := time.Parse(layout, s); err == nil {
			return t
		}
	}
	return time.Time{}
}

// ---- Codex ----

const (
	codexEvery = time.Minute
	codexDays  = 7          // folders of a day looked at
	codexFiles = 12         // records read, newest first
	codexTail  = 256 * 1024 // of a record, which can be gigabytes
	codexHead  = 64 * 1024  // the first line says the provider
)

var codexProvider = regexp.MustCompile(`"model_provider"\s*:\s*"([^"]*)"`)

// codexSource reads the limits that Codex notes in its newest session records.
func codexSource(homes []string) source {
	return source{name: "codex", every: codexEvery, read: func(context.Context, bool) ([]account, bool) {
		type read struct {
			account
			at time.Time
		}
		var all []read
		for _, home := range homes {
			for _, rec := range codexRecords(home) {
				if a, ok := codexAccount(rec); ok {
					all = append(all, read{a, rec.at})
					break
				}
			}
		}
		// Two homes may hold one login: the newer figures stand.
		slices.SortStableFunc(all, func(x, y read) int { return y.at.Compare(x.at) })
		var out []account
		for _, r := range all {
			if !slices.ContainsFunc(out, func(a account) bool { return resetTogether(a, r.account) }) {
				out = append(out, r.account)
			}
		}
		return out, true
	}}
}

type record struct {
	path string
	at   time.Time
	size int64
}

// codexRecords are the newest records of home, newest first.
func codexRecords(home string) (out []record) {
	days := []string{filepath.Join(home, "sessions")}
	for range 3 { // year, month, day
		var next []string
		for _, dir := range slices.Backward(days) {
			entries, _ := os.ReadDir(dir)
			for _, e := range slices.Backward(entries) {
				if e.IsDir() && len(next) < codexDays {
					next = append(next, filepath.Join(dir, e.Name()))
				}
			}
		}
		slices.Sort(next)
		days = next
	}
	for _, dir := range days {
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".jsonl") {
				continue
			}
			if fi, err := e.Info(); err == nil {
				out = append(out, record{filepath.Join(dir, e.Name()), fi.ModTime(), fi.Size()})
			}
		}
	}
	slices.SortFunc(out, func(x, y record) int { return y.at.Compare(x.at) })
	return out[:min(len(out), codexFiles)]
}

type codexWindow struct {
	Used     *float64 `json:"used_percent"`
	Minutes  float64  `json:"window_minutes"`
	ResetsAt float64  `json:"resets_at"`
}

// codexAccount is the login of a record that says its limits.
func codexAccount(rec record) (account, bool) {
	f, err := os.Open(rec.path)
	if err != nil {
		return account{}, false
	}
	defer f.Close()
	head := make([]byte, min(rec.size, codexHead))
	n, _ := f.ReadAt(head, 0)
	// The limits of another provider are not those of the ChatGPT login.
	if m := codexProvider.FindSubmatch(head[:n]); m != nil && string(m[1]) != "openai" {
		return account{}, false
	}
	tail, _ := io.ReadAll(io.NewSectionReader(f, max(0, rec.size-codexTail), codexTail))
	for _, line := range slices.Backward(bytes.Split(tail, []byte("\n"))) {
		if !bytes.Contains(line, []byte(`"rate_limits"`)) {
			continue
		}
		var said struct {
			Timestamp string `json:"timestamp"`
			Payload   struct {
				Limits struct {
					ID        string       `json:"limit_id"`
					Plan      string       `json:"plan_type"`
					Primary   *codexWindow `json:"primary"`
					Secondary *codexWindow `json:"secondary"`
				} `json:"rate_limits"`
			} `json:"payload"`
		}
		if json.Unmarshal(line, &said) != nil {
			continue
		}
		limits := said.Payload.Limits
		if limits.ID != "" && limits.ID != "codex" {
			continue // the allowance of one model
		}
		a := account{own: true, seen: parseTime(said.Timestamp), QuotaAccount: core.QuotaAccount{Provider: "codex", Name: "Codex", Plan: limits.Plan}}
		for i, w := range []*codexWindow{limits.Primary, limits.Secondary} {
			if w == nil || w.Used == nil {
				continue
			}
			win := core.QuotaWindow{Name: windowName(w.Minutes, i == 0), Used: share(*w.Used)}
			if w.ResetsAt > 0 {
				win.ResetsAt = time.Unix(int64(w.ResetsAt), 0)
			}
			a.Windows = append(a.Windows, win)
		}
		if len(a.Windows) > 0 {
			return a, true
		}
	}
	return account{}, false
}

func share(used float64) float64 { return max(0, min(100, used)) }

// windowName is the name of a window in the words of Magpie, which the views
// translate.
func windowName(minutes float64, primary bool) string {
	const hour, day = 60, 24 * 60
	switch {
	case minutes >= 4*hour && minutes <= 6*hour, minutes <= 0 && primary:
		return "5 hours"
	case minutes >= 6*day && minutes <= 8*day, minutes <= 0:
		return "7 days"
	case minutes >= 28*day && minutes <= 31*day:
		return "Monthly"
	case minutes < day:
		return strconv.Itoa(int(minutes/hour+.5)) + " hours"
	}
	return strconv.Itoa(int(minutes/day+.5)) + " days"
}

// ---- Claude Code ----

const claudeEvery = 2 * time.Minute

// claudeSource reads what Claude Code notes in its .claude.json of its last look at
// the limits. usage has it take one, where it is signed in; without, the note is
// from whenever the user looked at them in it.
func claudeSource(path string, usage func() error) source {
	return source{
		name: "claude", every: claudeEvery, asks: core.QuotaLook,
		due: func(last time.Time) bool { return modTime(path).After(last) },
		read: func(_ context.Context, ask bool) ([]account, bool) {
			data, err := os.ReadFile(path)
			if err != nil {
				return nil, os.IsNotExist(err)
			}
			if ask && usage != nil && bytes.Contains(data, []byte(`"oauthAccount"`)) && usage() == nil {
				if data, err = os.ReadFile(path); err != nil {
					return nil, false
				}
			}
			type window struct {
				Used     *float64 `json:"utilization"`
				ResetsAt string   `json:"resets_at"`
			}
			var conf struct {
				Login *struct {
					ID    string `json:"accountUuid"`
					Email string `json:"emailAddress"`
					Plan  string `json:"organizationType"` // claude_pro
				} `json:"oauthAccount"`
				Noted struct {
					ID          string                     `json:"accountUuid"`
					At          int64                      `json:"fetchedAtMs"`
					Utilization map[string]json.RawMessage `json:"utilization"`
				} `json:"cachedUsageUtilization"`
			}
			if json.Unmarshal(data, &conf) != nil {
				return nil, false // it is being written
			}
			if conf.Login == nil || conf.Noted.At <= 0 || conf.Noted.ID != "" && conf.Noted.ID != conf.Login.ID {
				return nil, true // signed out, or a note of another login
			}
			a := account{own: true, unsure: true, seen: time.UnixMilli(conf.Noted.At), logins: said(conf.Login.Email),
				QuotaAccount: core.QuotaAccount{Provider: "claude", Name: "Claude Code", Account: conf.Login.Email, Plan: claudePlan(conf.Login.Plan)}}
			for _, k := range [][2]string{{"five_hour", "5 hours"}, {"seven_day", "7 days"}, {"seven_day_opus", "7 days · Opus"}, {"seven_day_sonnet", "7 days · Sonnet"}} {
				var w window
				if json.Unmarshal(conf.Noted.Utilization[k[0]], &w) == nil && w.Used != nil {
					a.Windows = append(a.Windows, core.QuotaWindow{Name: k[1], Used: share(*w.Used), ResetsAt: parseTime(w.ResetsAt)})
				}
			}
			return []account{a}, true
		},
	}
}

// claudePlan is the plan in an organizationType: "Pro" of claude_pro.
func claudePlan(kind string) string {
	plan, ok := strings.CutPrefix(kind, "claude_")
	if !ok || plan == "" {
		return ""
	}
	return strings.ToUpper(plan[:1]) + plan[1:]
}

// said are the words in list that say something.
func said(list ...string) []string {
	return slices.DeleteFunc(list, func(s string) bool { return s == "" })
}

// ---- Antigravity ----

// agySource reads `agy usage`, where agy is in use: the command asks the vendor, and
// agy keeps no note of the answer. Signed out, it only says so.
func agySource(dir string, usage func() (string, error)) source {
	return source{
		name: "agy", asks: core.QuotaLook,
		read: func(context.Context, bool) ([]account, bool) {
			if used, _ := os.ReadDir(filepath.Join(dir, "conversations")); len(used) == 0 {
				return nil, true
			}
			text, _ := usage()
			windows := agyWindows(text)
			if len(windows) == 0 {
				return nil, false
			}
			return []account{{own: true, unsure: true, seen: time.Now(), QuotaAccount: core.QuotaAccount{Provider: "agy", Name: "Antigravity", Windows: windows}}}, true
		},
	}
}

var (
	percent  = regexp.MustCompile(`^(\d+(?:\.\d+)?)\s*%$`)
	fiveHour = regexp.MustCompile(`(?i)five\s*hour|5\s*h`)
	weekly   = regexp.MustCompile(`(?i)week`)
)

// agyWindows reads the rows of `agy usage`: the models, the window, what is left
// and when it resets, with tabs between them.
func agyWindows(text string) (out []core.QuotaWindow) {
	for line := range strings.Lines(text) {
		cols := strings.Split(line, "\t")
		for i := range cols {
			cols[i] = strings.TrimSpace(cols[i])
		}
		if len(cols) < 3 || cols[0] == "" {
			continue
		}
		m := percent.FindStringSubmatch(cols[2])
		if m == nil {
			continue
		}
		left, _ := strconv.ParseFloat(m[1], 64)
		w := core.QuotaWindow{Name: cols[1], Group: cols[0], Used: share(100 - left)}
		if fiveHour.MatchString(w.Name) {
			w.Name = "5 hours"
		} else if weekly.MatchString(w.Name) {
			w.Name = "7 days"
		}
		if n := len(w.Group) - len(" models"); n > 0 && strings.EqualFold(w.Group[n:], " models") {
			w.Group = w.Group[:n]
		}
		if len(cols) > 3 {
			w.ResetsAt = parseTime(cols[3])
		}
		out = append(out, w)
	}
	return out
}
