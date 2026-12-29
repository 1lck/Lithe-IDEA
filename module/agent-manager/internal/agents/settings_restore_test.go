package agents

import (
	"slices"
	"testing"
)

func setting(id, current string, values ...string) ConfigOption {
	option := ConfigOption{ID: id, Name: "Name of " + id, CurrentValue: current}
	for _, value := range values {
		option.Options = append(option.Options, ConfigValue{Value: value, Name: value})
	}
	return option
}

// A model changes which efforts there are, so the effort is set only after the agent reported
// what the model brought; a setting that already has its value is left alone.
func TestSettingsRestoreGoesOneReportAtATime(t *testing.T) {
	restore := NewSettingsRestore([]ConfigOption{
		setting("model", "large", "small", "large"),
		setting("effort", "high", "low", "high"),
		setting("mode", "ask", "ask", "auto"),
	})
	reported := []ConfigOption{setting("model", "small", "small", "large"), setting("effort", "low", "low"), setting("mode", "ask", "ask", "auto")}
	if id, value, ok := restore.Next(reported); !ok || id != "model" || value != "large" {
		t.Fatalf("first step = %q %q %v, want the model", id, value, ok)
	}
	reported = []ConfigOption{setting("model", "large", "small", "large"), setting("effort", "low", "low", "high"), setting("mode", "ask", "ask", "auto")}
	if id, value, ok := restore.Next(reported); !ok || id != "effort" || value != "high" {
		t.Fatalf("second step = %q %q %v, want the effort", id, value, ok)
	}
	reported[1].CurrentValue = "high"
	if id, _, ok := restore.Next(reported); ok {
		t.Fatalf("set %q although every setting is back", id)
	}
	if lost := restore.Lost(reported); len(lost) != 0 {
		t.Fatalf("lost = %v, want none", lost)
	}
}

// A value the agent no longer offers, or does not take, is lost and not sent again and again.
func TestSettingsRestoreNamesWhatIsLost(t *testing.T) {
	restore := NewSettingsRestore([]ConfigOption{setting("model", "retired", "retired"), setting("mode", "ask", "ask", "auto")})
	reported := []ConfigOption{setting("model", "current", "current"), setting("mode", "auto", "ask", "auto")}
	if id, _, ok := restore.Next(reported); !ok || id != "mode" {
		t.Fatalf("step = %q %v, want the mode, as the model is not offered", id, ok)
	}
	if id, _, ok := restore.Next(reported); ok {
		t.Fatalf("set %q again although the agent did not take it", id)
	}
	if lost := restore.Lost(reported); !slices.Equal(lost, []string{"Name of model", "Name of mode"}) {
		t.Fatalf("lost = %v", lost)
	}
	restore.Want("mode", "Name of mode", "auto")
	if lost := restore.Lost(reported); !slices.Equal(lost, []string{"Name of model"}) {
		t.Fatalf("lost after the user's pick = %v", lost)
	}
}
