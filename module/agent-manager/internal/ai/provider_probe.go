package ai

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"
)

// Checks of a provider the user sets up in the provider list: which protocols its address
// speaks, which models it lists, whether one model answers, and where its icon is.
//
// An outcome holds a category, the HTTP status and the server's own error code. The server's
// text stays out of it, because an error message can quote the key.

const (
	probeTimeout = 20 * time.Second
	// listAnswerLimit is large because relays may describe every model at length.
	listAnswerLimit = 8 << 20
	testAnswerLimit = 64 << 10
	// testOutputTokens is enough for the minimum of every protocol and costs next to nothing.
	testOutputTokens = 16
	testPrompt       = "Reply with OK."

	maxListPages     = 10
	maxListedModels  = 4096
	maxModelText     = 256
	maxPageToken     = 1024
	maxErrorCode     = 64
	maxContextWindow = 1_000_000_000

	iconTimeout = 10 * time.Second
	iconLimit   = 256 << 10
)

// probeOrder is every protocol in the order detection shows them.
var probeOrder = []string{protocolResponses, protocolChat, protocolAnthropic, protocolGemini}

// ProbeOutcome is what came of one exchange. Category is "ok" or why it failed.
type ProbeOutcome struct {
	Category    string
	Status      int
	Code        string
	DurationMs  int64
	ServedModel string
}

// ProbedProviderModel is one model a provider lists.
type ProbedProviderModel struct {
	ID            string
	Name          string
	CanonicalID   string
	ContextWindow uint64
}

// ProviderModels is the outcome of listing a provider's models and the models it listed.
type ProviderModels struct {
	Result ProbeOutcome
	Models []ProbedProviderModel
}

// DetectEndpoint is the address of one protocol where it differs from the provider's.
type DetectEndpoint struct {
	Protocol string
	BaseURL  string
}

// ProtocolDetectionRow is the outcome of one protocol. NeedsModel means it was not checked,
// because only a request to a model tells it from another protocol.
type ProtocolDetectionRow struct {
	Protocol   string
	BaseURL    string
	Result     ProbeOutcome
	NeedsModel bool
}

// probe is one request to a provider, still without its key.
type probe struct {
	protocol string
	method   string
	url      string
	body     json.RawMessage
	limit    int64
}

// probeBase is the address of a provider's API. A path of the protocol the user pasted with it
// is removed.
func probeBase(raw string) (*url.URL, error) {
	u, err := parseEndpoint(raw)
	if err != nil {
		return nil, err
	}
	path := u.EscapedPath()
	for _, suffix := range []string{"/chat/completions", "/responses", "/messages", "/models"} {
		if shorter, found := strings.CutSuffix(path, suffix); found {
			path = shorter
			break
		}
	}
	if i := strings.LastIndex(path, ":generateContent"); i >= 0 {
		if slash := strings.LastIndexByte(path[:i], '/'); slash >= 0 {
			path = strings.TrimSuffix(path[:slash], "/models")
		}
	}
	return withPath(u, strings.TrimRight(path, "/"))
}

// listProbe asks for the models a provider serves; pageToken is empty for the first page.
func listProbe(protocol string, base *url.URL, pageToken string) (probe, error) {
	path, size, next := base.EscapedPath(), "", ""
	switch protocol {
	case protocolResponses, protocolChat:
	case protocolAnthropic:
		size, next = "limit", "after_id"
		if !strings.HasSuffix(path, "/v1") {
			path += "/v1"
		}
	case protocolGemini:
		size, next = "pageSize", "pageToken"
	default:
		return probe{}, refusedProbeProtocol
	}
	target, err := withPath(base, path+"/models")
	if err != nil {
		return probe{}, err
	}
	if size != "" {
		target.RawQuery = size + "=1000"
		if pageToken != "" {
			target.RawQuery += "&" + next + "=" + url.QueryEscape(pageToken)
		}
	}
	return probe{protocol: protocol, method: http.MethodGet, url: target.String(), limit: listAnswerLimit}, nil
}

// testProbe sends model the smallest request its protocol takes.
func testProbe(protocol string, base *url.URL, model string) (probe, error) {
	if !validModelID(model) {
		return probe{}, refusedModel
	}
	message := []map[string]string{{"role": "user", "content": testPrompt}}
	body := map[string]any{"model": model}
	target, err := base, error(nil)
	switch protocol {
	case protocolResponses:
		body["input"], body["max_output_tokens"], body["store"] = testPrompt, testOutputTokens, false
	case protocolChat:
		// Older gateways know only this field, not max_completion_tokens.
		body["messages"], body["max_tokens"] = message, testOutputTokens
	case protocolAnthropic:
		body["messages"], body["max_tokens"] = message, testOutputTokens
	case protocolGemini:
		body = map[string]any{
			"contents":         []any{map[string]any{"role": "user", "parts": []any{map[string]string{"text": testPrompt}}}},
			"generationConfig": map[string]int{"maxOutputTokens": testOutputTokens},
		}
		// Escaped as one segment, so that a slash in the ID cannot name another resource.
		target, err = withPath(base, base.EscapedPath()+"/models/"+url.QueryEscape(model)+":generateContent")
	default:
		return probe{}, refusedProbeProtocol
	}
	if protocol != protocolGemini {
		target, err = requestURL(base, protocol)
	}
	if err != nil {
		return probe{}, err
	}
	data, err := json.Marshal(body)
	return probe{protocol: protocol, method: http.MethodPost, url: target.String(), body: data, limit: testAnswerLimit}, err
}

// validModelID reports whether id can name a model in a request.
func validModelID(id string) bool {
	return id != "" && len(id) <= maxModelText &&
		!strings.ContainsFunc(id, func(c rune) bool { return unicode.IsControl(c) || unicode.IsSpace(c) })
}

// send sends the probe with key. The outcome of a 2xx answer that is JSON is "ok", and body is
// that answer; whether it is an answer of the protocol is for the caller to check. The error
// is only set when ctx was cancelled.
func (p probe) send(ctx context.Context, key string, skipTLSVerify bool) (body any, outcome ProbeOutcome, err error) {
	if strings.TrimSpace(key) == "" {
		return nil, ProbeOutcome{Category: "noKey"}, nil
	}
	probeCtx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(probeCtx, p.method, p.url, bytes.NewReader(p.body))
	if err != nil {
		return nil, ProbeOutcome{}, refusedEndpoint
	}
	request.Header.Set("Accept", "application/json")
	if len(p.body) > 0 {
		request.Header.Set("Content-Type", "application/json")
	}
	switch p.protocol {
	case protocolAnthropic:
		request.Header.Set("x-api-key", key)
		request.Header.Set("anthropic-version", anthropicAPIVersion)
	case protocolGemini:
		request.Header.Set("x-goog-api-key", key)
	default:
		request.Header.Set("Authorization", "Bearer "+key)
	}

	started := time.Now()
	response, err := providerHTTPClient(skipTLSVerify).Do(request)
	var data []byte
	if err == nil {
		defer response.Body.Close()
		data, err = io.ReadAll(io.LimitReader(response.Body, p.limit+1))
	}
	outcome.DurationMs = time.Since(started).Milliseconds()
	if err != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			return nil, ProbeOutcome{}, ctx.Err()
		}
		outcome.Category = classifyTransportError(probeCtx, err)
		return nil, outcome, nil
	}
	outcome.Status = response.StatusCode
	decoded := json.Unmarshal(data, &body) == nil
	switch {
	case int64(len(data)) > p.limit:
		outcome.Category = "responseTooLarge"
	case response.StatusCode < 200 || response.StatusCode > 299:
		outcome.Category = statusCategory(response.StatusCode)
		if response.StatusCode >= 400 {
			outcome.Code = errorCode(body)
		}
	case !decoded:
		outcome.Category = "invalidResponse"
	default:
		outcome.Category = "ok"
	}
	return body, outcome, nil
}

func statusCategory(status int) string {
	switch {
	case status >= 300 && status < 400:
		return "redirected"
	case status == http.StatusUnauthorized, status == http.StatusForbidden:
		return "unauthorized"
	case status == http.StatusNotFound:
		return "notFound"
	case status == http.StatusTooManyRequests:
		return "rateLimited"
	case status >= 400 && status < 500:
		return "requestRejected"
	}
	return "serverError"
}

// errorCode is the server's own error code: a short name, never its message.
func errorCode(body any) string {
	for _, field := range []string{"code", "type", "status"} {
		code := text(at(body, "error", field))
		if code != "" && len(code) <= maxErrorCode && !strings.ContainsFunc(code, func(c rune) bool {
			return !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.')
		}) {
			return code
		}
	}
	return ""
}

// listedModels are the models of one list answer and the token of the next page. It reports
// false when the answer is not the list of the protocol.
func listedModels(protocol string, body any) (models []ProbedProviderModel, next string, ok bool) {
	field := "data"
	switch protocol {
	case protocolAnthropic:
		// Gateways for the OpenAI protocols answer the same request with a bare "data" array.
		// Only Anthropic says whether there are more pages and gives every entry a type.
		more, paged := at(body, "has_more").(bool)
		if !paged {
			return nil, "", false
		}
		if more {
			next = shortText(at(body, "last_id"), maxPageToken)
		}
	case protocolGemini:
		field, next = "models", shortText(at(body, "nextPageToken"), maxPageToken)
	}
	items, ok := at(body, field).([]any)
	if !ok {
		return nil, "", false
	}
	if protocol == protocolAnthropic && len(items) > 0 {
		items = slices.DeleteFunc(items, func(item any) bool { return at(item, "type") != "model" })
		if len(items) == 0 {
			return nil, "", false
		}
	}
	seen := map[string]bool{}
	for _, item := range items {
		var model ProbedProviderModel
		if protocol == protocolGemini {
			if methods, given := at(item, "supportedGenerationMethods").([]any); given && !slices.Contains(methods, any("generateContent")) {
				continue
			}
			model = ProbedProviderModel{
				ID:            strings.TrimPrefix(shortText(at(item, "name"), maxModelText), "models/"),
				Name:          shortText(at(item, "displayName"), maxModelText),
				ContextWindow: contextWindow(item, "inputTokenLimit"),
			}
		} else {
			model = ProbedProviderModel{
				ID:            shortText(at(item, "id"), maxModelText),
				Name:          shortText(at(item, "display_name"), maxModelText),
				CanonicalID:   shortText(at(item, "canonical_slug"), maxModelText),
				ContextWindow: contextWindow(item, "context_window", "context_length", "max_input_tokens"),
			}
			if model.Name == "" {
				model.Name = shortText(at(item, "name"), maxModelText)
			}
			if model.CanonicalID == "" {
				model.CanonicalID = shortText(at(item, "canonical_model_id"), maxModelText)
			}
			if model.Name == model.ID {
				model.Name = ""
			}
		}
		if !validModelID(model.ID) || seen[model.ID] {
			continue
		}
		seen[model.ID] = true
		if models = append(models, model); len(models) == maxListedModels {
			break
		}
	}
	return models, next, true
}

// shortText is a text of the server that fits on one line and in limit bytes, trimmed, or "".
func shortText(value any, limit int) string {
	s := strings.TrimSpace(text(value))
	if len(s) > limit || strings.ContainsFunc(s, unicode.IsControl) {
		return ""
	}
	return s
}

// contextWindow is the first of fields that holds a plausible number of tokens, or 0.
func contextWindow(item any, fields ...string) uint64 {
	for _, field := range fields {
		if n, ok := at(item, field).(float64); ok && n >= 1 && n <= maxContextWindow && n == float64(uint64(n)) {
			return uint64(n)
		}
	}
	return 0
}

// answersTest reports whether body is a completion of the protocol, even one cut short.
func answersTest(protocol string, body any) bool {
	field := map[string]string{
		protocolResponses: "output", protocolChat: "choices", protocolAnthropic: "content", protocolGemini: "candidates",
	}[protocol]
	_, ok := at(body, field).([]any)
	return ok
}

// FetchProviderModels lists the models a provider serves, over several pages where the protocol
// has them.
func FetchProviderModels(ctx context.Context, protocol, baseURL, key string, skipTLSVerify bool) (ProviderModels, error) {
	base, err := probeBase(baseURL)
	if err != nil {
		return ProviderModels{}, err
	}
	var all ProviderModels
	seen := map[string]bool{}
	pageToken := ""
	for range maxListPages {
		request, err := listProbe(protocol, base, pageToken)
		if err != nil {
			return ProviderModels{}, err
		}
		body, outcome, err := request.send(ctx, key, skipTLSVerify)
		if err != nil {
			return ProviderModels{}, err
		}
		var models []ProbedProviderModel
		next := ""
		if outcome.Category == "ok" {
			listed := false
			if models, next, listed = listedModels(protocol, body); !listed {
				outcome.Category = "invalidResponse"
			}
		}
		all.Result = outcome
		if outcome.Category != "ok" {
			return ProviderModels{Result: outcome}, nil
		}
		for _, model := range models {
			if !seen[model.ID] {
				seen[model.ID] = true
				all.Models = append(all.Models, model)
			}
		}
		if next == "" || next == pageToken {
			break
		}
		pageToken = next
	}
	return all, nil
}

// TestProviderModel checks that one model of a provider answers.
func TestProviderModel(ctx context.Context, protocol, baseURL, model, key string, skipTLSVerify bool) (ProbeOutcome, error) {
	base, err := probeBase(baseURL)
	if err != nil {
		return ProbeOutcome{}, err
	}
	request, err := testProbe(protocol, base, model)
	if err != nil {
		return ProbeOutcome{}, err
	}
	return request.test(ctx, key, skipTLSVerify)
}

func (p probe) test(ctx context.Context, key string, skipTLSVerify bool) (ProbeOutcome, error) {
	body, outcome, err := p.send(ctx, key, skipTLSVerify)
	if outcome.Category == "ok" {
		if !answersTest(p.protocol, body) {
			outcome.Category = "invalidResponse"
		} else {
			outcome.ServedModel = servedModelFromBody(p.protocol, body)
		}
	}
	return outcome, err
}

// servedModelFromBody extracts the actual model identifier reported by an upstream completion or
// streaming event payload.
func servedModelFromBody(protocol string, body any) string {
	switch protocol {
	case protocolGemini:
		return shortText(at(body, "modelVersion"), maxModelText)
	case protocolAnthropic:
		if m := shortText(at(body, "model"), maxModelText); m != "" {
			return m
		}
		return shortText(at(body, "message", "model"), maxModelText)
	default:
		if m := shortText(at(body, "model"), maxModelText); m != "" {
			return m
		}
		return shortText(at(body, "response", "model"), maxModelText)
	}
}

// ProbeServedModel sends a minimal request to learn which actual model serves model at baseURL.
// It tries the standard non-streaming test probe first and falls back to a streaming probe (closing
// as soon as the first event names the model) for gateways that require stream=true.
func ProbeServedModel(ctx context.Context, protocol, baseURL, model, key string, skipTLSVerify bool) (ProbeOutcome, error) {
	outcome, err := TestProviderModel(ctx, protocol, baseURL, model, key, skipTLSVerify)
	if err != nil || (outcome.Category == "ok" && outcome.ServedModel != "") {
		return outcome, err
	}
	if protocol != protocolResponses && protocol != protocolChat && protocol != protocolAnthropic {
		return outcome, nil
	}
	if outcome.Category == "noKey" || outcome.Category == "unauthorized" || outcome.Category == "notFound" || outcome.Category == "tlsFailed" {
		return outcome, nil
	}
	streamOutcome, streamErr := probeServedModelStream(ctx, protocol, baseURL, model, key, skipTLSVerify)
	if streamErr != nil {
		return ProbeOutcome{}, streamErr
	}
	if streamOutcome.Category == "ok" && streamOutcome.ServedModel != "" {
		return streamOutcome, nil
	}
	return outcome, nil
}

func probeServedModelStream(ctx context.Context, protocol, baseURL, model, key string, skipTLSVerify bool) (ProbeOutcome, error) {
	if strings.TrimSpace(key) == "" {
		return ProbeOutcome{Category: "noKey"}, nil
	}
	base, err := probeBase(baseURL)
	if err != nil {
		return ProbeOutcome{}, err
	}
	p, err := testProbe(protocol, base, model)
	if err != nil {
		return ProbeOutcome{}, err
	}
	var payload map[string]any
	if err := json.Unmarshal(p.body, &payload); err != nil {
		return ProbeOutcome{}, err
	}
	payload["stream"] = true
	data, err := json.Marshal(payload)
	if err != nil {
		return ProbeOutcome{}, err
	}
	probeCtx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(probeCtx, p.method, p.url, bytes.NewReader(data))
	if err != nil {
		return ProbeOutcome{}, refusedEndpoint
	}
	request.Header.Set("Accept", "text/event-stream, application/json")
	request.Header.Set("Content-Type", "application/json")
	switch protocol {
	case protocolAnthropic:
		request.Header.Set("x-api-key", key)
		request.Header.Set("anthropic-version", anthropicAPIVersion)
	default:
		request.Header.Set("Authorization", "Bearer "+key)
	}
	started := time.Now()
	response, err := providerHTTPClient(skipTLSVerify).Do(request)
	if err != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			return ProbeOutcome{}, ctx.Err()
		}
		return ProbeOutcome{Category: classifyTransportError(probeCtx, err), DurationMs: time.Since(started).Milliseconds()}, nil
	}
	defer response.Body.Close()
	outcome := ProbeOutcome{Status: response.StatusCode, DurationMs: time.Since(started).Milliseconds()}
	if response.StatusCode < 200 || response.StatusCode > 299 {
		outcome.Category = statusCategory(response.StatusCode)
		if bodyBytes, err := io.ReadAll(io.LimitReader(response.Body, testAnswerLimit)); err == nil {
			var decoded any
			if json.Unmarshal(bodyBytes, &decoded) == nil {
				outcome.Code = errorCode(decoded)
			}
		}
		return outcome, nil
	}
	// Read either JSON or SSE lines, stopping as soon as an event names the served model.
	scanner := bufio.NewScanner(io.LimitReader(response.Body, testAnswerLimit))
	scanner.Buffer(make([]byte, 0, 4096), testAnswerLimit)
	var rawJSON bytes.Buffer
	isSSE := strings.Contains(strings.ToLower(response.Header.Get("Content-Type")), "text/event-stream")
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		if payloadStr, ok := strings.CutPrefix(line, "data:"); ok {
			isSSE = true
			payloadStr = strings.TrimSpace(payloadStr)
			if payloadStr == "" || payloadStr == "[DONE]" {
				continue
			}
			var decoded any
			if json.Unmarshal([]byte(payloadStr), &decoded) == nil {
				if served := servedModelFromBody(protocol, decoded); served != "" {
					outcome.Category = "ok"
					outcome.ServedModel = served
					outcome.DurationMs = time.Since(started).Milliseconds()
					return outcome, nil
				}
			}
			continue
		}
		if !isSSE {
			rawJSON.WriteString(line)
		}
	}
	if !isSSE && rawJSON.Len() > 0 {
		var decoded any
		if json.Unmarshal(rawJSON.Bytes(), &decoded) == nil {
			if served := servedModelFromBody(protocol, decoded); served != "" {
				outcome.Category = "ok"
				outcome.ServedModel = served
				outcome.DurationMs = time.Since(started).Milliseconds()
				return outcome, nil
			}
		}
	}
	outcome.Category = "invalidResponse"
	return outcome, nil
}

// DetectProtocols checks every protocol at baseURL, or at the address endpoints gives it, with
// the key keyForProtocol returns. With a model each protocol tests it. Without one each lists
// models, which cannot tell the two OpenAI protocols apart: Responses then needs a model.
func DetectProtocols(
	ctx context.Context,
	baseURL string,
	endpoints []DetectEndpoint,
	model string,
	keyForProtocol func(protocol string) string,
	skipTLSVerify bool,
) ([]ProtocolDetectionRow, error) {
	model = strings.TrimSpace(model)
	// Every address is checked before the first request leaves.
	var rows []ProtocolDetectionRow
	var requests []probe
	for _, protocol := range probeOrder {
		address := baseURL
		for _, endpoint := range endpoints {
			if endpoint.Protocol == protocol {
				address = endpoint.BaseURL
			}
		}
		base, err := probeBase(address)
		if err != nil {
			return nil, err
		}
		row := ProtocolDetectionRow{Protocol: protocol, BaseURL: base.String()}
		var request probe
		switch {
		case model != "":
			request, err = testProbe(protocol, base, model)
		case protocol == protocolResponses:
			row.NeedsModel = true
		default:
			request, err = listProbe(protocol, base, "")
		}
		if err != nil {
			return nil, err
		}
		rows, requests = append(rows, row), append(requests, request)
	}
	for i, request := range requests {
		row := &rows[i]
		if row.NeedsModel {
			continue
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		key := keyForProtocol(row.Protocol)
		var err error
		if model != "" {
			row.Result, err = request.test(ctx, key, skipTLSVerify)
		} else {
			var body any
			body, row.Result, err = request.send(ctx, key, skipTLSVerify)
			if row.Result.Category == "ok" {
				if _, _, listed := listedModels(row.Protocol, body); !listed {
					row.Result.Category = "invalidResponse"
				}
			}
		}
		if err != nil {
			return nil, err
		}
	}
	return rows, nil
}

// providerHTTPClient builds a cookie-free, no-redirect HTTP client. When skipTLSVerify is true
// (only by explicit per-provider user opt-in), certificate verification is disabled for that call.
func providerHTTPClient(skipTLSVerify bool) *http.Client {
	if !skipTLSVerify {
		return httpClient
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // Explicit per-provider user opt-in.
	return &http.Client{
		Transport:     transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// classifyTransportError maps an HTTP client error to the category the window shows.
func classifyTransportError(ctx context.Context, err error) string {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return "timeout"
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return "timeout"
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return "dnsFailed"
	}
	var unknownAuth x509.UnknownAuthorityError
	var hostErr x509.HostnameError
	var certInvalid x509.CertificateInvalidError
	var recordHeader tls.RecordHeaderError
	if errors.As(err, &unknownAuth) || errors.As(err, &hostErr) || errors.As(err, &certInvalid) || errors.As(err, &recordHeader) {
		return "tlsFailed"
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) && urlErr.Err != nil {
		msg := strings.ToLower(urlErr.Err.Error())
		if strings.Contains(msg, "tls") || strings.Contains(msg, "x509") || strings.Contains(msg, "certificate") {
			return "tlsFailed"
		}
	}
	return "connectFailed"
}

// isSupportedIconBytes checks the first bytes of an image (PNG, JPEG, ICO, WebP, GIF; never SVG).
func isSupportedIconBytes(b []byte) bool {
	if bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")) {
		return true
	}
	if len(b) >= 3 && b[0] == 0xff && b[1] == 0xd8 && b[2] == 0xff {
		return true
	}
	if len(b) >= 4 && b[0] == 0 && b[1] == 0 && b[2] == 1 && b[3] == 0 {
		return true
	}
	if len(b) > 12 && bytes.Equal(b[:4], []byte("RIFF")) && bytes.Equal(b[8:12], []byte("WEBP")) {
		return true
	}
	if bytes.HasPrefix(b, []byte("GIF87a")) || bytes.HasPrefix(b, []byte("GIF89a")) {
		return true
	}
	return false
}

// ErrNoIconFound reports that a provider's site has no icon in an accepted format and size.
var ErrNoIconFound = errors.New("no supported provider icon found")

// FetchProviderIcon downloads the icon of a provider's site. It is only called when the user
// clicks "Fetch icon".
func FetchProviderIcon(ctx context.Context, baseURL string, skipTLSVerify bool) ([]byte, error) {
	candidates, err := iconCandidates(baseURL)
	if err != nil {
		return nil, err
	}
	for _, candidate := range candidates {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if data, ok := fetchIcon(ctx, candidate, skipTLSVerify); ok {
			return data, nil
		}
	}
	return nil, ErrNoIconFound
}

func fetchIcon(ctx context.Context, address string, skipTLSVerify bool) ([]byte, bool) {
	ctx, cancel := context.WithTimeout(ctx, iconTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, false
	}
	response, err := providerHTTPClient(skipTLSVerify).Do(request)
	if err != nil {
		return nil, false
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return nil, false
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, iconLimit+1))
	return data, err == nil && len(data) <= iconLimit && isSupportedIconBytes(data)
}

// iconCandidates are the addresses a provider's icon may have, most likely first. An API host
// such as api.example.com rarely has one, so the site it belongs to comes first.
func iconCandidates(baseURL string) ([]string, error) {
	base, err := probeBase(baseURL)
	if err != nil {
		return nil, err
	}
	hosts := []string{base.Host}
	if site := siteHost(base.Hostname()); site != "" {
		hosts = []string{site, base.Host}
	}
	var out []string
	for _, host := range hosts {
		for _, path := range []string{"/apple-touch-icon.png", "/favicon.ico"} {
			out = append(out, base.Scheme+"://"+host+path)
		}
	}
	return out, nil
}

// siteHost is the site an API host belongs to: example.com for api.example.com. An IP address
// and a host that is a site itself have none.
func siteHost(host string) string {
	if _, err := netip.ParseAddr(host); err == nil {
		return ""
	}
	labels := strings.Split(host, ".")
	keep := 2
	// example.co.uk: a country code after a short second level.
	if n := len(labels); n >= 3 && len(labels[n-1]) == 2 && len(labels[n-2]) <= 3 {
		keep = 3
	}
	if len(labels) <= keep {
		return ""
	}
	return strings.Join(labels[len(labels)-keep:], ".")
}
