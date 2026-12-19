package workbench

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/ai"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
)

// lithe/host/ai/generate answers a plugin's prompt with the AI provider the user configured:
// the provider's credential goes in the request's header and never in the body the host sends
// to Core, the answer is the text Core decoded, and a provider that fails is reported by its
// class without echoing the prompt or the credential.
func TestWorkflowGenerateAIAnswersWithTheConfiguredProvider(t *testing.T) {
	dir := t.TempDir()
	client := core.NewClient()
	aiKernel := &cliFixtureKernel{Client: ai.NewClient(client), dir: dir}
	h := newHarnessWithOptions(t, Options{Kernel: &gitKernel{Client: client}, AIKernel: aiKernel, Store: newTestDarkStore(t), Languages: []string{"en-US"}})
	h.open(t.TempDir())
	var fail atomic.Bool
	var mu sync.Mutex
	var auth, body string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		mu.Lock()
		auth, body = r.Header.Get("Authorization"), string(data)
		mu.Unlock()
		if fail.Load() {
			http.Error(w, "overloaded", http.StatusServiceUnavailable)
			return
		}
		_, _ = io.WriteString(w, `{"output_text":"The selection sorts the list."}`)
	}))
	defer server.Close()
	config := "model = 'cli-model'\nmodel_provider = 'test'\n[model_providers.test]\nbase_url = '" + server.URL + "/cli'\nrequires_openai_auth = true\n"
	for name, value := range map[string]string{"config.toml": config, "auth.json": `{"OPENAI_API_KEY":"{{SECRET_vhzrpcbz}}"}`} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(value), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	w := pluginWorkbench{app: h.app}
	root := h.app.project.root
	generate := func(prompt string) (string, error) {
		t.Helper()
		return callOnWindow(h, "generate", func(ctx context.Context) (string, error) {
			return w.GenerateAI(ctx, root, pluginservice.AIGenerateRequest{Prompt: prompt, System: "Be brief."})
		})
	}

	text, err := generate("Summarize the selection.")
	if err != nil || text != "The selection sorts the list." {
		t.Fatalf("GenerateAI = %q, %v", text, err)
	}
	mu.Lock()
	sentAuth, sentBody := auth, body
	mu.Unlock()
	if sentAuth != "Bearer {{SECRET_vhzrpcbz}}" || !strings.Contains(sentBody, "Summarize the selection.") || !strings.Contains(sentBody, "Be brief.") || strings.Contains(sentBody, "{{SECRET_vhzrpcbz}}") {
		t.Fatalf("auth=%q body=%s", sentAuth, sentBody)
	}

	fail.Store(true)
	_, err = generate("Summarize the selection.")
	if err == nil || hostErrorCode(err) != pluginservice.CodeFailed {
		t.Fatalf("failing provider = %v (code %q)", err, hostErrorCode(err))
	}
	if strings.Contains(err.Error(), "Summarize the selection.") || strings.Contains(err.Error(), "{{SECRET_vhzrpcbz}}") {
		t.Fatalf("the failure echoed the request: %v", err)
	}
}
