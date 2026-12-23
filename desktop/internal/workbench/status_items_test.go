package workbench

import (
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
)

func TestToggleLineEndingNormalizesLoneCRAndForcesFullLSPSync(t *testing.T) {
	cases := []struct {
		name         string
		initial      string
		wantFirst    string
		wantSecond   string
		wantFullSync bool
	}{
		{
			name:         "lone CR only toggles to CRLF then LF",
			initial:      "a\rb\rc",
			wantFirst:    "a\r\nb\r\nc",
			wantSecond:   "a\nb\nc",
			wantFullSync: true,
		},
		{
			name:         "lone CR before LF normalizes all breaks to CRLF then LF",
			initial:      "a\rb\nc",
			wantFirst:    "a\r\nb\r\nc",
			wantSecond:   "a\nb\nc",
			wantFullSync: true,
		},
		{
			name:         "CRLF before lone CR normalizes all breaks to LF then CRLF",
			initial:      "a\r\nb\rc",
			wantFirst:    "a\nb\nc",
			wantSecond:   "a\r\nb\r\nc",
			wantFullSync: true,
		},
		{
			name:         "trailing lone CR converts to CRLF then LF",
			initial:      "a\r",
			wantFirst:    "a\r\n",
			wantSecond:   "a\n",
			wantFullSync: true,
		},
		{
			name:         "LF keeps incremental sync",
			initial:      "a\nb",
			wantFirst:    "a\r\nb",
			wantSecond:   "a\nb",
			wantFullSync: false,
		},
		{
			name:         "CRLF keeps incremental sync",
			initial:      "a\r\nb",
			wantFirst:    "a\nb",
			wantSecond:   "a\r\nb",
			wantFullSync: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, &testKernel{Client: core.NewClient()})
			_, d := openNote(t, h, tc.initial)
			service, err := pluginservice.Open(&testKernel{Client: core.NewClient()}, h.store, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			h.app.plugins = service
			d.sync.full = false
			d.sync.pending = []core.PluginTextChange{{Text: "stale"}}

			h.app.toggleLineEnding(d)
			if got := d.view.TextSnapshot().String(); got != tc.wantFirst {
				t.Fatalf("after first toggle text = %q, want %q", got, tc.wantFirst)
			}
			if tc.wantFullSync {
				if !d.sync.full || len(d.sync.pending) != 0 {
					t.Fatalf("sync state after lone-CR toggle = full:%v pending:%d, want full:true pending:0", d.sync.full, len(d.sync.pending))
				}
			} else if d.sync.full || len(d.sync.pending) != 2 {
				t.Fatalf("sync state after %s toggle = full:%v pending:%d, want full:false pending:2", tc.name, d.sync.full, len(d.sync.pending))
			}

			h.app.toggleLineEnding(d)
			if got := d.view.TextSnapshot().String(); got != tc.wantSecond {
				t.Fatalf("after second toggle text = %q, want %q", got, tc.wantSecond)
			}
		})
	}
}
