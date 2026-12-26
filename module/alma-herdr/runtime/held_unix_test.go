//go:build unix

package runtime

import (
	"testing"

	"alma-herdr/hc/hctest"
)

func TestHeldTerminal(t *testing.T) { checkHeld(t, hctest.New(t).Dial) }
