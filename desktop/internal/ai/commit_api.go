package ai

import (
	"context"
	"errors"
	"net"
	"net/url"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/credentials"
)

// CommitAPI is the optional, app-wide override for commit messages only.
// The zero value leaves the user's CLI provider selection in effect.
type CommitAPI struct {
	Endpoint string `json:"endpoint"`
	Model    string `json:"model"`
	Protocol string `json:"protocol"`
}

const commitNamespace = "@host/commit-api"
const commitAccount = "api-key"

var (
	ErrCommitAPI = errors.New("invalid commit API settings")
	ErrCommitKey = errors.New("commit API credential unavailable")
)

// valid guards the address we persist and bind a secret to. Core still owns
// request validation and URL construction. Only loopback may use plain HTTP.
func (api CommitAPI) valid() bool {
	u, err := url.Parse(api.Endpoint)
	if err != nil || u.Hostname() == "" || u.User != nil || strings.ContainsAny(api.Endpoint, "?#\\") {
		return false
	}
	if u.Scheme != "https" && !(u.Scheme == "http" && net.ParseIP(u.Hostname()).IsLoopback()) {
		return false
	}
	return api.Model != "" && (api.Protocol == "chatCompletions" || api.Protocol == "responses" || api.Protocol == "anthropicMessages")
}

// SaveKey replaces one host-only credential. Keep its intended destination
// inside the same secret so a settings edit cannot redirect an existing key.
func (api CommitAPI) SaveKey(ctx context.Context, store *credentials.Store, key string) error {
	var err error
	if api == (CommitAPI{}) && key == "" {
		err = store.Delete(ctx, commitNamespace, commitAccount)
	} else {
		if !api.valid() || key == "" || strings.ContainsAny(key, "\r\n") {
			return ErrCommitAPI
		}
		err = store.Set(ctx, commitNamespace, commitAccount, api.Endpoint+"\n"+key)
	}
	if err != nil {
		return ErrCommitKey
	}
	return nil
}

// CommitSource captures the selection on the UI thread and resolves only the
// selected credential in the background. Never retry a custom request via a CLI.
type CommitSource struct {
	CLI   []string
	API   CommitAPI
	Store *credentials.Store
}

func (s CommitSource) choose(ctx context.Context, k Kernel) (Provider, error) {
	api := s.API
	if api == (CommitAPI{}) {
		return Choose(ctx, k, s.CLI)
	}
	if !api.valid() {
		return Provider{}, ErrCommitAPI
	}
	read, cancel := context.WithTimeout(ctx, RequestTimeout)
	defer cancel()
	secret, found, err := s.Store.Get(read, commitNamespace, commitAccount)
	if ctx.Err() != nil {
		return Provider{}, ctx.Err()
	}
	endpoint, key, ok := strings.Cut(secret, "\n")
	if err != nil || !found || !ok || endpoint != api.Endpoint || key == "" {
		return Provider{}, ErrCommitKey
	}
	auth := "bearer"
	if api.Protocol == "anthropicMessages" {
		auth = "apiKey"
	}
	return Provider{Source: "local", Name: api.Model, Endpoint: api.Endpoint, Model: api.Model,
		Protocol: api.Protocol, Authentication: auth, APIKey: key}, nil
}
