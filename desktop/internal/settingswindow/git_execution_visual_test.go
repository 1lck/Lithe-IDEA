//go:build vivahead && lithevisual

package settingswindow

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
)

type visualGitExecutionSource struct{}

func (visualGitExecutionSource) Inspect(_ context.Context, scope core.GitIdentityScope) (GitExecutionSnapshot, error) {
	fields := []core.GitExecutionField{
		{Key: "fetch.prune", Choices: []string{"true", "false"}, ConfiguredValues: []string{"true"}},
		{Key: "fetch.prunetags", Choices: []string{"true", "false"}},
		{Key: "fetch.recursesubmodules", Choices: []string{"false", "true", "on-demand"}, ConfiguredValues: []string{"on-demand"}},
		{Key: "pull.rebase", Choices: []string{"false", "true", "merges"}},
		{Key: "pull.ff", Choices: []string{"true", "false", "only"}, ConfiguredValues: []string{"only"}},
		{Key: "push.default", Choices: []string{"simple", "current", "upstream", "matching", "nothing"}},
		{Key: "credential.usehttppath", Choices: []string{"true", "false"}},
		{Key: "lithe.fetch.prune", Choices: []string{"true", "false"}},
		{Key: "lithe.fetch.submodules", Choices: []string{"inherit", "no", "onDemand", "yes"}},
		{Key: "lithe.fetch.tags", Choices: []string{"inherit", "all", "none", "prune"}},
	}
	state := core.GitExecutionState{Scope: scope, Fields: fields, FetchOptions: &core.GitFetchOptions{Prune: true, Submodules: core.GitFetchSubmodulesInherit, Tags: core.GitFetchTagsInherit}, FetchSources: map[string]core.GitExecutionSource{
		"prune": {Scope: "application"}, "submodules": {Scope: "application"}, "tags": {Scope: "application"},
	}}
	state.ResolvedFetchBehavior = &struct {
		Tags core.GitResolvedTagBehavior `json:"tags"`
	}{Tags: core.GitResolvedTagBehavior{Value: "reachable", Basis: "git"}}
	for _, field := range fields {
		if len(field.ConfiguredValues) != 0 {
			state.Entries = append(state.Entries, core.GitExecutionEntry{Key: field.Key, Value: field.ConfiguredValues[0], Effective: true, Scope: "local", Origin: "file:/Users/dev/Lithe-IDEA/.git/config"})
		}
	}
	return GitExecutionSnapshot{Policy: state, Target: GitExecutionTarget{Root: "/Users/dev/Lithe-IDEA", File: "/Users/dev/Lithe-IDEA/.git/config", IsRepository: true}}, nil
}
func (visualGitExecutionSource) Configure(context.Context, GitExecutionTarget, core.GitExecutionConfigureRequest) (GitExecutionSnapshot, error) {
	panic("visual capture must remain read-only")
}

func TestVisualGitExecutionAndGitHubSettings(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, look := range []struct {
		name, theme   string
		language      i18n.Language
		width, height int
	}{
		{"dark-zh", "dark", i18n.Chinese, 1270, 900},
		{"light-en", "light", i18n.English, 1270, 900},
		{"narrow-en", "light", i18n.English, 900, 668},
	} {
		for _, scene := range []struct {
			name    string
			page    pageID
			account GitHubState
			scroll  bool
		}{
			{name: "execution", page: pageGit},
			{name: "execution-bottom", page: pageGit, scroll: true},
			{name: "github-disconnected", page: pageGitHub, account: GitHubState{Available: true}},
			{name: "github-connected", page: pageGitHub, account: GitHubState{Available: true, Connected: true, Login: "test-account"}},
			{name: "github-device", page: pageGitHub, account: GitHubState{Available: true, Waiting: true, UserCode: "ABCD-EFGH", VerificationURI: "https://github.com/login/device"}},
			{name: "github-working", page: pageGitHub, account: GitHubState{Available: true, Validating: true}},
			{name: "github-error", page: pageGitHub, account: GitHubState{Available: true, Error: "upstream: authentication request failed"}},
		} {
			t.Run(scene.name+"-"+look.name, func(t *testing.T) {
				language := look.language
				w := newWindow(NewController(Options{
					Text: func() *i18n.Messages { return i18n.For(language) }, Language: func() i18n.Language { return language }, SystemLanguage: language,
					SystemDark: func() bool { return look.theme == "dark" }, GitExecution: visualGitExecutionSource{},
					GitHub: &GitHubAccount{
						Snapshot: func() GitHubState { return scene.account }, SignIn: func() {}, SignOut: func() {}, Cancel: func() {},
						InboxColors: &GitHubInboxColors{
							Snapshot: func() []GitHubStatusColor {
								return []GitHubStatusColor{
									{Status: "reviewRequested", DefaultHex: "#e5484d"},
									{Status: "reReviewRequested", DefaultHex: "#e8710a"},
									{Status: "waitingForAuthor", DefaultHex: "#c99a00"},
									{Status: "updatedSinceReview", DefaultHex: "#3574f0"},
									{Status: "reviewed", DefaultHex: "#2e9e4f"},
									{Status: "draft", DefaultHex: "#7a7f8a"},
									{Status: "open", DefaultHex: "#2e9e4f"},
								}
							},
							Set: func(string, string) {}, Reset: func() {},
						},
					}, OpenURL: func(string) {},
				}), Values{Language: language.Code(), Theme: look.theme})
				w.sess.page, w.sess.open[pageVersionControl], w.sess.open[pageAppearance] = scene.page, true, false
				config := w.config()
				config.Width, config.Height = look.width, look.height
				session, err := headless.Open(config, nil, headless.Options{})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(session.Close)
				d := &windowDriver{t: t, w: w, driver: session.Driver()}
				if scene.page == pageGit {
					waitGitIdentity(t, d, func() bool { return w.gitExecution.ready && !w.gitExecution.busy })
				}
				if scene.scroll {
					if err := d.driver.Scroll(gfx.ScrollEvent{X: 700, Y: 400, DeltaY: 450, Precise: true}); err != nil {
						t.Fatal(err)
					}
				}
				d.pump()
				if err := session.Screenshot(filepath.Join(out, scene.name+"-"+look.name+".png")); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}
