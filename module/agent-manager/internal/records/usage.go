package records

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/sessions"
)

const (
	// limitsFile is in the cache directory: the agents report their limits again.
	limitsFile    = "rate-limits.json"
	maxLimitsFile = 1 << 20

	usageTimeout = 15 * time.Second

	maxPricedModels = 256
	maxPrice        = 100_000
	maxThresholds   = 4
	maxCurrencies   = 32
	maxUnitsPerUSD  = 10_000_000
	maxGateways     = 64
	maxModelAliases = 256
)

func now() int64 { return time.Now().UnixMilli() }

// rateSnapshot is the rate limits of an agent at one time.
type rateSnapshot struct {
	AtMs    int64               `json:"atMs"`
	Windows []agents.RateWindow `json:"windows"`
	Plan    string              `json:"plan,omitempty"`
}

func (s *rateSnapshot) valid() bool {
	return len(s.Windows) != 0 && len(s.Windows) <= maxWindows && len(s.Plan) <= maxLabel &&
		!slices.ContainsFunc(s.Windows, func(w agents.RateWindow) bool {
			return !validLabel(w.ID) || len(w.Label) > maxLabel || !(w.UsedPercent >= 0 && w.UsedPercent <= 100) || w.Alert != nil
		})
}

type savedLimits struct {
	Version int                     `json:"version"`
	Agents  map[string]rateSnapshot `json:"agents"`
}

func (r *Records) readLimits(cache string) map[string]rateSnapshot {
	limits := map[string]rateSnapshot{}
	data, err := readBounded(filepath.Join(cache, limitsFile), maxLimitsFile)
	if errors.Is(err, fs.ErrNotExist) {
		return limits
	}
	var saved savedLimits
	if err == nil {
		err = json.Unmarshal(data, &saved)
	}
	if err != nil || saved.Version != 1 {
		r.failed("agent_rate_limits", err)
		return limits
	}
	for key, snapshot := range saved.Agents {
		if _, _, ok := splitKey(key); ok && snapshot.valid() {
			limits[key] = snapshot
		}
	}
	return limits
}

func (r *Records) saveLimits(cache string) error {
	return save(cache, limitsFile, maxLimitsFile, savedLimits{1, r.limits})
}

// KeepRateLimits keeps the rate limits an agent reported while it ran.
func (r *Records) KeepRateLimits(plugin, agent string, windows []agents.RateWindow, plan string) {
	snapshot := rateSnapshot{now(), windows, plan}
	if snapshot.valid() {
		r.keepLimits(target{plugin, agent}.key(), snapshot)
	}
}

// keepLimits keeps a snapshot unless it has a later one.
func (r *Records) keepLimits(key string, snapshot rateSnapshot) {
	r.mu.Lock()
	defer r.mu.Unlock()
	at := r.place.Load()
	current, ok := r.limits[key]
	if at == nil || ok && (current.AtMs > snapshot.AtMs || reflect.DeepEqual(current, snapshot)) {
		return
	}
	r.limits[key] = snapshot
	r.reportFailure("agent_rate_limits", r.saveLimits(at.cache))
	if r.kept.directory != "" && r.kept.history.note(key, snapshot) {
		r.reportFailure("agent_rate_limits", r.kept.saveHistory())
	}
}

// latestLimits are the latest rate limits of the agents the user enabled, with the alerts on them.
func (r *Records) latestLimits() []agents.RateSnapshot {
	known := r.plugins.Agents()
	r.mu.Lock()
	defer r.mu.Unlock()
	latest := []agents.RateSnapshot{}
	for _, key := range slices.Sorted(maps.Keys(r.limits)) {
		of := known.Find(key)
		if of == nil || !of.MayRun && !of.MayReadSessions {
			continue
		}
		snapshot := r.limits[key]
		windows := slices.Clone(snapshot.Windows)
		for i := range windows {
			if thresholds := r.kept.settings.Alerts[key][windows[i].ID]; thresholds != nil {
				windows[i].Alert = alertOf(thresholds, windows[i].UsedPercent)
			}
		}
		latest = append(latest, agents.RateSnapshot{AtMs: snapshot.AtMs, Windows: windows, Plan: snapshot.Plan, PluginID: of.PluginID, AgentID: of.AgentID})
	}
	return latest
}

func alertOf(thresholds []int, used float64) *agents.RateAlert {
	alert := &agents.RateAlert{Thresholds: percentages(thresholds)}
	for _, threshold := range alert.Thresholds {
		if used >= float64(threshold) {
			alert.Reached = threshold
		}
	}
	return alert
}

func percentages(thresholds []int) []uint8 {
	percent := make([]uint8, len(thresholds))
	for at, threshold := range thresholds {
		percent[at] = uint8(threshold)
	}
	return percent
}

func validPrice(price sessions.Rates) bool {
	valid := func(rate *float64) bool { return rate == nil || *rate >= 0 && *rate <= maxPrice }
	return valid(&price.Input) && valid(&price.Output) && valid(price.CacheRead) && valid(price.CacheWrite) && valid(price.Reasoning)
}

// validGateway is for a provider as calls record it. The name of a gateway has no "/", as that is what
// separates the provider from the model.
func validGateway(provider string) bool {
	return validLabel(provider) && !strings.Contains(provider, "/")
}

func validCurrency(code string) bool {
	return len(code) == 3 && !strings.ContainsFunc(code, func(r rune) bool { return r < 'A' || r > 'Z' })
}

func validRate(perUSD float64) bool { return perUSD > 0 && perUSD <= maxUnitsPerUSD }

func validThresholds(thresholds []int) bool {
	return len(thresholds) != 0 && len(thresholds) <= maxThresholds && thresholds[0] >= 1 && thresholds[len(thresholds)-1] <= 100 &&
		slices.IsSorted(thresholds) && len(slices.Compact(slices.Clone(thresholds))) == len(thresholds)
}

func noDataDirectory() error {
	return agents.Refuse(coreapi.CodeInvalidRequest, "agentUsage.notConfigured", "No data directory is configured for usage settings.")
}

func notDeclared() error {
	return agents.Refuse(coreapi.CodeNotSupported, "agentUsage.notDeclared", "The agent plugin does not implement this usage feature.")
}

func invalidAnswer() error {
	return agents.Refuse(coreapi.CodeParseFailed, "agentUsage.invalidAnswer", "The agent plugin returned an invalid usage answer.")
}

func saveFailed() error {
	return agents.Refuse(coreapi.CodePermissionDenied, "agentUsage.saveFailed", "The usage settings could not be saved.")
}

// enabled is an agent the user lets run or lets Lithe read the sessions of.
func (r *Records) enabled(of target) (*agent, error) {
	known := r.plugins.Agents().Find(of.key())
	if known == nil {
		return nil, agents.Refuse(coreapi.CodeEntryNotFound, "agentUsage.unknownAgent", "No installed plugin declares this agent.")
	}
	if !known.MayRun && !known.MayReadSessions {
		return nil, agents.Refuse(coreapi.CodePermissionDenied, "agentUsage.notGranted", "The user has not enabled this agent.")
	}
	return known, nil
}

// supports is enabled for an agent whose plugin declares a usage feature.
func (r *Records) supports(of target, feature func(agents.UsageFeatures) bool) (*agent, error) {
	known, err := r.enabled(of)
	if err == nil && (known.Usage == nil || !feature(*known.Usage)) {
		err = notDeclared()
	}
	return known, err
}

// change saves the settings change makes and applies them.
func (r *Records) change(change func(next *settings) error) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.kept.directory == "" {
		return noDataDirectory()
	}
	next := r.kept.settings.clone()
	if err := change(&next); err != nil {
		return err
	}
	if err := save(r.kept.directory, settingsFile, maxSettingsFile, savedSettings{1, next}); err != nil {
		r.failed("agent_usage_file", err)
		return saveFailed()
	}
	r.kept.settings = next
	r.applyPrices()
	if at := r.place.Load(); at != nil {
		at.store.SetGateways(next.Gateways)
		at.store.SetModelAliases(next.ModelAliases)
	}
	return nil
}

func (r *Records) readSettings(context.Context, struct{}) (agents.UsageSettings, error) {
	known := r.plugins.Agents()
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.kept.directory == "" {
		return agents.UsageSettings{}, noDataDirectory()
	}
	set := &r.kept.settings
	answer := agents.UsageSettings{
		Currency:      set.Currency,
		ExchangeRates: set.rates(),
		Gateways:      append([]string{}, set.Gateways...),
		Catalog:       r.listed.OfficialModels(),
		Agents:        []agents.AgentUsageSettings{},
	}
	if len(set.ModelAliases) > 0 {
		answer.ModelAliases = make([]agents.ModelAlias, 0, len(set.ModelAliases))
		for _, from := range slices.Sorted(maps.Keys(set.ModelAliases)) {
			answer.ModelAliases = append(answer.ModelAliases, agents.ModelAlias{Requested: from, Model: set.ModelAliases[from]})
		}
	}
	keys := slices.AppendSeq(slices.Collect(maps.Keys(set.Prices)), maps.Keys(set.Alerts))
	slices.Sort(keys)
	for _, key := range slices.Compact(keys) {
		of := known.Find(key)
		if of == nil {
			continue
		}
		entry := agents.AgentUsageSettings{PluginID: of.PluginID, AgentID: of.AgentID, Prices: []agents.ModelPrice{}, Alerts: []agents.WindowAlert{}}
		for _, model := range slices.Sorted(maps.Keys(set.Prices[key])) {
			entry.Prices = append(entry.Prices, agents.ModelPrice{Model: model, Price: set.Prices[key][model]})
		}
		for _, window := range slices.Sorted(maps.Keys(set.Alerts[key])) {
			entry.Alerts = append(entry.Alerts, agents.WindowAlert{Window: window, Thresholds: percentages(set.Alerts[key][window])})
		}
		answer.Agents = append(answer.Agents, entry)
	}
	return answer, nil
}

func (s *settings) rates() []agents.ExchangeRate {
	rates := []agents.ExchangeRate{}
	for _, code := range slices.Sorted(maps.Keys(s.ExchangeRates)) {
		rate := s.ExchangeRates[code]
		rates = append(rates, agents.ExchangeRate{Currency: code, PerUSD: rate.PerUSD, AtMs: rate.AtMs, PluginID: rate.PluginID, AgentID: rate.AgentID})
	}
	return rates
}

type priceRequest struct {
	target
	Model string
	// Price is nil to remove the one the user set.
	Price *sessions.Rates
}

func (r *Records) setPrice(_ context.Context, request priceRequest) (nothing, error) {
	known, err := r.supports(request.target, func(f agents.UsageFeatures) bool { return f.CustomPrices })
	if err != nil {
		return nothing{}, err
	}
	invalid := agents.Refuse(coreapi.CodeInvalidRequest, "agentUsage.invalidPrice",
		"Name a model and give prices from 0 to 100000 US dollars per million tokens, for at most 256 models per agent.")
	if !validLabel(request.Model) || request.Price != nil && !validPrice(*request.Price) {
		return nothing{}, invalid
	}
	return nothing{}, r.change(func(next *settings) error {
		next.Prices = changed(next.Prices, known.Key, request.Model, request.Price)
		if len(next.Prices[known.Key]) > maxPricedModels {
			return invalid
		}
		return nil
	})
}

type alertRequest struct {
	target
	Window string
	// Thresholds are empty to remove the alert.
	Thresholds []int
}

func (r *Records) setAlert(_ context.Context, request alertRequest) (nothing, error) {
	known, err := r.supports(request.target, func(f agents.UsageFeatures) bool { return f.RateLimitAlerts })
	if err != nil {
		return nothing{}, err
	}
	invalid := agents.Refuse(coreapi.CodeInvalidRequest, "agentUsage.invalidAlert",
		"Name a window and give at most four thresholds from 1 to 100 percent, for at most eight windows per agent.")
	slices.Sort(request.Thresholds)
	thresholds := slices.Compact(request.Thresholds)
	kept := &thresholds
	if len(thresholds) == 0 {
		kept = nil
	}
	if !validLabel(request.Window) || kept != nil && !validThresholds(thresholds) {
		return nothing{}, invalid
	}
	return nothing{}, r.change(func(next *settings) error {
		next.Alerts = changed(next.Alerts, known.Key, request.Window, kept)
		if len(next.Alerts[known.Key]) > maxWindows {
			return invalid
		}
		return nil
	})
}

func (r *Records) setCurrency(_ context.Context, request struct{ Currency string }) (nothing, error) {
	currency := request.Currency
	if currency == "USD" {
		currency = ""
	}
	if currency != "" && !validCurrency(currency) {
		return nothing{}, agents.Refuse(coreapi.CodeInvalidRequest, "agentUsage.invalidCurrency", "A currency is an ISO 4217 code of three uppercase letters.")
	}
	return nothing{}, r.change(func(next *settings) error {
		if _, ok := next.ExchangeRates[currency]; !ok && currency != "" {
			return agents.Refuse(coreapi.CodeEntryNotFound, "agentUsage.noExchangeRate", "No agent plugin has reported an exchange rate for this currency.")
		}
		next.Currency = currency
		return nil
	})
}

type gatewayRequest struct {
	Provider string
	Gateway  bool
}

func (r *Records) setGateway(_ context.Context, request gatewayRequest) (nothing, error) {
	invalid := agents.Refuse(coreapi.CodeInvalidRequest, "agentUsage.invalidGateway", "Name a provider without a slash, for at most 64 gateways.")
	if !validGateway(request.Provider) {
		return nothing{}, invalid
	}
	return nothing{}, r.change(func(next *settings) error {
		at, marked := slices.BinarySearch(next.Gateways, request.Provider)
		switch {
		case marked && !request.Gateway:
			next.Gateways = slices.Delete(next.Gateways, at, at+1)
		case !marked && request.Gateway:
			next.Gateways = slices.Insert(next.Gateways, at, request.Provider)
		}
		if len(next.Gateways) > maxGateways {
			return invalid
		}
		return nil
	})
}

type modelAliasRequest struct {
	Requested string
	// Model is empty to remove the mapping.
	Model string
}

func (r *Records) setModelAlias(_ context.Context, request modelAliasRequest) (nothing, error) {
	invalid := agents.Refuse(coreapi.CodeInvalidRequest, "agentUsage.invalidModelAlias",
		"Name a requested model and a different target model ID, for at most 256 model mappings.")
	from := strings.TrimSpace(request.Requested)
	to := strings.TrimSpace(request.Model)
	if !validLabel(from) || (to != "" && (!validLabel(to) || strings.EqualFold(from, to))) {
		return nothing{}, invalid
	}
	return nothing{}, r.change(func(next *settings) error {
		if to == "" {
			if next.ModelAliases != nil {
				delete(next.ModelAliases, from)
				if len(next.ModelAliases) == 0 {
					next.ModelAliases = nil
				}
			}
			return nil
		}
		if next.ModelAliases == nil {
			next.ModelAliases = map[string]string{}
		}
		next.ModelAliases[from] = to
		if len(next.ModelAliases) > maxModelAliases {
			return invalid
		}
		return nil
	})
}

// askUsage calls a usage function of the plugin.
func (r *Records) askUsage(ctx context.Context, known *agent, function string, params map[string]any) (json.RawMessage, error) {
	if function == "" {
		return nil, notDeclared()
	}
	params["agentID"] = known.AgentID
	answer, err := r.ask(ctx, known, function, params, usageTimeout)
	switch {
	case ctx.Err() != nil:
		return nil, ctx.Err()
	case isUnavailable(err):
		return nil, agents.Refuse(coreapi.CodeInvalidRequest, "agentUsage.backendUnavailable", "The agent plugin's backend is not running.")
	case err != nil:
		return nil, agents.Refuse(coreapi.CodeProcessFailed, "agentUsage.pluginFailed", "The agent plugin could not answer the usage request.")
	}
	return answer, nil
}

type refreshedLimits struct {
	RateLimits agents.RateSnapshot `json:"rateLimits"`
}

func (r *Records) refreshRateLimits(ctx context.Context, request target) (refreshedLimits, error) {
	known, err := r.enabled(request)
	if err != nil {
		return refreshedLimits{}, err
	}
	data, err := r.askUsage(ctx, known, known.Declared.Usage.RateLimits, map[string]any{})
	if err != nil {
		return refreshedLimits{}, err
	}
	var answer struct {
		Windows []agents.RateWindow
		Plan    string
	}
	if decode(data, &answer) != nil {
		return refreshedLimits{}, invalidAnswer()
	}
	snapshot := rateSnapshot{now(), answer.Windows, answer.Plan}
	if !snapshot.valid() {
		return refreshedLimits{}, invalidAnswer()
	}
	r.keepLimits(known.Key, snapshot)
	for _, latest := range r.latestLimits() {
		if latest.PluginID == known.PluginID && latest.AgentID == known.AgentID {
			return refreshedLimits{latest}, nil
		}
	}
	return refreshedLimits{}, nil
}

type ratesRequest struct {
	target
	Currencies []string
}

type refreshedRates struct {
	ExchangeRates []agents.ExchangeRate `json:"exchangeRates"`
}

func (r *Records) refreshExchangeRates(ctx context.Context, request ratesRequest) (refreshedRates, error) {
	currencies := slices.Compact(slices.Sorted(slices.Values(request.Currencies)))
	if len(currencies) == 0 || len(currencies) > maxCurrencies ||
		slices.ContainsFunc(currencies, func(code string) bool { return code == "USD" || !validCurrency(code) }) {
		return refreshedRates{}, agents.Refuse(coreapi.CodeInvalidRequest, "agentUsage.invalidCurrency", "Name one to 32 ISO 4217 currencies other than USD.")
	}
	known, err := r.enabled(request.target)
	if err != nil {
		return refreshedRates{}, err
	}
	data, err := r.askUsage(ctx, known, known.Declared.Usage.ExchangeRates, map[string]any{"base": "USD", "currencies": currencies})
	if err != nil {
		return refreshedRates{}, err
	}
	var answer struct{ Rates map[string]float64 }
	if decode(data, &answer) != nil || answer.Rates == nil {
		return refreshedRates{}, invalidAnswer()
	}
	for code, rate := range answer.Rates {
		if !slices.Contains(currencies, code) || !validRate(rate) {
			return refreshedRates{}, invalidAnswer()
		}
	}
	var refreshed refreshedRates
	err = r.change(func(next *settings) error {
		if next.ExchangeRates == nil {
			next.ExchangeRates = map[string]exchangeRate{}
		}
		for code, rate := range answer.Rates {
			next.ExchangeRates[code] = exchangeRate{rate, now(), known.PluginID, known.AgentID}
		}
		refreshed.ExchangeRates = next.rates()
		return nil
	})
	return refreshed, err
}

type historyRequest struct {
	target
	SinceMs, UntilMs *int64
}

type rateHistories struct {
	Windows []agents.RateHistory `json:"windows"`
}

func (r *Records) rateLimitHistory(_ context.Context, request historyRequest) (rateHistories, error) {
	answer := rateHistories{[]agents.RateHistory{}}
	if request.SinceMs != nil && request.UntilMs != nil && *request.SinceMs >= *request.UntilMs {
		return answer, agents.Refuse(coreapi.CodeInvalidRequest, "agentUsage.invalidRange", "The range ends before it starts.")
	}
	known, err := r.enabled(request.target)
	if err != nil {
		return answer, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.kept.directory == "" {
		return answer, noDataDirectory()
	}
	windows := r.kept.history[known.Key]
	for _, id := range slices.Sorted(maps.Keys(windows)) {
		history := agents.RateHistory{Window: id, Label: windows[id].Label, WindowMinutes: windows[id].WindowMinutes, Points: []agents.RatePoint{}}
		for _, point := range windows[id].Points {
			if (request.SinceMs == nil || point.AtMs >= *request.SinceMs) && (request.UntilMs == nil || point.AtMs < *request.UntilMs) {
				history.Points = append(history.Points, point)
			}
		}
		answer.Windows = append(answer.Windows, history)
	}
	return answer, nil
}
