package settingswindow

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/ui"
)

// NetworkSettings are the stored proxy settings of the application's own HTTP traffic.
// Mode is "" (the system's proxies), "direct" or "custom"; ProxyType "" (HTTP) or
// "socks5". The password is not here: it lives in the platform secret store, with
// PasswordIdentity naming the endpoint and account it was saved for.
type NetworkSettings struct {
	Mode             string                     `json:"mode,omitempty"`
	ProxyType        string                     `json:"proxyType,omitempty"`
	Host             string                     `json:"host,omitempty"`
	Port             int                        `json:"port,omitempty"`
	Username         string                     `json:"username,omitempty"`
	Exclusions       []string                   `json:"exclusions,omitempty"`
	PasswordIdentity *core.NetworkProxyIdentity `json:"passwordIdentity,omitempty"`
	// HasPassword says a password is stored, so the page can say so without reading it.
	HasPassword bool `json:"hasPassword,omitempty"`
}

var (
	networkModes = []string{"", "direct", "custom"}
	proxyTypes   = []string{"", "socks5"}
)

// NetworkCheck is the outcome of the Network page's connection check. Incomplete says the
// draft names no complete custom server, so nothing was sent. Otherwise Err says why no
// answer came, or Status is the HTTP status of the answer, which came after Elapsed.
// IgnoredExclusions are the draft's exclusion entries Core could not read, which send no
// host direct.
type NetworkCheck struct {
	Incomplete        bool
	Status            int
	Elapsed           time.Duration
	Err               error
	IgnoredExclusions []string
}

// networkCheckTimeout bounds a connection check, Core's reading of the draft included.
const networkCheckTimeout = 10 * time.Second

// networkCheckState is the Network page's connection check. It runs off the window thread
// and the page reads its outcome under the lock. A new check or a reload of the draft makes
// the run in flight stale, so its outcome is dropped.
type networkCheckState struct {
	mu      sync.Mutex
	running bool
	run     int
	active  int
	idle    chan struct{}
	outcome *NetworkCheck
}

func (s *networkCheckState) track() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.active == 0 {
		s.idle = make(chan struct{})
	}
	s.active++
}

func (s *networkCheckState) untrack() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.active--
	if s.active == 0 && s.idle != nil {
		close(s.idle)
		s.idle = nil
	}
}

func (s *networkCheckState) idleChan() <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.idle
}

// begin starts a run and returns its number.
func (s *networkCheckState) begin() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.run++
	s.running, s.outcome = true, nil
	return s.run
}

// finish keeps the outcome of run, unless a later run or a reset made it stale.
func (s *networkCheckState) finish(run int, outcome NetworkCheck) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if run == s.run {
		s.running, s.outcome = false, &outcome
	}
}

// reset forgets the outcome and makes the run in flight stale.
func (s *networkCheckState) reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.run++
	s.running, s.outcome = false, nil
}

// state is whether a run is in flight and the last outcome.
func (s *networkCheckState) state() (bool, *NetworkCheck) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running, s.outcome
}

// networkDraft is the Network page's unsaved edit. The page fills it from the stored
// settings when it is first shown and after each apply; Apply hands it to the owner.
type networkDraft struct {
	loaded               bool
	mode, proxyType      string
	host, port, username ui.Field
	password, exclusions ui.Field
	clearPassword        bool
	failure              string
	check                networkCheckState
}

func networkPortText(port int) string {
	if port <= 0 {
		return ""
	}
	return strconv.Itoa(port)
}

func (d *networkDraft) matches(stored NetworkSettings) bool {
	return d.mode == stored.Mode &&
		d.proxyType == stored.ProxyType &&
		d.host.Text() == stored.Host &&
		d.port.Text() == networkPortText(stored.Port) &&
		d.username.Text() == stored.Username &&
		d.password.Text() == "" &&
		!d.clearPassword &&
		d.exclusions.Text() == strings.Join(stored.Exclusions, ", ")
}

// load puts the stored settings in the draft. The password field starts empty: a stored
// password is never shown, and an empty field keeps it.
func (d *networkDraft) load(stored NetworkSettings) {
	d.loaded = true
	d.mode, d.proxyType = stored.Mode, stored.ProxyType
	d.host.SetText(stored.Host)
	d.port.SetText(networkPortText(stored.Port))
	d.username.SetText(stored.Username)
	d.password.SetText("")
	d.exclusions.SetText(strings.Join(stored.Exclusions, ", "))
	d.clearPassword, d.failure = false, ""
	d.check.reset()
}

// settings is what the draft would store, and the password to save: nil keeps the
// stored one, an empty string removes it.
func (d *networkDraft) settings(stored NetworkSettings) (NetworkSettings, *string, bool) {
	out := NetworkSettings{Mode: d.mode, ProxyType: d.proxyType, PasswordIdentity: stored.PasswordIdentity, HasPassword: stored.HasPassword}
	out.Host = strings.TrimSpace(d.host.Text())
	if text := strings.TrimSpace(d.port.Text()); text != "" {
		port, err := strconv.Atoi(text)
		if err != nil || port < 1 || port > 65535 {
			return out, nil, false
		}
		out.Port = port
	}
	out.Username = strings.TrimSpace(d.username.Text())
	for _, entry := range strings.FieldsFunc(d.exclusions.Text(), func(r rune) bool { return r == ',' || r == ';' || r == '\n' }) {
		if entry = strings.TrimSpace(entry); entry != "" && !slices.Contains(out.Exclusions, entry) {
			out.Exclusions = append(out.Exclusions, entry)
		}
	}
	var password *string
	switch {
	case d.clearPassword:
		empty := ""
		password = &empty
	case d.password.Text() != "":
		text := d.password.Text()
		password = &text
	}
	return out, password, true
}

// networkPage is the Network page: whether the application's own requests use the
// system's proxies, go direct or go through a server the user names, with its account
// and the hosts reached directly. It shows the stored values; nothing is written until
// Apply, and a stored password is never shown.
func (w *window) networkPage() {
	language := w.marketLanguage()
	d := &w.network
	stored := w.sess.values.Network
	if !d.loaded {
		d.load(stored)
	}
	modeLabel := func(mode string) string {
		switch mode {
		case "direct":
			return i18n.Shared(language, "desktop.settings.network.direct")
		case "custom":
			return i18n.Shared(language, "desktop.settings.network.custom")
		}
		return i18n.Shared(language, "desktop.settings.network.system")
	}
	typeLabel := func(kind string) string {
		if kind == "socks5" {
			return "SOCKS5"
		}
		return "HTTP"
	}
	row := func(name string, body func()) {
		ui.Row().FillWidth().Height(28).Items(ui.Center).Gap(12).Children(func() {
			ui.Row().WidthPercent(34).Shrink(1).MinWidth(0).Items(ui.Center).Children(func() {
				ui.Text(name).FontSize(12).Color(w.pal.text).Ellipsis()
			})
			body()
		})
	}
	w.pageScroll(pageNetwork, func() {
		w.card(i18n.Shared(language, "desktop.settings.network.proxy"), i18n.Shared(language, "desktop.settings.network.proxyHelp"), func() {
			ui.Column().FillWidth().Gap(8).Children(func() {
				row(i18n.Shared(language, "desktop.settings.network.mode"), func() {
					ui.Part("mode")
					ui.Select(&d.mode, networkModes, modeLabel).Width(selectWidth).Label(i18n.Shared(language, "desktop.settings.network.mode"))
				})
				if d.mode != "custom" {
					return
				}
				row(i18n.Shared(language, "desktop.settings.network.type"), func() {
					ui.Part("type")
					ui.Select(&d.proxyType, proxyTypes, typeLabel).Width(selectWidth).Label(i18n.Shared(language, "desktop.settings.network.type"))
				})
				row(i18n.Shared(language, "desktop.settings.network.host"), func() {
					ui.Part("host")
					// i18n-exempt: example: proxy hostname placeholder
					ui.TextField(&d.host, i18n.Shared(language, "desktop.settings.network.host"), "proxy.example.com").Grow(1).MinWidth(0)
				})
				row(i18n.Shared(language, "desktop.settings.network.port"), func() {
					ui.Part("port")
					ui.TextField(&d.port, i18n.Shared(language, "desktop.settings.network.port"), "8080").Width(100)
				})
				row(i18n.Shared(language, "desktop.settings.network.username"), func() {
					ui.Part("username")
					ui.TextField(&d.username, i18n.Shared(language, "desktop.settings.network.username"), "").Grow(1).MinWidth(0)
				})
				row(i18n.Shared(language, "desktop.settings.network.password"), func() {
					placeholder := ""
					if stored.HasPassword && !d.clearPassword {
						placeholder = i18n.Shared(language, "desktop.settings.network.passwordStored")
					}
					ui.Part("password")
					ui.TextField(&d.password, i18n.Shared(language, "desktop.settings.network.password"), placeholder).Secure().Grow(1).MinWidth(0)
					if stored.HasPassword && !d.clearPassword {
						ui.Part("clear-password")
						if ui.Button(i18n.Shared(language, "desktop.settings.network.clearPassword")).Ghost().Small().Clicked() {
							d.clearPassword = true
							d.password.SetText("")
						}
					}
				})
				ui.Column().FillWidth().Gap(4).Children(func() {
					ui.Text(i18n.Shared(language, "desktop.settings.network.exclusions")).FontSize(12).Color(w.pal.text)
					ui.Part("exclusions")
					// i18n-exempt: example: proxy bypass host list placeholder
					ui.TextField(&d.exclusions, i18n.Shared(language, "desktop.settings.network.exclusions"), "localhost, *.internal, 10.0.0.0/8").FillWidth()
					ui.Wrap(i18n.Shared(language, "desktop.settings.network.exclusionsHelp")).FontSize(12).Color(w.pal.muted)
				})
			})
		})
		if d.failure != "" {
			ui.Wrap(d.failure).FontSize(12).Color(w.pal.danger)
		}
		checking, outcome := d.check.state()
		checkable := d.mode == "custom" && w.ctrl.opts.CheckNetwork != nil
		if checkable && outcome != nil {
			text, succeeded := networkCheckText(language, *outcome)
			color := w.pal.danger
			if succeeded {
				color = w.pal.muted
			}
			ui.Wrap(text).FontSize(12).Color(color)
		}
		ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
			if checkable {
				label := i18n.Shared(language, "settings.network.testConnection")
				if checking {
					label = i18n.Shared(language, "settings.network.testing")
				}
				ui.Part("check")
				if ui.Button(label).Outline().Disabled(checking).Clicked() {
					w.checkNetwork()
				}
			}
			ui.Spacer()
			ui.Part("revert")
			if ui.Button(i18n.Shared(language, "desktop.settings.network.revert")).Outline().Clicked() {
				d.load(stored)
			}
			ui.Part("apply")
			if ui.Button(i18n.Shared(language, "desktop.settings.network.apply")).Primary().Clicked() {
				w.applyNetwork(language)
			}
		})
	})
}

// applyNetwork hands the draft to the settings owner, which saves it, stores or removes
// the password and applies the new policy; the draft is then shown as stored.
func (w *window) applyNetwork(language i18n.Language) {
	d := &w.network
	next, password, ok := d.settings(w.sess.values.Network)
	if !ok {
		d.failure = i18n.Shared(language, "desktop.settings.network.invalidPort")
		return
	}
	if password != nil {
		next.HasPassword = *password != ""
	}
	w.sess.values.Network = next
	if w.ctrl.opts.SetNetwork != nil {
		w.ctrl.opts.SetNetwork(next, password)
	}
	d.load(next)
}

// checkNetwork sends one request through the draft, unsaved, off the window thread. A draft
// without a server address or a valid port is answered at once, as Core would fall back to
// the system's proxies for it and the check would prove nothing about the server.
func (w *window) checkNetwork() {
	d := &w.network
	draft, password, ok := d.settings(w.sess.values.Network)
	run := d.check.begin()
	if !ok || draft.Host == "" || draft.Port == 0 {
		d.check.finish(run, NetworkCheck{Incomplete: true})
		return
	}
	check, inv := w.ctrl.opts.CheckNetwork, &w.inv
	d.check.track()
	go func() {
		defer d.check.untrack()
		ctx, cancel := context.WithTimeout(context.Background(), networkCheckTimeout)
		defer cancel()
		d.check.finish(run, check(ctx, draft, password))
		inv.Invalidate()
	}()
}

// networkCheckText says what a check found, and whether the server carried the request: any
// answer from 200 to 399 does, since a redirect also came through it. Exclusion entries Core
// ignored follow the result.
func networkCheckText(language i18n.Language, outcome NetworkCheck) (string, bool) {
	text, succeeded := networkCheckResult(language, outcome)
	if len(outcome.IgnoredExclusions) > 0 {
		text += " " + i18n.SharedFormat(language, "desktop.settings.network.ignoredExclusions",
			map[string]string{"entries": strings.Join(outcome.IgnoredExclusions, ", ")})
	}
	return text, succeeded
}

// networkCheckResult says what the request of a check found.
func networkCheckResult(language i18n.Language, outcome NetworkCheck) (string, bool) {
	switch {
	case outcome.Incomplete:
		return i18n.Shared(language, "settings.network.enterAddressAndPort"), false
	case outcome.Err != nil:
		return i18n.Shared(language, "settings.network.checkFailed") + " " + outcome.Err.Error(), false
	case outcome.Status >= 200 && outcome.Status < 400:
		milliseconds := strconv.FormatInt(outcome.Elapsed.Milliseconds(), 10)
		return i18n.SharedFormat(language, "settings.network.connectionSucceeded", map[string]string{"arg1": milliseconds}), true
	}
	return i18n.SharedFormat(language, "settings.network.proxyAnsweredWithHTTP", map[string]string{"arg1": strconv.Itoa(outcome.Status)}), false
}
