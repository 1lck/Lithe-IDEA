package workbench

import (
	"context"
	"reflect"
	"sync"
	"sync/atomic"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/credentials"
	"github.com/1lck/Lithe-IDEA/desktop/internal/netproxy"
	"github.com/1lck/Lithe-IDEA/desktop/internal/settingswindow"
)

// The proxy settings of the application's own HTTP traffic are stored with the other
// settings, except the password, which lives in the platform secret store under a
// namespace no plugin ID can take. Core turns them into the policy (network.proxyPolicy),
// which netproxy applies to Go's default transport.

const (
	networkCredentialNamespace = "@host/network-proxy"
	networkCredentialKey       = "password"
)

// networkCheckTarget is what the Network page's check asks for. The marketplace, plugin
// downloads and the update feed are served from GitHub, so an answer means they work through
// the server.
const networkCheckTarget = "https://github.com"

// networkKernel is the part of Core the proxy settings need.
type networkKernel interface {
	ProxyPolicy(context.Context, core.NetworkProxyRequest) (core.NetworkProxyPolicy, error)
}

// Each window waits for its own tasks. All windows using the directory share
// the order of writes to the secret store and the process-wide proxy policy.
type networkState struct {
	credentials *credentials.Store
	tasks       taskGroup
	*networkQueue
}

type networkQueue struct {
	applyMu    sync.Mutex
	published  uint64
	secretTail <-chan struct{}
	applyGen   atomic.Uint64
	secretGen  atomic.Uint64
}

// networkSecrets returns the credential store proxy settings read, write and delete their
// password in, falling back to the platform store in production.
func (a *App) networkSecrets() *credentials.Store {
	if a.network.credentials != nil {
		return a.network.credentials
	}
	return credentials.Default()
}

// applyNetwork works out the policy of the stored settings off the window thread and
// applies it. A failure keeps the policy in force and is logged.
func (a *App) applyNetwork() {
	netproxy.Install()
	a.runNetworkPolicy(a.settings.Network, nil, false)
}

// setNetwork stores the Network page's applied settings. A new password is saved for
// the endpoint and account it was typed with, an empty one removes the stored password,
// and nil keeps it; then the policy is applied again.
func (a *App) setNetwork(next settingswindow.NetworkSettings, password *string) {
	if password != nil {
		next.HasPassword = *password != ""
		next.PasswordIdentity = nil
		if *password != "" {
			next.PasswordIdentity = networkIdentity(next)
		}
	}
	a.settings.Network = next
	a.saveSettings()
	netproxy.Install()
	a.runNetworkPolicy(next, password, true)
}

// runNetworkPolicy chains secret access in window-thread submission order and computes and
// applies the proxy policy on a single background task, guarding updates by gen/secretGen.
func (a *App) runNetworkPolicy(stored settingswindow.NetworkSettings, password *string, localEdit bool) {
	kernel, hasKernel := a.kernel.(networkKernel)
	if password == nil && !hasKernel {
		return
	}
	secrets := a.networkSecrets()
	var writeSecret *string
	if password != nil {
		copySecret := *password
		writeSecret = &copySecret
	}
	op := a.op
	parent := a.operationContext(context.Background())
	// A delayed UI delivery must not supersede a newer window's request.
	// Explicit saves may supply a password without changing any stored field.
	n := &a.network
	n.applyMu.Lock()
	state := a.settingsPublication
	state.Lock()
	current := state.appLatest
	state.Unlock()
	if (!localEdit && n.published >= current.generation) || !settingsValueEqual(reflect.ValueOf(stored), reflect.ValueOf(current.values.Network)) {
		n.applyMu.Unlock()
		return
	}
	n.published = current.generation
	gen := n.applyGen.Add(1)
	secretGen := n.secretGen.Load()
	if password != nil {
		secretGen = n.secretGen.Add(1)
	}
	prev := n.secretTail
	done := make(chan struct{})
	n.secretTail = done
	n.applyMu.Unlock()
	a.network.tasks.Add(1)
	go func() {
		defer a.network.tasks.Done()
		ctx, cancel := context.WithTimeout(parent, 10*time.Second)
		defer cancel()

		secretValue, superseded := a.syncNetworkSecret(ctx, op, prev, done, secrets, gen, secretGen, stored, writeSecret)
		if superseded || !hasKernel {
			return
		}
		policy, err := kernel.ProxyPolicy(ctx, networkProxyRequest(stored, secretValue))
		if err != nil {
			// log-exempt: 用户取消：新的代理设置已取代本次策略请求。
			if a.network.applyGen.Load() != gen {
				return
			}
			a.post(func(a *App) {
				// log-exempt: 用户取消：新的代理设置已取代本次策略请求。
				if a.network.applyGen.Load() != gen {
					return
				}
				a.within(op, func(a *App) {
					a.backgroundFailed("network_proxy_policy", err)
				})
			})
			return
		}
		a.network.applyMu.Lock()
		if a.network.applyGen.Load() == gen {
			netproxy.Set(policy)
		}
		a.network.applyMu.Unlock()
	}()
}

// syncNetworkSecret runs the secret store step after the previous secret step completes,
// ensuring password-keeping updates see preceding password writes while superseding stale writes.
func (a *App) syncNetworkSecret(ctx context.Context, op operation, prev <-chan struct{}, done chan struct{}, secrets *credentials.Store, gen, secretGen uint64, stored settingswindow.NetworkSettings, writeSecret *string) (string, bool) {
	defer close(done)
	if prev != nil {
		<-prev
	}
	if writeSecret == nil {
		if a.network.applyGen.Load() != gen {
			return "", true
		}
		if !stored.HasPassword {
			return "", false
		}
		secret, found, err := secrets.Get(ctx, networkCredentialNamespace, networkCredentialKey)
		if a.network.applyGen.Load() != gen {
			// log-exempt: 用户取消：新的代理设置已取代本次凭据读取。
			return "", true
		}
		if err != nil {
			a.post(func(a *App) {
				// log-exempt: 用户取消：新的代理设置已取代本次凭据读取。
				if a.network.applyGen.Load() != gen {
					return
				}
				a.within(op, func(a *App) {
					a.backgroundFailed("network_credentials_load", err)
				})
			})
			return "", false
		}
		if found {
			return secret, false
		}
		return "", false
	}
	if a.network.secretGen.Load() != secretGen {
		// log-exempt: 用户取消：新的代理凭据设置已取代本次凭据保存。
		return "", true
	}
	var err error
	if *writeSecret == "" {
		err = secrets.Delete(ctx, networkCredentialNamespace, networkCredentialKey)
	} else {
		err = secrets.Set(ctx, networkCredentialNamespace, networkCredentialKey, *writeSecret)
	}
	if a.network.secretGen.Load() != secretGen {
		// log-exempt: 用户取消：新的代理设置已取代本次凭据保存。
		return "", true
	}
	if err != nil {
		a.post(func(a *App) {
			// log-exempt: 用户取消：新的代理设置已取代本次凭据保存。
			if a.network.secretGen.Load() != secretGen {
				return
			}
			a.within(op, func(a *App) {
				a.operationFailed("network_credentials_save", err)
				a.notifyError(a.text.Errors.SaveFailed(err.Error()))
			})
		})
		return "", a.network.applyGen.Load() != gen
	}
	return *writeSecret, a.network.applyGen.Load() != gen
}

// networkProxyRequest is settings as network.proxyPolicy takes them, with the password stored
// or typed for them.
func networkProxyRequest(settings settingswindow.NetworkSettings, password string) core.NetworkProxyRequest {
	mode := settings.Mode
	if mode == "" {
		mode = "system"
	}
	return core.NetworkProxyRequest{
		Mode: mode, ProxyType: networkProxyType(settings), Host: settings.Host, Port: settings.Port,
		Username: settings.Username, Password: password, PasswordIdentity: settings.PasswordIdentity,
		Exclusions: settings.Exclusions,
	}
}

// networkIdentity is the endpoint and account of settings: a password typed with them is
// saved for it, and Core hands that password only to the same endpoint and account.
func networkIdentity(settings settingswindow.NetworkSettings) *core.NetworkProxyIdentity {
	return &core.NetworkProxyIdentity{ProxyType: networkProxyType(settings), Host: settings.Host, Port: settings.Port, Username: settings.Username}
}

// networkProxyType is the stored proxy type, "" being HTTP.
func networkProxyType(settings settingswindow.NetworkSettings) string {
	if settings.ProxyType == "" {
		return "http"
	}
	return settings.ProxyType
}

// networkChecker is the Network page's connection check, or nil when Core cannot read
// proxy settings. It runs off the window thread.
func (a *App) networkChecker() func(context.Context, settingswindow.NetworkSettings, *string) settingswindow.NetworkCheck {
	kernel, ok := a.kernel.(networkKernel)
	if !ok {
		return nil
	}
	secrets := a.networkSecrets()
	return func(ctx context.Context, draft settingswindow.NetworkSettings, password *string) settingswindow.NetworkCheck {
		return checkNetwork(ctx, kernel, secrets, networkCheckTarget, draft, password)
	}
}

// secretReader is the part of the secret store the check reads the saved password from.
type secretReader interface {
	Get(ctx context.Context, namespace, key string) (string, bool, error)
}

// checkNetwork sends one request for target through the Network page's draft, unsaved. Core
// reads the draft as it would the stored settings: a typed password goes with the draft's
// endpoint, and an untouched field hands over the saved one, which Core keeps only when the
// draft still names the endpoint it was saved for. A draft Core does not turn into a custom
// server is incomplete, and nothing is sent.
func checkNetwork(ctx context.Context, kernel networkKernel, secrets secretReader, target string, draft settingswindow.NetworkSettings, password *string) settingswindow.NetworkCheck {
	secret := ""
	switch {
	case password != nil:
		secret = *password
		draft.PasswordIdentity = nil
		if secret != "" {
			draft.PasswordIdentity = networkIdentity(draft)
		}
	case draft.HasPassword:
		value, found, err := secrets.Get(ctx, networkCredentialNamespace, networkCredentialKey)
		if err != nil {
			return settingswindow.NetworkCheck{Err: err}
		}
		if found {
			secret = value
		}
	}
	policy, err := kernel.ProxyPolicy(ctx, networkProxyRequest(draft, secret))
	if err != nil {
		return settingswindow.NetworkCheck{Err: err}
	}
	if policy.Policy != "custom" || !policy.Configured {
		return settingswindow.NetworkCheck{Incomplete: true}
	}
	status, elapsed, err := netproxy.Check(ctx, policy, target)
	return settingswindow.NetworkCheck{Status: status, Elapsed: elapsed, Err: err, IgnoredExclusions: policy.InvalidExclusions}
}
