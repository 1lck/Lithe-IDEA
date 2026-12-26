package settingswindow

import (
	"context"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

func defaultWorkbenchPreferences(t *testing.T) core.WorkbenchPreferences {
	t.Helper()
	prefs, err := core.NewClient().ResolveWorkbenchPreferences(context.Background(), core.StoredWorkbenchPreferences{})
	if err != nil {
		t.Fatal(err)
	}
	return prefs
}
