package sessions

import (
	"cmp"
	"encoding/json"
	"maps"
	"math"
	"reflect"
	"slices"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
)

// MaxPriceTableBytes is the largest price table that is read.
const MaxPriceTableBytes = 32 << 20

// largeContext is the prompt above which the context_over_200k prices of models.dev apply.
const largeContext = 200_000

// directProviders make the models they list. Their price is taken before that of a reseller when a
// call names no provider.
var directProviders = []string{"anthropic", "openai", "google", "deepseek", "xai", "mistral", "moonshotai", "zhipuai", "minimax",
	"alibaba", "cohere", "perplexity", "groq", "fireworks-ai", "togetherai"}

// effortSuffixes are what some callers append to the name of a model.
var effortSuffixes = []string{"-xhigh", "-medium", "-minimal", "-high", "-low", "-max", "-none"}

// Rates are prices in US dollars per million tokens. Reasoning is part of the output unless it has a
// price of its own.
type Rates struct {
	Input      float64  `json:"input"`
	Output     float64  `json:"output"`
	CacheRead  *float64 `json:"cacheRead,omitempty"`
	CacheWrite *float64 `json:"cacheWrite,omitempty"`
	Reasoning  *float64 `json:"reasoning,omitempty"`
}

// ModelPrice is the prices of a model. Those of the last tier whose Above a prompt exceeds apply to it.
type ModelPrice struct {
	Rates
	Tiers []Tier `json:"tiers,omitempty"`
}

// Tier is the prices of prompts of more than Above tokens, cached ones included.
type Tier struct {
	Above uint64 `json:"above"`
	Rates
}

func (p *ModelPrice) ratesFor(prompt uint64) Rates {
	for _, tier := range slices.Backward(p.Tiers) {
		if prompt > tier.Above {
			return tier.Rates
		}
	}
	return p.Rates
}

// Cost is what a call would cost at API prices, in US dollars. Approximate says that a count had no
// price of its own: cache tokens then cost as much as input, and writes that last an hour as much as
// others.
type Cost struct {
	USD         float64 `json:"usd"`
	Approximate bool    `json:"approximate,omitempty"`
}

// Of is the cost of a call, and false when it reports no input or no output.
func (p *ModelPrice) Of(tokens Tokens) (Cost, bool) {
	if tokens.Input == nil || tokens.Output == nil {
		return Cost{}, false
	}
	input, output := *tokens.Input, *tokens.Output
	read, short, long := count(tokens.CacheRead), count(tokens.CacheWrite5m), count(tokens.CacheWrite1h)
	rates := p.ratesFor(input + read + short + long)
	var cost Cost
	cached := func(tokens uint64, rate *float64, exact bool) float64 {
		if tokens == 0 {
			return 0
		}
		cost.Approximate = cost.Approximate || rate == nil || !exact
		if rate == nil {
			rate = &rates.Input
		}
		return float64(tokens) * *rate
	}
	total := float64(input) * rates.Input
	if tokens.Reasoning != nil && rates.Reasoning != nil {
		reasoning := min(*tokens.Reasoning, output)
		total += float64(output-reasoning)*rates.Output + float64(reasoning)**rates.Reasoning
	} else {
		total += float64(output) * rates.Output
	}
	total += cached(read, rates.CacheRead, true)
	total += cached(short, rates.CacheWrite, true)
	total += cached(long, rates.CacheWrite, false)
	cost.USD = total / 1e6
	return cost, true
}

func count(tokens *uint64) uint64 {
	if tokens == nil {
		return 0
	}
	return *tokens
}

// PriceTable has the prices of models by provider, and those the user set, by agent and model.
type PriceTable struct {
	providers map[string]priceIndex
	// global has the price of a model for a call that names no provider. It is nil for a model that
	// providers sell at different prices, none of them its maker.
	global priceIndex
	custom map[string]map[string]Rates
	models int
}

// priceIndex finds a model by its full name, and by its normalized one with and without "." turned
// into "-".
type priceIndex struct{ full, bare, dashed map[string]*ModelPrice }

func (i priceIndex) find(model string) *ModelPrice {
	if price := i.full[model]; price != nil {
		return price
	}
	names := normalizedNames(model)
	for _, name := range names {
		if price := i.bare[name]; price != nil {
			return price
		}
	}
	for _, name := range names {
		if price := i.dashed[dashed(name)]; price != nil {
			return price
		}
	}
	return nil
}

func dashed(name string) string { return strings.ReplaceAll(name, ".", "-") }

// bareName leaves out the route in front of the name of a model, as in "openrouter/openai/gpt".
func bareName(model string) string {
	model = strings.TrimSpace(model)
	return strings.ToLower(model[strings.LastIndexByte(model, '/')+1:])
}

// normalizedNames are the names to look a model up by: the bare one, and that without "(variant)",
// ":tag" or a reasoning effort.
func normalizedNames(model string) []string {
	bare := bareName(model)
	names := []string{bare}
	for _, mark := range []string{"(", ":"} {
		if head, _, found := strings.Cut(bare, mark); found {
			names = append(names, head)
		}
	}
	for _, suffix := range effortSuffixes {
		if head, found := strings.CutSuffix(bare, suffix); found {
			names = append(names, head)
			break
		}
	}
	return slices.DeleteFunc(names, func(name string) bool { return name == "" })
}

// lenient is a part of the price table that is left out when it is not what it should be.
type lenient[T any] struct{ value *T }

func (l *lenient[T]) UnmarshalJSON(data []byte) error {
	var value *T
	if json.Unmarshal(data, &value) == nil {
		l.value = value
	}
	return nil
}

type listedRates struct {
	Input      lenient[float64] `json:"input"`
	Output     lenient[float64] `json:"output"`
	Reasoning  lenient[float64] `json:"reasoning"`
	CacheRead  lenient[float64] `json:"cache_read"`
	CacheWrite lenient[float64] `json:"cache_write"`
}

func (l listedRates) rates() (Rates, bool) {
	rate := func(listed lenient[float64]) *float64 {
		if listed.value == nil || *listed.value < 0 || math.IsInf(*listed.value, 0) {
			return nil
		}
		return listed.value
	}
	input, output := rate(l.Input), rate(l.Output)
	if input == nil || output == nil {
		return Rates{}, false
	}
	return Rates{*input, *output, rate(l.CacheRead), rate(l.CacheWrite), rate(l.Reasoning)}, true
}

type listedModel struct {
	Canonical lenient[string] `json:"canonical_model_id"`
	Cost      lenient[struct {
		listedRates
		Large lenient[listedRates] `json:"context_over_200k"`
		Tiers lenient[[]lenient[struct {
			listedRates
			Tier lenient[struct {
				Type lenient[string] `json:"type"`
				Size lenient[uint64] `json:"size"`
			}] `json:"tier"`
		}]] `json:"tiers"`
	}] `json:"cost"`
}

func (l listedModel) price() *ModelPrice {
	if l.Cost.value == nil {
		return nil
	}
	base, ok := l.Cost.value.rates()
	if !ok {
		return nil
	}
	price := &ModelPrice{Rates: base}
	add := func(above uint64, listed listedRates) {
		if rates, ok := listed.rates(); ok {
			price.Tiers = append(price.Tiers, Tier{above, rates})
		}
	}
	if large := l.Cost.value.Large.value; large != nil {
		add(largeContext, *large)
	}
	if tiers := l.Cost.value.Tiers.value; tiers != nil {
		for _, listed := range *tiers {
			if listed.value == nil || listed.value.Tier.value == nil {
				continue
			}
			tier := listed.value.Tier.value
			if tier.Type.value != nil && *tier.Type.value == "context" && tier.Size.value != nil {
				add(*tier.Size.value, listed.value.listedRates)
			}
		}
	}
	slices.SortStableFunc(price.Tiers, func(a, b Tier) int { return cmp.Compare(a.Above, b.Above) })
	price.Tiers = slices.CompactFunc(price.Tiers, func(a, b Tier) bool { return a.Above == b.Above })
	return price
}

// ReadPrices reads the api.json of models.dev. It leaves out what has no valid price.
func ReadPrices(data []byte) (*PriceTable, error) {
	if len(data) > MaxPriceTableBytes {
		return nil, failure(coreapi.CodeInvalidRequest, "The model price table is too large", "")
	}
	var providers map[string]lenient[struct {
		Models lenient[map[string]lenient[listedModel]] `json:"models"`
	}]
	if json.Unmarshal(data, &providers) != nil || providers == nil {
		return nil, failure(coreapi.CodeParseFailed, "The model price table is not valid JSON", "")
	}
	table := &PriceTable{providers: map[string]priceIndex{}}
	bare, dash := map[string][]offer{}, map[string][]offer{}
	for _, provider := range slices.Sorted(maps.Keys(providers)) {
		listed := providers[provider].value
		if listed == nil || listed.Models.value == nil {
			continue
		}
		index := priceIndex{map[string]*ModelPrice{}, map[string]*ModelPrice{}, map[string]*ModelPrice{}}
		models := *listed.Models.value
		for _, model := range slices.Sorted(maps.Keys(models)) {
			if models[model].value == nil {
				continue
			}
			price := models[model].value.price()
			if price == nil {
				continue
			}
			index.full[model] = price
			name := bareName(model)
			if name == "" {
				continue
			}
			if index.bare[name] == nil {
				index.bare[name] = price
			}
			if index.dashed[dashed(name)] == nil {
				index.dashed[dashed(name)] = price
			}
			offered := offer{price: price, routed: strings.Contains(model, "/")}
			offered.maker = slices.Contains(directProviders, provider) && !offered.routed
			names := []string{name}
			if canonical := models[model].value.Canonical.value; canonical != nil {
				if maker, _, found := strings.Cut(*canonical, "/"); found && strings.ToLower(maker) == provider {
					offered.maker = true
				}
				if other := bareName(*canonical); other != "" && other != name {
					names = append(names, other)
				}
			}
			for _, name := range names {
				bare[name] = append(bare[name], offered)
				dash[dashed(name)] = append(dash[dashed(name)], offered)
			}
		}
		if len(index.full) > 0 {
			table.providers[provider] = index
			table.models += len(index.full)
		}
	}
	table.global = priceIndex{bare: agreed(bare), dashed: agreed(dash)}
	return table, nil
}

// offer is the price of a model at one provider. routed says that its name there has a route.
type offer struct {
	price         *ModelPrice
	maker, routed bool
}

// agreed picks the price for each name: that of the maker, or else the one all providers have.
func agreed(offers map[string][]offer) map[string]*ModelPrice {
	prices := map[string]*ModelPrice{}
	for name, offers := range offers {
		var chosen *offer
		for at := range offers {
			// Among several makers one that lists the model by its plain name wins.
			if next := &offers[at]; next.maker && (chosen == nil || chosen.routed && !next.routed) {
				chosen = next
			}
		}
		if chosen == nil && !slices.ContainsFunc(offers[1:], func(other offer) bool { return !reflect.DeepEqual(other.price, offers[0].price) }) {
			chosen = &offers[0]
		}
		if chosen != nil {
			prices[name] = chosen.price
		}
	}
	return prices
}

// Models counts the prices of the table, those the user set not included.
func (t *PriceTable) Models() int { return t.models }

// WithCustom is the table with the prices the user set, by agent and model. t may be nil.
func (t *PriceTable) WithCustom(custom map[string]map[string]Rates) *PriceTable {
	if len(custom) == 0 {
		return t
	}
	table := PriceTable{}
	if t != nil {
		table = *t
	}
	table.custom = custom
	return &table
}

// find is the price of a model for the calls of an agent, or nil: the one the user set, that of the
// provider, or without a provider the table knows, as for a local proxy, the one of the model.
func (t *PriceTable) find(agent, provider, model string) *ModelPrice {
	if rates, ok := t.custom[agent][model]; ok {
		return &ModelPrice{Rates: rates}
	}
	if index, ok := t.providers[provider]; ok {
		return index.find(model)
	}
	return t.global.find(model)
}

// CostOf is what the call would cost, and false without a price or without its counts.
func (t *PriceTable) CostOf(entry CallEntry) (Cost, bool) {
	if t == nil {
		return Cost{}, false
	}
	price := t.find(entry.Agent, entry.Call.Provider, entry.Call.ModelName())
	if price == nil {
		return Cost{}, false
	}
	return price.Of(entry.Call.Tokens)
}
