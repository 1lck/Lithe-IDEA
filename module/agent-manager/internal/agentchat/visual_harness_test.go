//go:build vivahead && lithevisual

package agentchat

import (
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
)

// newVisualHarness opens a window that is rendered as on screen, for screenshots.
func newVisualHarness(t *testing.T, options windowOptions) (*harness, *headless.Session) {
	t.Helper()
	options, session := onScreen(options)
	h := newHarness(t, options)
	return h, session()
}

// onScreen makes the window options open one rendered as on screen, which session returns once
// it is open.
func onScreen(options windowOptions) (_ windowOptions, session func() *headless.Session) {
	var opened *headless.Session
	options.open = func(config app.Config) (*app.Driver, func(), error) {
		var err error
		opened, err = headless.Open(config, nil, headless.Options{})
		if err != nil {
			return nil, nil, err
		}
		return opened.Driver(), opened.Close, nil
	}
	return options, func() *headless.Session { return opened }
}
