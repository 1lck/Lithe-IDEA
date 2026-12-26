package ui

import (
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"alma-herdr/catalog"
	"alma-herdr/core"
)

// prefs is what the views remember across restarts. By conversation: the text not
// sent yet, the messages sent, whether it is pinned and until when it is put off; by
// agent, the models picked last; and which sections of the list are folded.
type prefs struct {
	path string // "" keeps it in memory

	mu    sync.Mutex
	data  prefsData
	dirty map[string]bool // what was changed since the last save
	timer *time.Timer
}

type prefsData struct {
	Drafts  map[string]string     `json:"drafts,omitempty"`
	History map[string]historyBox `json:"history,omitempty"`
	Recent  map[string][]string   `json:"recentModels,omitempty"`
	Pinned  map[string]bool       `json:"pinned,omitempty"` // conversations kept at the top
	Folds   map[string]bool       `json:"folds,omitempty"`  // sections of the list, folded or not
	Later   map[string]int64      `json:"later,omitempty"`  // when conversations put off are back, in Unix milliseconds

	ManualResume bool `json:"manualResume,omitempty"` // do not go on by itself after a usage limit

	Open     map[string]string `json:"open,omitempty"`     // by workspace, the conversation shown last
	ChatSide bool              `json:"chatSide,omitempty"` // the chat is beside the editor

	QuotaPins   map[string]bool `json:"quotaPins,omitempty"` // the accounts whose quota stays in sight
	QuotaHidden bool            `json:"quotaHidden,omitempty"`
}

type historyBox struct {
	At    time.Time `json:"at"`
	Items []string  `json:"items"` // oldest first
}

const (
	historyMax   = 100 // messages a conversation keeps
	historyBoxes = 60  // conversations kept, the ones written to last
	saveAfter    = 500 * time.Millisecond
)

// prefsFile serializes the windows of one process that share a file.
var prefsFile sync.Mutex

func openPrefs(dir string) *prefs {
	p := &prefs{dirty: map[string]bool{}}
	if dir != "" {
		p.path = filepath.Join(dir, "composer.json")
		p.data = readPrefs(p.path)
	}
	p.data.fill()
	return p
}

func readPrefs(path string) (d prefsData) {
	if raw, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(raw, &d) // a damaged file counts as an empty one
	}
	d.fill()
	return d
}

func (d *prefsData) fill() {
	if d.Drafts == nil {
		d.Drafts = map[string]string{}
	}
	if d.History == nil {
		d.History = map[string]historyBox{}
	}
	if d.Recent == nil {
		d.Recent = map[string][]string{}
	}
	if d.Pinned == nil {
		d.Pinned = map[string]bool{}
	}
	if d.Folds == nil {
		d.Folds = map[string]bool{}
	}
	if d.Later == nil {
		d.Later = map[string]int64{}
	}
	if d.Open == nil {
		d.Open = map[string]string{}
	}
	if d.QuotaPins == nil {
		d.QuotaPins = map[string]bool{}
	}
}

// prefsKey names a conversation the same way in every run; "" for one whose CLI
// has not said its ID yet.
func prefsKey(sess core.Session) string {
	if sess.SessionID == "" {
		return ""
	}
	return string(sess.Agent) + ":" + sess.SessionID
}

func (p *prefs) draft(key string) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.data.Drafts[key]
}

func (p *prefs) setDraft(key, text string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if key == "" || p.data.Drafts[key] == text {
		return
	}
	if strings.TrimSpace(text) == "" {
		delete(p.data.Drafts, key)
	} else {
		p.data.Drafts[key] = text
	}
	p.changed("draft " + key)
}

func (p *prefs) history(key string) []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.data.History[key].Items
}

func (p *prefs) recent(agent string) []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.data.Recent[agent]
}

func (p *prefs) pushRecent(agent, model string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.data.Recent[agent] = catalog.PushRecent(p.data.Recent[agent], model)
	p.changed("recent " + agent)
}

func (p *prefs) pinned(key string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.data.Pinned[key]
}

func (p *prefs) pin(key string, on bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if on {
		p.data.Pinned[key] = true
	} else {
		delete(p.data.Pinned, key)
	}
	p.changed("pin " + key)
}

// folded reports whether a section of the list is folded; it starts as start.
func (p *prefs) folded(section string, start bool) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if folded, ok := p.data.Folds[section]; ok {
		return folded
	}
	return start
}

func (p *prefs) fold(section string, folded bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.data.Folds[section] = folded
	p.changed("fold " + section)
}

// place is where the chat was last.
func (p *prefs) place() Place {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.data.ChatSide {
		return PlaceSidebar
	}
	return PlaceEditor
}

func (p *prefs) setPlace(place Place) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if side := place == PlaceSidebar; p.data.ChatSide != side {
		p.data.ChatSide = side
		p.changed("chat-side")
	}
}

// lastOpen is the conversation of workspace that was shown last.
func (p *prefs) lastOpen(workspace string) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.data.Open[workspace]
}

func (p *prefs) setLastOpen(workspace, key string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if key != "" && p.data.Open[workspace] != key {
		p.data.Open[workspace] = key
		p.changed("open " + workspace)
	}
}

// addHistory records a message that was sent.
func (p *prefs) addHistory(key, text string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	items := p.data.History[key].Items
	if text = strings.TrimSpace(text); text == "" || len(items) > 0 && items[len(items)-1] == text {
		return
	}
	items = append(slices.Clone(items), text)
	p.data.History[key] = historyBox{At: time.Now(), Items: items[max(0, len(items)-historyMax):]}
	if key != "" {
		p.changed("history " + key)
	}
}

// changed saves soon; mu is held.
func (p *prefs) changed(what string) {
	if p.path == "" {
		return
	}
	p.dirty[what] = true
	if p.timer == nil {
		p.timer = time.AfterFunc(saveAfter, func() { _ = p.save() })
	}
}

// save writes what changed here into the file as it is now: another window may
// have written other conversations to it.
func (p *prefs) save() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.timer != nil {
		p.timer.Stop()
		p.timer = nil
	}
	if len(p.dirty) == 0 {
		return nil
	}
	prefsFile.Lock()
	defer prefsFile.Unlock()
	d := readPrefs(p.path)
	for what := range p.dirty {
		kind, key, _ := strings.Cut(what, " ")
		switch kind {
		case "draft":
			d.Drafts[key] = p.data.Drafts[key]
			if d.Drafts[key] == "" {
				delete(d.Drafts, key)
			}
		case "history":
			d.History[key] = p.data.History[key]
		case "recent":
			d.Recent[key] = p.data.Recent[key]
		case "pin":
			if d.Pinned[key] = p.data.Pinned[key]; !d.Pinned[key] {
				delete(d.Pinned, key)
			}
		case "fold":
			d.Folds[key] = p.data.Folds[key]
		case "later":
			d.Later[key] = p.data.Later[key] // zero for one back in the list
		case "manual-resume":
			d.ManualResume = p.data.ManualResume
		case "quota-pin":
			if d.QuotaPins[key] = p.data.QuotaPins[key]; !d.QuotaPins[key] {
				delete(d.QuotaPins, key)
			}
		case "open":
			d.Open[key] = p.data.Open[key]
		case "chat-side":
			d.ChatSide = p.data.ChatSide
		case "quota-hidden":
			d.QuotaHidden = p.data.QuotaHidden
		}
	}
	now := time.Now().UnixMilli()
	maps.DeleteFunc(d.Later, func(_ string, until int64) bool { return until <= now })
	if len(d.History) > historyBoxes {
		keys := slices.SortedFunc(maps.Keys(d.History), func(a, b string) int { return d.History[b].At.Compare(d.History[a].At) })
		for _, key := range keys[historyBoxes:] {
			delete(d.History, key)
		}
	}
	raw, err := json.Marshal(d)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p.path), 0o700); err != nil {
		return err
	}
	tmp := p.path + ".tmp"
	if err := os.WriteFile(tmp, raw, fs.FileMode(0o600)); err != nil {
		return err
	}
	if err := os.Rename(tmp, p.path); err != nil {
		return errors.Join(err, os.Remove(tmp))
	}
	clear(p.dirty)
	return nil
}

// historyNav walks through the messages sent from a composer, as Up and Down do
// in a shell: only in an empty box, or in one that still shows what they
// brought back.
type historyNav struct {
	pos    int
	shown  string
	active bool
}

func (n *historyNav) browsing(text string) bool { return n.active && text == n.shown }

// step is the text that replaces text, for Up (-1) or Down (+1) with the caret
// at the rune caret; ok is false when the key is not the history's.
func (n *historyNav) step(items []string, text string, caret, by int) (next string, ok bool) {
	browsing := n.browsing(text)
	runes := []rune(text)
	caret = min(max(caret, 0), len(runes))
	if by < 0 {
		if !browsing && text != "" || len(items) == 0 || slices.Contains(runes[:caret], '\n') {
			return "", false
		}
		pos := len(items) - 1
		if browsing {
			pos = max(min(n.pos-1, pos), 0) // the oldest stays
		}
		*n = historyNav{pos: pos, shown: items[pos], active: true}
		return n.shown, true
	}
	if !browsing || slices.Contains(runes[caret:], '\n') {
		return "", false
	}
	if n.pos+1 >= len(items) {
		*n = historyNav{}
		return "", true
	}
	*n = historyNav{pos: n.pos + 1, shown: items[n.pos+1], active: true}
	return n.shown, true
}
