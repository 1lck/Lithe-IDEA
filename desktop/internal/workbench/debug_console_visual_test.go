package workbench

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/buildprocess"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
)

// debugConsoleVisualOutput is what a paused Java session prints: long lines past the panel's
// width, a stack trace, colors and a web address.
const debugConsoleVisualOutput = "Listening for transport dt_socket at address: 5005\n" +
	"JVM version 26.0.2.1 (OpenJDK 64-Bit Server VM, mixed mode, sharing), protocol 26.0\n" +
	"VM Started: the debuggee waits at its first instruction\n" +
	"\x1b[32mINFO\x1b[m  Tomcat started on http://localhost:8080/ with context path '/'\n" +
	"Set deferred breakpoint com.example.demo.web.HelloController:25\n" +
	"Breakpoint hit: \"thread=http-nio-8080-exec-1\", com.example.demo.web.HelloController.hello(), line=25 bci=11 (the debuggee is paused until it resumes)\n" +
	"\x1b[33m6 frames of the JDK's reflection machinery are not shown; reflect off shows them.\x1b[m\n" +
	"com.example.demo.web.HelloController.hello (HelloController.java:25) -> /workspace/demo/src/main/java/com/example/demo/web/HelloController.java\n" +
	"org.springframework.web.method.support.InvocableHandlerMethod.doInvoke (InvocableHandlerMethod.java:258) -> spring-web-6.2.jar\n" +
	"org.springframework.web.method.support.InvocableHandlerMethod.invokeForRequest (InvocableHandlerMethod.java:191) -> spring-web-6.2.jar\n"

// TestVisualDebugConsole captures the Debug window's Console tab with long lines scrolling
// sideways, the same lines soft-wrapped, and the console after Clear, in dark zh-Hans and light
// en looks.
func TestVisualDebugConsole(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, look := range []struct{ theme, language string }{{"dark", "zh-Hans"}, {"light", "en"}} {
		t.Run(look.theme, func(t *testing.T) {
			root := t.TempDir()
			if err := os.WriteFile(filepath.Join(root, "debug.marker"), []byte("debug\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			opts := debugFixtureOptions(t, debugFixtureManifest)
			opts.Languages = []string{look.language}
			if err := opts.Store.Save(settingsFile, settings{Theme: themeChoice(look.theme), Language: look.language, DisableAutoSave: true}); err != nil {
				t.Fatal(err)
			}
			var session *headless.Session
			h := newHarnessWithDriver(t, opts, func(config app.Config) (*app.Driver, func(), error) {
				config.Width, config.Height = 1280, 800
				var err error
				session, err = headless.Open(config, nil, headless.Options{})
				if err != nil {
					return nil, nil, err
				}
				return session.Driver(), session.Close, nil
			})
			p := openDebugPanel(t, h, root)
			defer releaseLaunchedDebug(h, p)
			h.clickNamed(h.app.text.Debug.Start)
			awaitStateWithin(t, h, 30*time.Second, "the paused debuggee", func() bool {
				if p.debug.failure != "" {
					t.Fatalf("debug start failed: %s", p.debug.failure)
				}
				return p.debug.state == "paused"
			})
			p.debug.section = debugSectionConsole
			p.debug.console.clear()
			h.app.deliverDebugProcessOutput(p, p.debug.activeSession(), buildprocess.Stdout, debugConsoleVisualOutput)
			awaitStateWithin(t, h, 10*time.Second, "the output in the console", func() bool {
				return strings.Contains(debugConsoleText(p), "invokeForRequest")
			})
			shot := func(name string) {
				t.Helper()
				// Away from the buttons, so no tooltip covers the console.
				if err := h.driver.Move(600, 300); err != nil {
					t.Fatal(err)
				}
				for range 6 {
					h.settle()
				}
				h.settleChain()
				if err := session.Screenshot(filepath.Join(out, "debug-console-"+name+"-"+look.theme+".png")); err != nil {
					t.Fatal(err)
				}
			}
			h.app.runWrap = false
			shot("nowrap")
			h.clickNamed(h.shared("git.console.wrap"))
			shot("wrap")
			h.clickNamed(h.shared("git.console.clear"))
			shot("cleared")
		})
	}
}
