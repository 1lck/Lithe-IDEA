package ai

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Probe kinds accepted by ai.providerProbe.plan and ai.providerProbe.decode.
const (
	ProbeKindListModels = "listModels"
	ProbeKindTestModel  = "testModel"
)

// maxListPages bounds paginated model-list fetches (Anthropic / Gemini).
const maxListPages = 10

// ProbeKernel is the Core command surface for four-protocol provider probes, icon candidates
// and model family grouping. *Client implements it.
type ProbeKernel interface {
	PlanProviderProbe(ctx context.Context, req ProviderProbePlanRequest) (ProviderProbePlan, error)
	DetectProviderProtocols(ctx context.Context, req ProviderDetectRequest) (ProviderDetectPlan, error)
	DecodeProviderProbe(ctx context.Context, req ProviderProbeDecodeRequest) (ProviderProbeDecodeAnswer, error)
	ProviderIconCandidates(ctx context.Context, baseURL string, allowsInsecureHTTP bool) (IconCandidatesPlan, error)
	ProviderModelFamilies(ctx context.Context, models []string) ([]ModelFamily, error)
}

var _ ProbeKernel = (*Client)(nil)

// ProbeCredential tells the host which header and scheme carry the secret key.
type ProbeCredential struct {
	Header string `json:"header"`
	Scheme string `json:"scheme"`
}

// ProviderProbePlanRequest asks Core to plan one listModels or testModel request.
type ProviderProbePlanRequest struct {
	Protocol           string `json:"protocol"`
	BaseURL            string `json:"baseUrl"`
	Probe              string `json:"probe"`
	Model              string `json:"model,omitempty"`
	PageToken          string `json:"pageToken,omitempty"`
	AllowsInsecureHTTP bool   `json:"allowsInsecureHttp,omitempty"`
}

// ProviderProbePlan is one credential-free request planned by Core.
type ProviderProbePlan struct {
	Protocol             string            `json:"protocol"`
	BaseURL              string            `json:"baseUrl,omitempty"`
	Method               string            `json:"method"`
	URL                  string            `json:"url"`
	Headers              map[string]string `json:"headers"`
	Credential           ProbeCredential   `json:"credential"`
	Body                 json.RawMessage   `json:"body,omitempty"`
	MaximumResponseBytes int64             `json:"maximumResponseBytes"`
	TimeoutMilliseconds  int64             `json:"timeoutMilliseconds"`
}

// DetectEndpoint overrides the base URL for one protocol during protocol detection.
type DetectEndpoint struct {
	Protocol string `json:"protocol"`
	BaseURL  string `json:"baseUrl"`
}

// ProviderDetectRequest asks Core to plan one check per wire protocol.
type ProviderDetectRequest struct {
	BaseURL            string           `json:"baseUrl"`
	Endpoints          []DetectEndpoint `json:"endpoints,omitempty"`
	Model              string           `json:"model,omitempty"`
	AllowsInsecureHTTP bool             `json:"allowsInsecureHttp,omitempty"`
}

// ProviderDetectPlan is Core's per-protocol probe list plus any protocols that need a model ID.
type ProviderDetectPlan struct {
	Candidates []ProviderProbePlan `json:"candidates"`
	NeedsModel []string            `json:"needsModel"`
}

// ProviderProbeDecodeRequest hands Core the HTTP status/body or host transport failure to decode.
type ProviderProbeDecodeRequest struct {
	Protocol   string `json:"protocol"`
	Probe      string `json:"probe"`
	Failure    string `json:"failure,omitempty"`
	Status     int    `json:"status,omitempty"`
	Body       string `json:"body,omitempty"`
	DurationMs int64  `json:"durationMs"`
}

// ProbeOutcome is Core's closed-category summary of one provider exchange.
type ProbeOutcome struct {
	Category   string `json:"category"`
	Status     int    `json:"status,omitempty"`
	Code       string `json:"code,omitempty"`
	DurationMs int64  `json:"durationMs"`
}

// ProbedProviderModel is one model decoded from a listModels answer.
type ProbedProviderModel struct {
	ID            string `json:"id"`
	Name          string `json:"name,omitempty"`
	ContextWindow uint64 `json:"contextWindow,omitempty"`
}

// ProviderProbeDecodeAnswer is Core's decoded probe result plus any listed models and next page token.
type ProviderProbeDecodeAnswer struct {
	Result        ProbeOutcome          `json:"result"`
	Models        []ProbedProviderModel `json:"models,omitempty"`
	NextPageToken string                `json:"nextPageToken,omitempty"`
}

// IconCandidatesPlan is Core's ordered list of favicon/touch-icon URLs and fetch bounds.
type IconCandidatesPlan struct {
	URLs                 []string `json:"urls"`
	MaximumResponseBytes int64    `json:"maximumResponseBytes"`
	TimeoutMilliseconds  int64    `json:"timeoutMilliseconds"`
}

// ModelFamily is one model family returned by ai.providerModels.families, newest model first.
type ModelFamily struct {
	Family string   `json:"family"`
	Models []string `json:"models"`
}

// PlanProviderProbe calls ai.providerProbe.plan.
func (c *Client) PlanProviderProbe(ctx context.Context, req ProviderProbePlanRequest) (ProviderProbePlan, error) {
	var out ProviderProbePlan
	err := c.core.Execute(ctx, "ai.providerProbe.plan", req, &out)
	return out, err
}

// DetectProviderProtocols calls ai.providerProbe.detect.
func (c *Client) DetectProviderProtocols(ctx context.Context, req ProviderDetectRequest) (ProviderDetectPlan, error) {
	var out ProviderDetectPlan
	err := c.core.Execute(ctx, "ai.providerProbe.detect", req, &out)
	return out, err
}

// DecodeProviderProbe calls ai.providerProbe.decode.
func (c *Client) DecodeProviderProbe(ctx context.Context, req ProviderProbeDecodeRequest) (ProviderProbeDecodeAnswer, error) {
	var out ProviderProbeDecodeAnswer
	err := c.core.Execute(ctx, "ai.providerProbe.decode", req, &out)
	return out, err
}

// ProviderIconCandidates calls ai.providerProbe.iconCandidates.
func (c *Client) ProviderIconCandidates(ctx context.Context, baseURL string, allowsInsecureHTTP bool) (IconCandidatesPlan, error) {
	var out IconCandidatesPlan
	err := c.core.Execute(ctx, "ai.providerProbe.iconCandidates", map[string]any{
		"baseUrl":            baseURL,
		"allowsInsecureHttp": allowsInsecureHTTP,
	}, &out)
	return out, err
}

// ProviderModelFamilies calls ai.providerModels.families.
func (c *Client) ProviderModelFamilies(ctx context.Context, models []string) ([]ModelFamily, error) {
	if models == nil {
		models = []string{}
	}
	var out struct {
		Families []ModelFamily `json:"families"`
	}
	err := c.core.Execute(ctx, "ai.providerModels.families", map[string]any{"models": models}, &out)
	return out.Families, err
}

// ProtocolDetectionRow is the outcome for one wire protocol during protocol detection.
type ProtocolDetectionRow struct {
	Protocol   string
	BaseURL    string
	Result     ProbeOutcome
	NeedsModel bool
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

// allowsInsecureHTTP reports whether baseURL explicitly uses plain http:// (such as local relays
// or Ollama). Core still validates host, userinfo, query and fragment.
func allowsInsecureHTTP(raw string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(raw)), "http://")
}

// classifyTransportError maps an HTTP client error to one of Core's closed transport failure categories.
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

// executeProbePlan sends one Core-planned request with key attached and decodes the response via Core.
func executeProbePlan(ctx context.Context, k ProbeKernel, probe string, plan ProviderProbePlan, key string, skipTLSVerify bool) (ProviderProbeDecodeAnswer, error) {
	if strings.TrimSpace(key) == "" {
		return k.DecodeProviderProbe(ctx, ProviderProbeDecodeRequest{
			Protocol: plan.Protocol,
			Probe:    probe,
			Failure:  "noKey",
		})
	}
	timeout := time.Duration(plan.TimeoutMilliseconds) * time.Millisecond
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var bodyReader io.Reader
	if len(plan.Body) > 0 {
		bodyReader = bytes.NewReader(plan.Body)
	}
	httpReq, err := http.NewRequestWithContext(reqCtx, plan.Method, plan.URL, bodyReader)
	if err != nil {
		return ProviderProbeDecodeAnswer{}, err
	}
	for name, value := range plan.Headers {
		httpReq.Header.Set(name, value)
	}
	if plan.Credential.Header != "" {
		value := key
		if plan.Credential.Scheme == "bearer" {
			value = "Bearer " + key
		}
		httpReq.Header.Set(plan.Credential.Header, value)
	}

	started := time.Now()
	resp, err := providerHTTPClient(skipTLSVerify).Do(httpReq)
	durationMs := time.Since(started).Milliseconds()
	if err != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			return ProviderProbeDecodeAnswer{}, ctx.Err()
		}
		return k.DecodeProviderProbe(ctx, ProviderProbeDecodeRequest{
			Protocol:   plan.Protocol,
			Probe:      probe,
			Failure:    classifyTransportError(reqCtx, err),
			DurationMs: durationMs,
		})
	}
	defer resp.Body.Close()

	limit := plan.MaximumResponseBytes
	if limit <= 0 {
		limit = 64 * 1024
	}
	data, readErr := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	durationMs = time.Since(started).Milliseconds()
	if readErr != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			return ProviderProbeDecodeAnswer{}, ctx.Err()
		}
		return k.DecodeProviderProbe(ctx, ProviderProbeDecodeRequest{
			Protocol:   plan.Protocol,
			Probe:      probe,
			Failure:    classifyTransportError(reqCtx, readErr),
			DurationMs: durationMs,
		})
	}
	if int64(len(data)) > limit {
		return k.DecodeProviderProbe(ctx, ProviderProbeDecodeRequest{
			Protocol:   plan.Protocol,
			Probe:      probe,
			Failure:    "responseTooLarge",
			Status:     resp.StatusCode,
			DurationMs: durationMs,
		})
	}
	return k.DecodeProviderProbe(ctx, ProviderProbeDecodeRequest{
		Protocol:   plan.Protocol,
		Probe:      probe,
		Status:     resp.StatusCode,
		Body:       string(data),
		DurationMs: durationMs,
	})
}

// FetchProviderModels lists all models served by a provider using Core's four-protocol planner
// and decoder, following bounded pagination where the protocol supports it.
func FetchProviderModels(ctx context.Context, k ProbeKernel, protocol, baseURL, key string, skipTLSVerify bool) (ProviderProbeDecodeAnswer, error) {
	insecure := allowsInsecureHTTP(baseURL)
	var all []ProbedProviderModel
	seen := map[string]bool{}
	var pageToken string
	var last ProviderProbeDecodeAnswer
	for page := 0; page < maxListPages; page++ {
		plan, err := k.PlanProviderProbe(ctx, ProviderProbePlanRequest{
			Protocol:           protocol,
			BaseURL:            baseURL,
			Probe:              ProbeKindListModels,
			PageToken:          pageToken,
			AllowsInsecureHTTP: insecure,
		})
		if err != nil {
			return ProviderProbeDecodeAnswer{}, err
		}
		ans, err := executeProbePlan(ctx, k, ProbeKindListModels, plan, key, skipTLSVerify)
		if err != nil {
			return ProviderProbeDecodeAnswer{}, err
		}
		last = ans
		if ans.Result.Category != "ok" {
			return ans, nil
		}
		for _, m := range ans.Models {
			if !seen[m.ID] {
				seen[m.ID] = true
				all = append(all, m)
			}
		}
		if ans.NextPageToken == "" || ans.NextPageToken == pageToken {
			break
		}
		pageToken = ans.NextPageToken
	}
	last.Models = all
	last.NextPageToken = ""
	return last, nil
}

// TestProviderModel sends the smallest completion request for one model via Core's planner and decoder.
func TestProviderModel(ctx context.Context, k ProbeKernel, protocol, baseURL, model, key string, skipTLSVerify bool) (ProbeOutcome, error) {
	plan, err := k.PlanProviderProbe(ctx, ProviderProbePlanRequest{
		Protocol:           protocol,
		BaseURL:            baseURL,
		Probe:              ProbeKindTestModel,
		Model:              model,
		AllowsInsecureHTTP: allowsInsecureHTTP(baseURL),
	})
	if err != nil {
		return ProbeOutcome{}, err
	}
	ans, err := executeProbePlan(ctx, k, ProbeKindTestModel, plan, key, skipTLSVerify)
	if err != nil {
		return ProbeOutcome{}, err
	}
	return ans.Result, nil
}

// DetectProtocols checks all four wire protocols against baseURL (with optional per-protocol
// endpoint overrides) using keyForProtocol to pick each protocol's key.
func DetectProtocols(
	ctx context.Context,
	k ProbeKernel,
	baseURL string,
	endpoints []DetectEndpoint,
	model string,
	keyForProtocol func(protocol string) string,
	skipTLSVerify bool,
) ([]ProtocolDetectionRow, error) {
	insecure := allowsInsecureHTTP(baseURL)
	for _, ep := range endpoints {
		if allowsInsecureHTTP(ep.BaseURL) {
			insecure = true
		}
	}
	detectPlan, err := k.DetectProviderProtocols(ctx, ProviderDetectRequest{
		BaseURL:            baseURL,
		Endpoints:          endpoints,
		Model:              model,
		AllowsInsecureHTTP: insecure,
	})
	if err != nil {
		return nil, err
	}
	probeKind := ProbeKindListModels
	if strings.TrimSpace(model) != "" {
		probeKind = ProbeKindTestModel
	}
	rows := make([]ProtocolDetectionRow, 0, len(detectPlan.Candidates)+len(detectPlan.NeedsModel))
	for _, proto := range detectPlan.NeedsModel {
		epURL := baseURL
		for _, ep := range endpoints {
			if ep.Protocol == proto && ep.BaseURL != "" {
				epURL = ep.BaseURL
			}
		}
		rows = append(rows, ProtocolDetectionRow{
			Protocol:   proto,
			BaseURL:    epURL,
			NeedsModel: true,
		})
	}
	for _, candidate := range detectPlan.Candidates {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		key := ""
		if keyForProtocol != nil {
			key = keyForProtocol(candidate.Protocol)
		}
		ans, err := executeProbePlan(ctx, k, probeKind, candidate, key, skipTLSVerify)
		if err != nil {
			return nil, err
		}
		rows = append(rows, ProtocolDetectionRow{
			Protocol: candidate.Protocol,
			BaseURL:  candidate.BaseURL,
			Result:   ans.Result,
		})
	}
	return rows, nil
}

// isSupportedIconBytes mirrors Core's image magic check (PNG, JPEG, ICO, WebP, GIF; never SVG).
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

// ErrNoIconFound reports that none of the provider's favicon/touch-icon candidates returned an
// accepted raster image within the byte budget.
var ErrNoIconFound = errors.New("no supported provider icon found")

// FetchProviderIcon downloads the first valid raster icon from Core's candidate URLs.
// It is only called when the user explicitly clicks "Fetch icon".
func FetchProviderIcon(ctx context.Context, k ProbeKernel, baseURL string, skipTLSVerify bool) ([]byte, error) {
	candidates, err := k.ProviderIconCandidates(ctx, baseURL, allowsInsecureHTTP(baseURL))
	if err != nil {
		return nil, err
	}
	timeout := time.Duration(candidates.TimeoutMilliseconds) * time.Millisecond
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	limit := candidates.MaximumResponseBytes
	if limit <= 0 {
		limit = 256 * 1024
	}
	client := providerHTTPClient(skipTLSVerify)
	for _, candidateURL := range candidates.URLs {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		reqCtx, cancel := context.WithTimeout(ctx, timeout)
		req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, candidateURL, nil)
		if err != nil {
			cancel()
			continue
		}
		resp, err := client.Do(req)
		if err != nil {
			cancel()
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode > 299 {
			// log-exempt: 预期的缺失：图标候选地址不存在时继续尝试下一个候选。
			_ = resp.Body.Close()
			cancel()
			continue
		}
		data, readErr := io.ReadAll(io.LimitReader(resp.Body, limit+1))
		// log-exempt: 预期的缺失：读取完图标响应体后的关闭错误不影响已读内容。
		_ = resp.Body.Close()
		cancel()
		if readErr != nil || int64(len(data)) > limit {
			continue
		}
		if isSupportedIconBytes(data) {
			return data, nil
		}
	}
	return nil, ErrNoIconFound
}
