package records

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/1lck/Lithe-IDEA/desktop/internal/atomicfile"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/sessions"
)

// The files of the data directory. No session file can bring back what is in them.
const (
	settingsFile = "usage-settings.json"
	historyFile  = "rate-limit-history.json"
	archiveFile  = "archived-sessions.json"

	maxSettingsFile = 1 << 20
	maxHistoryFile  = 32 << 20
	maxArchiveFile  = 16 << 20
)

// userData is what the data directory holds: what the user set, the history of the rate limits and
// the sessions the user archived. Nothing is kept without a directory.
type userData struct {
	directory string
	settings  settings
	history   rateHistory
	// archived has the time each session was archived, by agent and session.
	archived map[string]map[string]int64
}

// settings are never changed in place, as readers hold parts of them.
type settings struct {
	// Prices are by agent and the model its calls count under.
	Prices map[string]map[string]sessions.Rates `json:"prices,omitempty"`
	// Currency is what costs are shown in, "" for US dollars. It is one of ExchangeRates.
	Currency      string                  `json:"currency,omitempty"`
	ExchangeRates map[string]exchangeRate `json:"exchangeRates,omitempty"`
	// Alerts are thresholds in percent, ascending, by agent and rate-limit window.
	Alerts map[string]map[string][]int `json:"alerts,omitempty"`
	// Gateways are the providers whose calls count under the one the model names, sorted.
	Gateways []string `json:"gateways,omitempty"`
	// ModelAliases map custom or requested model names to standard model IDs.
	ModelAliases map[string]string `json:"modelAliases,omitempty"`
}

type exchangeRate struct {
	PerUSD   float64 `json:"perUSD"`
	AtMs     int64   `json:"atMs"`
	PluginID string  `json:"pluginID"`
	AgentID  string  `json:"agentID"`
}

type savedSettings struct {
	Version  int      `json:"version"`
	Settings settings `json:"settings"`
}

type savedHistory struct {
	Version int `json:"version"`
	History struct {
		Agents rateHistory `json:"agents"`
	} `json:"history"`
}

type savedArchive struct {
	Version  int                         `json:"version"`
	Sessions map[string]map[string]int64 `json:"sessions"`
}

// openUserData reads the files in directory. One that cannot be read is moved aside, for the next
// save not to lose what it holds.
func (r *Records) openUserData(directory string) userData {
	data := userData{directory: directory, history: rateHistory{}, archived: map[string]map[string]int64{}}
	if directory == "" {
		return data
	}
	data.settings = load[savedSettings](r, directory, settingsFile, maxSettingsFile).Settings
	data.settings.keepValid()
	if history := load[savedHistory](r, directory, historyFile, maxHistoryFile).History.Agents; history != nil {
		data.history = history
		data.history.keepValid()
	}
	archive := load[savedArchive](r, directory, archiveFile, maxArchiveFile)
	for key, marked := range archive.Sessions {
		maps.DeleteFunc(marked, func(id string, _ int64) bool { return !validSessionID(id) })
		if _, _, ok := splitKey(key); ok && len(marked) != 0 {
			data.archived[key] = marked
		}
	}
	return data
}

// load reads a file of version 1. The result is empty when there is none.
func load[T interface{ version() int }](r *Records, directory, name string, limit int64) T {
	var saved, empty T
	path := filepath.Join(directory, name)
	data, err := readBounded(path, limit)
	if errors.Is(err, fs.ErrNotExist) {
		return empty
	}
	if err == nil {
		err = decode(data, &saved)
	}
	if err == nil && saved.version() != 1 {
		err = errors.New("unknown version")
	}
	if err != nil {
		aside := strings.TrimSuffix(path, ".json") + ".unreadable.json"
		r.failed("agent_usage_file", errors.Join(err, os.Rename(path, aside)))
		return empty
	}
	return saved
}

func (s savedSettings) version() int { return s.Version }
func (s savedHistory) version() int  { return s.Version }
func (s savedArchive) version() int  { return s.Version }

func readBounded(path string, limit int64) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err == nil && int64(len(data)) > limit {
		err = errors.New("the file is too large")
	}
	return data, err
}

func save(directory, name string, limit int, content any) error {
	data, err := json.Marshal(content)
	if err != nil {
		return err
	}
	if len(data) > limit {
		return errors.New("the file is too large")
	}
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return err
	}
	return atomicfile.Write(filepath.Join(directory, name), data, 0o600)
}

// keepValid drops what the commands would have refused, from a file somebody edited.
func (s *settings) keepValid() {
	noAgent := func(key string) bool { _, _, ok := splitKey(key); return !ok }
	for _, models := range s.Prices {
		maps.DeleteFunc(models, func(model string, price sessions.Rates) bool { return !validLabel(model) || !validPrice(price) })
	}
	maps.DeleteFunc(s.Prices, func(key string, models map[string]sessions.Rates) bool {
		return noAgent(key) || len(models) == 0 || len(models) > maxPricedModels
	})
	maps.DeleteFunc(s.ExchangeRates, func(code string, rate exchangeRate) bool { return !validCurrency(code) || !validRate(rate.PerUSD) })
	if _, ok := s.ExchangeRates[s.Currency]; !ok {
		s.Currency = ""
	}
	for _, windows := range s.Alerts {
		maps.DeleteFunc(windows, func(window string, thresholds []int) bool { return !validLabel(window) || !validThresholds(thresholds) })
	}
	maps.DeleteFunc(s.Alerts, func(key string, windows map[string][]int) bool {
		return noAgent(key) || len(windows) == 0 || len(windows) > maxWindows
	})
	s.Gateways = slices.DeleteFunc(s.Gateways, func(provider string) bool { return !validGateway(provider) })
	slices.Sort(s.Gateways)
	s.Gateways = slices.Compact(s.Gateways)
	s.Gateways = s.Gateways[:min(len(s.Gateways), maxGateways)]
	maps.DeleteFunc(s.ModelAliases, func(from, to string) bool {
		return !validLabel(from) || !validLabel(to) || strings.EqualFold(from, to)
	})
	if len(s.ModelAliases) > maxModelAliases {
		keys := slices.Sorted(maps.Keys(s.ModelAliases))
		for _, drop := range keys[maxModelAliases:] {
			delete(s.ModelAliases, drop)
		}
	}
	if len(s.ModelAliases) == 0 {
		s.ModelAliases = nil
	}
}

// clone is a copy that may be changed.
func (s settings) clone() settings {
	next := s
	next.Prices, next.Alerts = maps.Clone(s.Prices), maps.Clone(s.Alerts)
	next.ExchangeRates, next.Gateways = maps.Clone(s.ExchangeRates), slices.Clone(s.Gateways)
	next.ModelAliases = maps.Clone(s.ModelAliases)
	return next
}

// changed is a copy of all with one value of a key set, or removed when it is nil.
func changed[V any](all map[string]map[string]V, key, name string, value *V) map[string]map[string]V {
	of := maps.Clone(all[key])
	if of == nil {
		of = map[string]V{}
	}
	if value != nil {
		of[name] = *value
	} else {
		delete(of, name)
	}
	next := maps.Clone(all)
	if next == nil {
		next = map[string]map[string]V{}
	}
	if next[key] = of; len(of) == 0 {
		delete(next, key)
	}
	return next
}

func validLabel(label string) bool { return label != "" && len(label) <= maxLabel }

// validSessionID is whether the cache could have a session of that name.
func validSessionID(id string) bool {
	return id != "" && len(id) <= maxID && !strings.ContainsFunc(id, unicode.IsControl)
}

const (
	maxHistoryAge    = 35 * 24 * 60 * 60_000
	maxHistoryPoints = 4000
	// pointGap is how far the points of a cycle are apart. A reading before that replaces the last.
	pointGap = 5 * 60_000
	// resetJitter is how much the reset time some providers report moves within a cycle.
	resetJitter = 60_000
)

// rateHistory has the readings of the rate limits by agent and window, the oldest first.
type rateHistory map[string]map[string]*windowHistory

type windowHistory struct {
	Label         string             `json:"label,omitempty"`
	WindowMinutes uint64             `json:"windowMinutes,omitempty"`
	Points        []agents.RatePoint `json:"points"`
}

// note adds the windows of a snapshot and tells whether there is a new point to save. A reading that
// only replaces the last is saved with the next one.
func (h rateHistory) note(key string, snapshot rateSnapshot) bool {
	added := false
	windows := h[key]
	if windows == nil {
		windows = map[string]*windowHistory{}
		h[key] = windows
	}
	for _, window := range snapshot.Windows {
		kept := windows[window.ID]
		if kept == nil {
			kept = &windowHistory{}
			windows[window.ID] = kept
		}
		kept.Label, kept.WindowMinutes = window.Label, window.WindowMinutes
		point := agents.RatePoint{AtMs: snapshot.AtMs, UsedPercent: window.UsedPercent, ResetsAtMs: window.ResetsAtMs}
		if len(kept.Points) != 0 {
			last := &kept.Points[len(kept.Points)-1]
			if point.AtMs < last.AtMs || point.UsedPercent == last.UsedPercent && point.ResetsAtMs == last.ResetsAtMs {
				continue
			}
			if !startsCycle(*last, point) && point.AtMs-last.AtMs < pointGap {
				last.UsedPercent, last.ResetsAtMs = point.UsedPercent, point.ResetsAtMs
				continue
			}
		}
		kept.Points = append(kept.Points, point)
		added = true
	}
	if added {
		h.prune(snapshot.AtMs)
	}
	return added
}

func startsCycle(last, next agents.RatePoint) bool {
	moved := next.ResetsAtMs - last.ResetsAtMs
	return next.UsedPercent < last.UsedPercent || (last.ResetsAtMs == 0) != (next.ResetsAtMs == 0) || max(moved, -moved) > resetJitter
}

func (h rateHistory) prune(now int64) {
	for key, windows := range h {
		for id, window := range windows {
			window.Points = slices.DeleteFunc(window.Points, func(p agents.RatePoint) bool { return p.AtMs < now-maxHistoryAge })
			window.Points = slices.Delete(window.Points, 0, max(0, len(window.Points)-maxHistoryPoints))
			if len(window.Points) == 0 {
				delete(windows, id)
			}
		}
		if len(windows) == 0 {
			delete(h, key)
		}
	}
}

func (h rateHistory) keepValid() {
	for key, windows := range h {
		if _, _, ok := splitKey(key); !ok {
			delete(h, key)
			continue
		}
		for id, window := range windows {
			if window == nil || id == "" {
				delete(windows, id)
				continue
			}
			window.Points = slices.DeleteFunc(window.Points, func(p agents.RatePoint) bool { return !(p.UsedPercent >= 0 && p.UsedPercent <= 100) })
			slices.SortStableFunc(window.Points, func(a, b agents.RatePoint) int { return int(min(max(a.AtMs-b.AtMs, -1), 1)) })
		}
	}
	h.prune(now())
}

func (d *userData) saveHistory() error {
	if d.directory == "" {
		return nil
	}
	saved := savedHistory{Version: 1}
	saved.History.Agents = d.history
	return save(d.directory, historyFile, maxHistoryFile, saved)
}

func (d *userData) forgetHistory(key string) error {
	if _, ok := d.history[key]; !ok {
		return nil
	}
	delete(d.history, key)
	return d.saveHistory()
}

// setArchived keeps the marks of an agent, or removes them when there are none.
func (d *userData) setArchived(key string, marked map[string]int64) error {
	next := maps.Clone(d.archived)
	if next[key] = marked; len(marked) == 0 {
		delete(next, key)
	}
	if err := save(d.directory, archiveFile, maxArchiveFile, savedArchive{1, next}); err != nil {
		return err
	}
	d.archived = next
	return nil
}

func (d *userData) forgetArchived(key string) error {
	if _, ok := d.archived[key]; !ok {
		return nil
	}
	return d.setArchived(key, nil)
}
