package quota

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"alma-herdr/core"
)

const (
	magpieAddress = "http://127.0.0.1:3425"
	magpieEvery   = 2 * time.Minute // it answers from what it has kept
	magpieLimit   = 10 * time.Second
	magpieRefresh = 40 * time.Second // it waits up to 30 s for its vendors
	magpieMost    = 4 << 20
)

// magpieClient talks to this computer only: past any proxy, and to no address that
// an answer names.
var magpieClient = &http.Client{
	Transport:     &http.Transport{Proxy: nil, IdleConnTimeout: 30 * time.Second},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

type magpieCard struct {
	Provider string         `json:"provider"`
	Icon     string         `json:"icon"`
	Name     string         `json:"name"`
	Alias    string         `json:"alias"`
	User     string         `json:"user"`
	Plan     string         `json:"plan"`
	Balance  string         `json:"balance"`
	AsOf     string         `json:"asOf"`
	Windows  []magpieWindow `json:"windows"`
}

type magpieWindow struct {
	Name      string  `json:"name"`
	Pool      string  `json:"pool"`
	Family    string  `json:"family"`
	Used      float64 `json:"used"`
	Display   string  `json:"display"`
	Text      string  `json:"text"`
	Unlimited bool    `json:"unlimited"`
	ResetsAt  string  `json:"resetsAt"`
}

// magpieSource reads the accounts of the Magpie gateway on this computer, where
// one runs.
func magpieSource(address string) source {
	return source{name: "magpie", every: magpieEvery, asks: core.QuotaRefresh, read: func(ctx context.Context, refresh bool) ([]account, bool) {
		cards, err := magpieCards(ctx, address, refresh)
		if err != nil {
			return nil, false
		}
		var out []account
		for _, c := range cards {
			if a, ok := c.account(); ok {
				out = append(out, a)
			}
		}
		return out, true
	}}
}

func magpieCards(ctx context.Context, address string, refresh bool) ([]magpieCard, error) {
	method, path, limit := http.MethodGet, "/v1/magpie/quotas/cards", magpieLimit
	if refresh {
		method, path, limit = http.MethodPost, "/v1/magpie/quotas/refresh", magpieRefresh
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, address+path, nil)
	if err != nil {
		return nil, err
	}
	res, err := magpieClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, errors.New("magpie: " + res.Status)
	}
	var said struct {
		// One card in a form of its own does not hide the others.
		Data []json.RawMessage `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, magpieMost)).Decode(&said); err != nil {
		return nil, err
	}
	if said.Data == nil {
		return nil, errors.New("magpie: no cards in the answer")
	}
	var cards []magpieCard
	for _, raw := range said.Data {
		var c magpieCard
		if json.Unmarshal(raw, &c) == nil {
			cards = append(cards, c)
		}
	}
	return cards, nil
}

func (c magpieCard) account() (account, bool) {
	for _, s := range []*string{&c.Provider, &c.Icon, &c.Name, &c.Alias, &c.User, &c.Plan, &c.Balance} {
		*s = strings.TrimSpace(*s)
	}
	if c.Name == "" {
		c.Name = c.Provider
	}
	if c.Provider == "" {
		c.Provider = c.Name
	}
	a := account{logins: said(c.Alias, c.User), QuotaAccount: core.QuotaAccount{
		Provider: c.Provider, Icon: c.Icon, Name: c.Name, Account: c.Alias,
		Plan: c.Plan, Balance: c.Balance, AsOf: parseTime(c.AsOf), Windows: magpieWindows(c.Windows),
	}}
	if a.Account == "" {
		a.Account = c.User
	}
	return a, c.Name != ""
}

// magpieWindows are the windows of a card. Models that share one allowance
// (Antigravity's "Gemini") each come with a window of their own beside that of the
// group, which stands for them.
func magpieWindows(list []magpieWindow) (out []core.QuotaWindow) {
	grouped := func(pool string) bool {
		return pool != "" && slices.ContainsFunc(list, func(w magpieWindow) bool { return w.Pool == pool && w.Family == "" })
	}
	for _, w := range list {
		shared := grouped(w.Pool)
		if w.Name = strings.TrimSpace(w.Name); w.Name == "" || shared && w.Family != "" {
			continue
		}
		win := core.QuotaWindow{Name: w.Name, Used: share(w.Used), Display: strings.TrimSpace(w.Display),
			Text: strings.TrimSpace(w.Text), Unlimited: w.Unlimited, ResetsAt: parseTime(w.ResetsAt)}
		if shared {
			win.Group = w.Pool
		}
		out = append(out, win)
	}
	return out
}
