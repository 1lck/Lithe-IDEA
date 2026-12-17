package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/credentials"
	"github.com/1lck/Lithe-IDEA/desktop/internal/githubapi"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/settingswindow"
)

// This file signs the client in to GitHub with the device flow (matrix id
// github-device-authorization): it shows the user code, opens GitHub's verification page, polls
// until the user answers, stores the token in the platform's credential store and validates it
// with currentUser. The token never leaves this file's state and the store; the settings page
// shows the login and the phase only. The client ID is the product's public OAuth client,
// built in; LITHE_GITHUB_CLIENT_ID replaces it for a fork's or a development OAuth app.

const (
	// githubCredentialPlugin and githubCredentialKey name the stored token in the credential store.
	githubCredentialPlugin = "github"
	githubCredentialKey    = "access-token"
	// githubAccountTimeout bounds one validation or one start request.
	githubAccountTimeout = 30 * time.Second
	// githubProductClientID is Lithe's OAuth app on GitHub, the one the macOS client shipped in its
	// Info.plist. The device flow is a public-client flow with no client secret, so the ID is not
	// a credential and every build carries it.
	githubProductClientID = "Ov23li60nlOOHwDY3MO6"
)

// githubPhase is where the sign-in stands.
type githubPhase uint8

const (
	githubIdle githubPhase = iota
	githubStarting
	githubWaiting
	githubValidating
)

// githubAccount is the window's GitHub account: whether it is connected and as whom, and the device
// authorization in progress. Background tasks write it through a.post; the settings page reads
// a snapshot, so the mutex guards it.
type githubAccount struct {
	// issueSession invalidates private issue views without retaining credentials in tabs.
	issueSession int

	mu        sync.Mutex
	login     string
	connected bool
	phase     githubPhase
	code      githubapi.DeviceCode
	err       string
	// cancel stops the sign-in in progress; gen drops the answer of one a newer sign-in replaced.
	cancel context.CancelFunc
	gen    int
	// loadCancel stops a background credential read in progress; loadGen drops any stale answer
	// that finishes after a newer load, sign-in, sign-out or close.
	loadCancel context.CancelFunc
	loadGen    int
	// inboxColors are the user's GitHub inbox status colors, by status key; guarded by mu.
	inboxColors map[string]string
	// token is kept in memory after it is validated, for the requests the account makes.
	token  string
	client githubClient
	// credentials is the secret store GitHub sign-in uses; nil uses credentials.Default().
	credentials *credentials.Store
}

// githubSecrets returns the credential store GitHub sign-in reads, writes and deletes its
// token in, falling back to the platform store in production.
func (a *App) githubSecrets() *credentials.Store {
	g := a.github
	g.mu.Lock()
	store := g.credentials
	g.mu.Unlock()
	if store != nil {
		return store
	}
	return credentials.Default()
}

// githubClient is the native GitHub I/O used by account and workspace views. Core
// remains responsible for request planning and response normalization.
type githubClient interface {
	Do(context.Context, core.GitHubRequest, string) (json.RawMessage, error)
	StartDevice(context.Context, string) (githubapi.DeviceCode, error)
	AwaitDevice(context.Context, githubapi.Transitioner, string, githubapi.DeviceCode, time.Time, func()) (string, error)
}

// errGitHubUnavailable reports that the kernel cannot plan GitHub requests.
var errGitHubUnavailable = errors.New("GitHub is unavailable")

// githubClientID is the OAuth client sign-in uses: LITHE_GITHUB_CLIENT_ID when it is set, else the
// product's.
func githubClientID() string {
	if id := strings.TrimSpace(os.Getenv("LITHE_GITHUB_CLIENT_ID")); id != "" {
		return id
	}
	return githubProductClientID
}

// githubAPI is the client that plans and sends GitHub requests, made once with the kernel.
func (a *App) githubAPI() githubClient {
	g := a.github
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.client == nil {
		if planner, ok := a.kernel.(githubapi.Planner); ok {
			g.client = githubapi.New(planner)
		}
	}
	return g.client
}

func (g *githubAccount) cancelLoadLocked() {
	if g.loadCancel != nil {
		g.loadCancel()
		g.loadCancel = nil
	}
	g.loadGen++
}

// cancelGitHubAccount stops any GitHub credential read or sign-in in progress when the window
// closes, so teardown never waits on the platform credential store or network.
func (a *App) cancelGitHubAccount() {
	g := a.github
	g.mu.Lock()
	defer g.mu.Unlock()
	g.cancelLoadLocked()
	if g.cancel != nil {
		g.cancel()
		g.cancel = nil
	}
	g.gen++
	g.phase, g.code = githubIdle, githubapi.DeviceCode{}
}

// loadGitHubAccount reads the stored token and validates it in the background. A network failure
// keeps the stored token: only GitHub saying it is invalid removes the connection.
func (a *App) loadGitHubAccount() {
	client := a.githubAPI()
	if client == nil {
		return
	}
	secrets := a.githubSecrets()
	g := a.github
	g.mu.Lock()
	// Only a fresh window may restore. Reserve the attempt before starting I/O;
	// sign-in, sign-out and close also advance loadGen and supersede restoration.
	if g.loadGen != 0 {
		g.mu.Unlock()
		return
	}
	g.loadGen++
	gen := g.loadGen
	loadCtx, loadCancel := context.WithTimeout(a.operationContext(context.Background()), githubAccountTimeout)
	g.loadCancel = loadCancel
	g.mu.Unlock()
	a.background(nil, 0, func(context.Context) func(*App) {
		defer func() {
			loadCancel()
			g.mu.Lock()
			if g.loadGen == gen {
				g.loadCancel = nil
			}
			g.mu.Unlock()
		}()
		token, found, err := secrets.GetNoUI(loadCtx, githubCredentialPlugin, githubCredentialKey)
		if err != nil {
			if !errors.Is(err, context.Canceled) && !errors.Is(loadCtx.Err(), context.Canceled) {
				a.backgroundFailedIn(loadCtx, "github_account_credentials_load", err)
			} else {
				// log-exempt: 用户取消：标签页或窗口关闭，或新的登录与加载请求取消了当前凭据读取。
			}
			return nil
		}
		if !found || errors.Is(loadCtx.Err(), context.Canceled) {
			return nil
		}
		login, verr := a.validateGitHubToken(loadCtx, client, token)
		if errors.Is(loadCtx.Err(), context.Canceled) {
			return nil
		}
		return func(a *App) {
			g := a.github
			g.mu.Lock()
			if g.loadGen != gen {
				g.mu.Unlock()
				return
			}
			g.issueSession++
			g.token = token
			if verr == nil {
				g.login, g.connected = login, true
			}
			g.mu.Unlock()
			if verr == nil {
				a.refreshGitHubAccountPanels()
			}
		}
	})
}

// A panel that resolved its repository before login stopped at “sign in first”.
// Pending repository lookups will load the list themselves when they finish.
func (a *App) refreshGitHubAccountPanels() {
	for _, tab := range a.sessions.list {
		pr := &tab.pullRequests
		tab.closeIssueTabs()
		tab.resetGitHubInbox()
		tab.refreshGitHubInbox(tab.project)
		if pr.repo != nil && tab.project != nil && pr.owner == tab.project {
			pr.resetList()
			pr.err = ""
			tab.loadPullRequests(tab.project)
		}
	}
}

// validateGitHubToken asks GitHub who the token belongs to.
func (a *App) validateGitHubToken(ctx context.Context, client githubClient, token string) (string, error) {
	raw, err := client.Do(ctx, core.GitHubRequest{Operation: "currentUser"}, token)
	if err != nil {
		return "", err
	}
	user, err := githubapi.DecodeUser(raw)
	if err != nil {
		return "", err
	}
	return user.Login, nil
}

// startGitHubSignIn begins a device authorization. A sign-in already running is replaced.
func (a *App) startGitHubSignIn() {
	client := a.githubAPI()
	secrets := a.githubSecrets()
	clientID := githubClientID()
	open := openURL
	g := a.github
	g.mu.Lock()
	if client == nil || g.phase != githubIdle {
		g.mu.Unlock()
		return
	}
	g.cancelLoadLocked()
	if g.cancel != nil {
		g.cancel()
	}
	// The sign-in's requests run under its own context, which carries the action.
	a.performed("github.signIn", surfaceButton)
	ctx, cancel := context.WithCancel(a.operationContext(context.Background()))
	g.gen++
	gen := g.gen
	g.cancel, g.phase, g.err, g.code = cancel, githubStarting, "", githubapi.DeviceCode{}
	g.mu.Unlock()
	started := time.Now()
	a.background(nil, 0, func(context.Context) func(*App) {
		startCtx, stop := context.WithTimeout(ctx, githubAccountTimeout)
		code, err := client.StartDevice(startCtx, clientID)
		stop()
		if err != nil {
			return a.finishGitHubSignIn(gen, "", "", err)
		}
		g.mu.Lock()
		active := g.gen == gen
		if active {
			g.phase, g.code = githubWaiting, code
		}
		g.mu.Unlock()
		if !active {
			return nil
		}
		if code.VerificationURI != "" && open != nil {
			if err := open(code.VerificationURI); err != nil {
				a.backgroundFailedIn(ctx, "github_device_open_url", err)
			}
		}
		transitions, ok := a.kernel.(githubapi.Transitioner)
		if !ok {
			return a.finishGitHubSignIn(gen, "", "", errGitHubUnavailable)
		}
		token, err := client.AwaitDevice(ctx, transitions, clientID, code, started, nil)
		if err != nil {
			return a.finishGitHubSignIn(gen, "", "", err)
		}
		g.mu.Lock()
		if g.gen == gen {
			g.phase = githubValidating
		}
		g.mu.Unlock()
		login, verr := a.validateGitHubToken(ctx, client, token)
		if verr == nil {
			verr = secrets.Set(ctx, githubCredentialPlugin, githubCredentialKey, token)
		}
		return a.finishGitHubSignIn(gen, token, login, verr)
	})
}

// finishGitHubSignIn ends a sign-in: on success the account is connected, otherwise the failure is
// shown. An answer from a sign-in that was replaced is dropped.
func (a *App) finishGitHubSignIn(gen int, token, login string, err error) func(*App) {
	return func(a *App) {
		g := a.github
		g.mu.Lock()
		if g.gen != gen {
			g.mu.Unlock()
			return
		}
		g.cancel, g.phase, g.code = nil, githubIdle, githubapi.DeviceCode{}
		if err != nil {
			g.err = githubFailure(a.language(), err)
			g.mu.Unlock()
			return
		}
		g.issueSession++
		g.token, g.login, g.connected = token, login, true
		g.mu.Unlock()
		a.refreshGitHubAccountPanels()
	}
}

// githubFailure is the text a failed sign-in shows; a cancelled one shows nothing.
func githubFailure(language i18n.Language, err error) string {
	switch {
	case err == nil:
		return ""
	case err == context.Canceled:
		return ""
	case err == githubapi.ErrDeviceExpired:
		return i18n.Shared(language, "desktop.github.expired")
	case err == githubapi.ErrDeviceDenied:
		return i18n.Shared(language, "desktop.github.denied")
	}
	return i18n.SharedFormat(language, "desktop.github.failed", map[string]string{"reason": err.Error()})
}

// cancelGitHubSignIn stops the sign-in in progress.
func (a *App) cancelGitHubSignIn() {
	g := a.github
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.cancel != nil {
		g.cancel()
	}
	g.gen++
	g.cancel, g.phase, g.code = nil, githubIdle, githubapi.DeviceCode{}
}

// signOutGitHub removes the stored token and forgets the account.
func (a *App) signOutGitHub() {
	a.cancelGitHubAccount()
	a.performed("github.signOut", surfaceButton)
	secrets := a.githubSecrets()
	g := a.github
	g.mu.Lock()
	g.issueSession++
	g.token, g.login, g.connected, g.err = "", "", false, ""
	g.mu.Unlock()
	a.refreshGitHubAccountPanels()
	a.background(nil, githubAccountTimeout, func(ctx context.Context) func(*App) {
		err := secrets.Delete(ctx, githubCredentialPlugin, githubCredentialKey)
		return func(a *App) {
			if err != nil {
				a.operationFailed("github_sign_out", err)
				a.notifyError(i18n.SharedFormat(a.language(), "desktop.github.signOutFailed", map[string]string{"reason": err.Error()}))
			}
		}
	})
}

// githubSnapshot is what the settings page shows of the account.
type githubSnapshot struct {
	available       bool
	connected       bool
	login           string
	phase           githubPhase
	userCode        string
	verificationURI string
	err             string
}

// githubAccountSnapshot copies the account for a paint. Sign-in is available when the kernel plans
// GitHub requests; githubAPI takes the account's lock itself, so it is asked first.
func (a *App) githubAccountSnapshot() githubSnapshot {
	available := a.githubAPI() != nil
	g := a.github
	g.mu.Lock()
	defer g.mu.Unlock()
	return githubSnapshot{
		available:       available,
		connected:       g.connected,
		login:           g.login,
		phase:           g.phase,
		userCode:        g.code.UserCode,
		verificationURI: g.code.VerificationURI,
		err:             g.err,
	}
}

// githubSettings is the GitHub account the Git page of the settings window drives.
// The window calls it on its own thread, so every action is posted to the window's.
func (a *App) githubSettings() *settingswindow.GitHubAccount {
	return &settingswindow.GitHubAccount{
		Snapshot: func() settingswindow.GitHubState {
			s := a.githubAccountSnapshot()
			return settingswindow.GitHubState{
				Available:       s.available,
				Connected:       s.connected,
				Login:           s.login,
				Starting:        s.phase == githubStarting,
				Waiting:         s.phase == githubWaiting,
				Validating:      s.phase == githubValidating,
				UserCode:        s.userCode,
				VerificationURI: s.verificationURI,
				Error:           s.err,
			}
		},
		SignIn:      func() { a.post(func(a *App) { a.startGitHubSignIn() }) },
		Cancel:      func() { a.post(func(a *App) { a.cancelGitHubSignIn() }) },
		SignOut:     func() { a.post(func(a *App) { a.signOutGitHub() }) },
		InboxColors: a.githubInboxColorSettings(),
	}
}
