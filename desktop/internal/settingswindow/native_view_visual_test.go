//go:build vivahead && lithevisual

package settingswindow

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/headless"
)

func TestVisualNativeInstallReview(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR to capture native install review")
	}
	if err := os.MkdirAll(out, 0755); err != nil {
		t.Fatal(err)
	}
	for _, lang := range []i18n.Language{i18n.English, i18n.Chinese} {
		for _, theme := range []string{"light", "dark"} {
			t.Run(lang.Code()+"-"+theme, func(t *testing.T) {
				w := nativeReviewWindow(Options{Text: func() *i18n.Messages { return i18n.For(lang) }, Language: func() i18n.Language { return lang }, Dark: func() bool { return theme == "dark" }}, Values{Theme: theme, Language: lang.Code()})
				config := w.config()
				config.Width, config.Height = 1100, 740
				session, err := headless.Open(config, nil, headless.Options{})
				if err != nil {
					t.Fatal(err)
				}
				defer session.Close()
				if err := session.Advance(time.Second); err != nil {
					t.Fatal(err)
				}
				if err := session.Screenshot(filepath.Join(out, "native-review-"+lang.Code()+"-"+theme+".png")); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}
