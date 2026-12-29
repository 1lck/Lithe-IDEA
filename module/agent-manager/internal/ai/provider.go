package ai

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/loginenv"
)

// Provider discovery: the endpoint, model and key the user's own Codex or Claude configuration
// names.

// configFileLimit bounds one configuration file.
const configFileLimit = 1 << 20

// Reasons a discovered provider cannot be used. Generation only needs to know that a provider
// has one; the names keep the reasons apart when a test needs them.
const (
	issueConfigRead      = "configRead"
	issueInvalidConfig   = "invalidConfig"
	issueUnsupportedAuth = "unsupportedAuth"
)

// ErrNoProvider reports that no configured provider can be used.
var ErrNoProvider = errors.New("no AI provider")

// Provider is one provider a text can be generated with. APIKey is memory-only and must never
// be logged or persisted.
type Provider struct {
	Source   string
	Name     string
	Endpoint string
	Model    string
	Protocol string
	// Authentication is bearer or apiKey.
	Authentication string
	APIKey         string
	Issue          string
	MissingKey     bool
	// SkipTLSVerify is a global provider's explicit opt-in to an untrusted certificate.
	SkipTLSVerify bool
}

// Usable reports that the provider has no issue and holds a credential.
func (p Provider) Usable() bool {
	return p.Issue == "" && !p.MissingKey && p.APIKey != "" && p.Endpoint != ""
}

// request is the request that sends prompt to the provider. Plain HTTP is allowed: the user
// entered the endpoint, and gateways on the same machine or network often have no certificate.
func (p Provider) request(system, prompt, effort string) (HTTPRequest, error) {
	if strings.TrimSpace(p.Model) == "" || len(p.Model) > 512 ||
		(p.Authentication != "bearer" && p.Authentication != "apiKey") {
		return HTTPRequest{}, refusedProvider
	}
	endpoint, err := parseEndpoint(p.Endpoint)
	if err != nil {
		return HTTPRequest{}, err
	}
	target, err := requestURL(endpoint, p.Protocol)
	if err != nil {
		return HTTPRequest{}, err
	}
	body, err := encodePrompt(p.Protocol, p.Model, system, prompt, effort)
	return HTTPRequest{URL: target.String(), Body: body}, err
}

// ask sends request and returns the text of the answer.
func (p Provider) ask(ctx context.Context, request HTTPRequest) (string, error) {
	answer, err := post(ctx, p, request)
	if err != nil {
		return "", err
	}
	return answerText(p.Protocol, answer)
}

// Sources are the CLI configurations a provider is looked for in, in the order generation
// tries them.
func Sources() []string { return []string{"codex", "claude"} }

// discoverProviders finds the provider of each source. It takes the home and the environment,
// so that a test never reads the user's own.
func discoverProviders(home string, environment map[string]string) map[string]Provider {
	providers := map[string]Provider{}
	for _, source := range Sources() {
		if provider, ok := discover(source, home, environment); ok {
			providers[source] = provider
		}
	}
	return providers
}

// discover reads one source. It reports false when the source names no provider.
func discover(source, home string, environment map[string]string) (Provider, bool) {
	texts := map[string]string{}
	for _, file := range configurationFiles(source, home, environment) {
		value, err := readConfigurationFile(file.path)
		if err != nil {
			return Provider{Source: source, Issue: issueConfigRead}, true
		}
		texts[file.key] = value
	}
	return parseConfiguration(source, texts, environment)
}

// pick is the first usable provider of the given sources, in their order.
func pick(providers map[string]Provider, sources []string) (Provider, error) {
	for _, source := range sources {
		if provider := providers[source]; provider.Usable() {
			return provider, nil
		}
	}
	return Provider{}, ErrNoProvider
}

// Choose is the first usable provider the CLI configurations of sources name, or
// ErrNoProvider.
func Choose(sources []string) (Provider, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return Provider{}, ErrNoProvider
	}
	return pick(discoverProviders(home, environment()), sources)
}

// environment is a snapshot of the login environment, which is where a CLI finds its keys.
func environment() map[string]string {
	environment := map[string]string{}
	for _, entry := range loginenv.Environ() {
		name, value, ok := strings.Cut(entry, "=")
		if ok && name != "" {
			environment[name] = value
		}
	}
	return environment
}

// readConfigurationFile is the text of a file, empty when there is none.
func readConfigurationFile(path string) (string, error) {
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read %s: %w", filepath.Base(path), err)
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, configFileLimit+1))
	if err != nil {
		return "", fmt.Errorf("read %s: %w", filepath.Base(path), err)
	}
	if len(data) > configFileLimit {
		return "", fmt.Errorf("%s is larger than %d bytes", filepath.Base(path), configFileLimit)
	}
	return string(data), nil
}
