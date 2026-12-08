//go:build vivahead && lithevisual

package workbench

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
)

// TestVisualDefaultFoldingImports shows a Java-shaped file after its server's first folding
// ranges arrived with the default preferences: the import block folded, the class and its
// methods open.
func TestVisualDefaultFoldingImports(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, look := range []struct{ theme, language string }{{"dark", "zh-Hans"}, {"light", "en"}} {
		t.Run(look.theme, func(t *testing.T) {
			visualDefaultFoldingImports(t, out, look.theme, look.language)
		})
	}
}

func visualDefaultFoldingImports(t *testing.T, out, theme, language string) {
	t.Helper()
	const source = `package demo.orders;

import java.time.Instant;
import java.util.ArrayList;
import java.util.List;
import java.util.Map;
import java.util.Objects;
import java.util.concurrent.ConcurrentHashMap;

public class OrderBook {
    private final Map<String, List<Order>> byCustomer = new ConcurrentHashMap<>();

    public void add(Order order) {
        Objects.requireNonNull(order);
        byCustomer.computeIfAbsent(order.customer(), key -> new ArrayList<>()).add(order);
    }

    public List<Order> since(String customer, Instant from) {
        List<Order> result = new ArrayList<>();
        for (Order order : byCustomer.getOrDefault(customer, List.of())) {
            if (!order.placed().isBefore(from)) {
                result.add(order);
            }
        }
        return result;
    }
}
`
	ranges := []core.FoldingRange{
		{StartLine: 2, EndLine: 7, Kind: "imports"},
		{StartLine: 9, EndLine: 27},
		{StartLine: 12, EndLine: 15},
		{StartLine: 17, EndLine: 26},
		{StartLine: 19, EndLine: 24},
		{StartLine: 20, EndLine: 23},
	}
	prefs := store.At(t.TempDir())
	if err := prefs.Save(settingsFile, settings{Theme: themeChoice(theme), Language: language, DisableAutoSave: true}); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(t.TempDir(), "DefaultFolding")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	filePath := filepath.Join(root, "OrderBook.java")
	if err := os.WriteFile(filePath, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	var session *headless.Session
	h := newHarnessWithDriver(t, Options{Kernel: &testKernel{Client: core.NewClient()}, Store: prefs, Languages: []string{language}}, func(config app.Config) (*app.Driver, func(), error) {
		config.Width, config.Height = 960, 560
		var err error
		session, err = headless.Open(config, nil, headless.Options{})
		if err != nil {
			return nil, nil, err
		}
		return session.Driver(), session.Close, nil
	})
	h.open(root)
	p := h.app.project
	h.app.openFile(p, filePath)
	h.settle()
	d := documentNamed(p, "OrderBook.java")
	if d == nil {
		t.Fatal("OrderBook.java did not open")
	}
	h.app.post(func(a *App) {
		a.editorPreferences = core.EditorPreferences{FoldImportsByDefault: true}
		// The ranges arrive as a language server's first answer would.
		revision := d.view.Revision()
		setDocumentFoldRanges(d, ranges)
		a.startDefaultFolds(p, d, ranges, revision)
	})
	h.settleUntil("the import block folded", func() bool { return d.view.Folded(2) })
	if d.view.Folded(9) || d.view.Folded(12) || d.view.Folded(17) {
		t.Fatal("default preferences folded more than the imports")
	}
	if err := session.Screenshot(filepath.Join(out, "default-folding-imports-"+theme+".png")); err != nil {
		t.Fatal(err)
	}
}
