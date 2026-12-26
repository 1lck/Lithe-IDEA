package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"alma-herdr/core"
	"alma-herdr/hc"
	"alma-herdr/hc/hctest"
	"alma-herdr/transcript"
)

// models answers Claude and Codex in place of their services, with "pong" and
// the number of the answer, and keeps what they asked.
type models struct {
	*httptest.Server
	mu    sync.Mutex
	asked []string
}

func newModels(t *testing.T) *models {
	m := &models{}
	event := func(w io.Writer, v map[string]any) {
		raw, _ := json.Marshal(v)
		_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", v["type"], raw)
	}
	answer := func(r *http.Request) string {
		body, _ := io.ReadAll(r.Body)
		m.mu.Lock()
		defer m.mu.Unlock()
		m.asked = append(m.asked, string(body))
		return fmt.Sprintf("pong_%d", len(m.asked))
	}
	type o = map[string]any
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/messages", func(w http.ResponseWriter, r *http.Request) {
		text := answer(r)
		w.Header().Set("Content-Type", "text/event-stream")
		event(w, o{"type": "message_start", "message": o{"id": "msg_" + text, "type": "message", "role": "assistant", "model": "claude-test",
			"content": []any{}, "stop_reason": nil, "stop_sequence": nil, "usage": o{"input_tokens": 1, "output_tokens": 1}}})
		event(w, o{"type": "content_block_start", "index": 0, "content_block": o{"type": "text", "text": ""}})
		event(w, o{"type": "content_block_delta", "index": 0, "delta": o{"type": "text_delta", "text": text}})
		event(w, o{"type": "content_block_stop", "index": 0})
		event(w, o{"type": "message_delta", "delta": o{"stop_reason": "end_turn", "stop_sequence": nil}, "usage": o{"output_tokens": 2}})
		event(w, o{"type": "message_stop"})
	})
	mux.HandleFunc("POST /v1/responses", func(w http.ResponseWriter, r *http.Request) {
		text := answer(r)
		w.Header().Set("Content-Type", "text/event-stream")
		event(w, o{"type": "response.created", "response": o{"id": "resp_" + text}})
		event(w, o{"type": "response.output_item.done", "output_index": 0, "item": o{"type": "message", "role": "assistant", "id": "msg_" + text,
			"content": []any{o{"type": "output_text", "text": text}}}})
		event(w, o{"type": "response.completed", "response": o{"id": "resp_" + text, "usage": o{"input_tokens": 1, "output_tokens": 1, "total_tokens": 2}}})
	})
	m.Server = httptest.NewServer(mux)
	t.Cleanup(m.Close)
	return m
}

func (m *models) got(text string) bool {
	quoted, _ := json.Marshal(text)
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, asked := range m.asked {
		if strings.Contains(asked, strings.Trim(string(quoted), `"`)) {
			return true
		}
	}
	return false
}

// cliHome is a folder that what the CLIs leave running may use a little longer
// than the test lasts.
func cliHome(t *testing.T) string {
	dir, err := os.MkdirTemp("", "herdr-cli")
	if err != nil {
		t.Fatal(err)
	}
	if dir, err = filepath.EvalSymlinks(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for end := time.Now().Add(10 * time.Second); ; time.Sleep(200 * time.Millisecond) {
			if err := os.RemoveAll(dir); err == nil || time.Now().After(end) {
				if err != nil {
					t.Log(err)
				}
				return
			}
		}
	})
	return dir
}

// TestConversationWithInstalledCLI talks to the Claude and Codex of this
// computer, with folders of their own and a service that is made up. It needs no
// login and costs nothing. With ALMA_HERDR_TEST_HC=1 they run in the installed
// herdr-core.
func TestConversationWithInstalledCLI(t *testing.T) {
	if os.Getenv("ALMA_HERDR_TEST_CLI") == "" {
		t.Skip("set ALMA_HERDR_TEST_CLI=1 to test with the installed claude and codex")
	}
	var held hc.Dialer
	if os.Getenv("ALMA_HERDR_TEST_HC") != "" {
		held = hctest.Real(t)
	}
	for _, agent := range []core.AgentKind{core.AgentClaude, core.AgentCodex} {
		t.Run(string(agent), func(t *testing.T) {
			t.Parallel()
			home := cliHome(t)
			service := newModels(t)
			cwd := filepath.Join(home, "proj")
			const key = "sk-ant-test-0123456789abcdefghijklmnopqrstuvwxyz"
			for path, text := range map[string]string{
				".claude/.claude.json":      `{"hasCompletedOnboarding":true,"theme":"dark","customApiKeyResponses":{"approved":["` + key[len(key)-20:] + `"],"rejected":[]}}`,
				".claude/commands/greet.md": "Say a warm hello to $ARGUMENTS",
				".codex/config.toml": "model = \"gpt-5.4\"\nmodel_provider = \"test\"\ncheck_for_update_on_startup = false\n[windows]\nsandbox = \"unelevated\"\n[model_providers.test]\nname = \"test\"\nwire_api = \"responses\"\nenv_key = \"ANTHROPIC_API_KEY\"\nbase_url = \"" +
					service.URL + "/v1\"\n",
				"proj/readme.md": "a project",
			} {
				path = filepath.Join(home, filepath.FromSlash(path))
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			b := New(Config{
				Core:            held,
				DiscoverOptions: transcript.DiscoverOptions{HomeDir: home},
				PollInterval:    100 * time.Millisecond,
				KeyGroupPause:   -1,
				SettleDelay:     -1,
			})
			if err := b.Start(context.Background()); err != nil {
				t.Fatal(err)
			}
			defer func() {
				for _, s := range b.Sessions() {
					_ = b.sessions[s.ID].driver.Close()
				}
				_ = b.Close()
			}()

			ctx := context.Background()
			first := "two lines\nin one message"
			sess, err := b.CreateSession(ctx, core.LaunchSpec{Agent: agent, Cwd: cwd, InitialPrompt: first, Env: []string{
				"CLAUDE_CONFIG_DIR=" + filepath.Join(home, ".claude"), "CODEX_HOME=" + filepath.Join(home, ".codex"),
				"ANTHROPIC_BASE_URL=" + service.URL, "ANTHROPIC_API_KEY=" + key, "ANTHROPIC_AUTH_TOKEN=", "DISABLE_AUTOUPDATER=1",
				"CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1", "NO_PROXY=127.0.0.1",
			}})
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if t.Failed() {
					t.Logf("the chat:\n%s\nthe screen:\n%s", texts(b.ChatPage(sess.ID, 0)), strings.Join(b.Terminal(sess.ID).Lines, "\n"))
				}
			}()
			// Both ask first whether they may work in the folder.
			asked := ""
			done := func(what string) {
				t.Helper()
				waitFor(t, what, func() bool {
					now, _ := b.Session(sess.ID)
					if p := now.PendingPrompt; p != nil && fmt.Sprint(p.Options) != asked {
						asked = fmt.Sprint(p.Options)
						yes := slices.IndexFunc(p.Options, func(o core.PromptOption) bool { return strings.HasPrefix(o.Label, "Yes") })
						if err := b.AnswerPrompt(ctx, sess.ID, core.PromptAnswer{OptionIndex: yes}); err != nil {
							t.Fatalf("answer %+v: %v", p.Options, err)
						}
					}
					return now.Status == core.StatusDone && now.PendingPrompt == nil
				})
			}
			answers := 0
			say := func(text, reaches string) {
				t.Helper()
				waitFor(t, "the model to get "+reaches[:20], func() bool { return service.got(reaches) })
				done("the end of its turn")
				answers++
				chat := ""
				waitFor(t, "the answer in the chat", func() bool {
					chat = texts(b.ChatPage(sess.ID, 0))
					return strings.Count(chat, "assistant: pong") >= answers
				})
				if strings.Count(chat, text) != 1 {
					t.Fatalf("want %q once", text)
				}
			}
			done("the end of the first turn")
			say(first, first)

			long := strings.TrimSpace(strings.Repeat("a line of a long message\n", 60))
			if err := b.SendMessage(ctx, sess.ID, long); err != nil {
				t.Fatal(err)
			}
			say(long, long)
			if agent == core.AgentClaude {
				if err := b.SendMessage(ctx, sess.ID, "/greet everyone"); err != nil {
					t.Fatal(err)
				}
				say("/greet everyone", "Say a warm hello to everyone")
			}
		})
	}
}
