package agents

import "slices"

// SettingsRestore puts the settings of a session that goes on in a new CLI process back to the
// values they had before. A CLI that resumes a session starts it with its own defaults for some
// of them, the permission mode among them, so the caller sends nothing to the agent until every
// setting is back or known to be lost.
//
// A setting can change what another one may take, as a model does with the reasoning effort, so
// they are set one at a time, in the order the agent listed them, and each is compared again with
// what the agent reports after it.
type SettingsRestore struct {
	wanted []wantedSetting
}

type wantedSetting struct {
	id, name, value string
	// tried is set once the value was sent, so one the agent does not take is not sent again.
	tried bool
}

// NewSettingsRestore wants the values options had.
func NewSettingsRestore(options []ConfigOption) *SettingsRestore {
	restore := &SettingsRestore{}
	for _, option := range options {
		if option.CurrentValue != "" {
			restore.wanted = append(restore.wanted, wantedSetting{id: option.ID, name: option.Name, value: option.CurrentValue})
		}
	}
	return restore
}

// Empty reports whether there is nothing to put back.
func (r *SettingsRestore) Empty() bool { return len(r.wanted) == 0 }

// Want replaces the value setting is put back to with one the user picked meanwhile.
func (r *SettingsRestore) Want(setting, name, value string) {
	at := slices.IndexFunc(r.wanted, func(wanted wantedSetting) bool { return wanted.id == setting })
	if at < 0 {
		r.wanted = append(r.wanted, wantedSetting{id: setting, name: name, value: value})
		return
	}
	r.wanted[at].value, r.wanted[at].tried = value, false
}

// Value is the value setting is put back to.
func (r *SettingsRestore) Value(setting string) (string, bool) {
	for _, wanted := range r.wanted {
		if wanted.id == setting {
			return wanted.value, true
		}
	}
	return "", false
}

// Next is the setting to set next, given the settings the agent reported last; ok is false when
// none is left. Call it once for each report.
func (r *SettingsRestore) Next(reported []ConfigOption) (setting, value string, ok bool) {
	for i := range r.wanted {
		wanted := &r.wanted[i]
		if wanted.tried || !wanted.offered(reported) || wanted.inForce(reported) {
			continue
		}
		wanted.tried = true
		return wanted.id, wanted.value, true
	}
	return "", "", false
}

// Lost names the settings that do not have their value in reported.
func (r *SettingsRestore) Lost(reported []ConfigOption) []string {
	var lost []string
	for _, wanted := range r.wanted {
		if !wanted.inForce(reported) {
			lost = append(lost, wanted.name)
		}
	}
	return lost
}

func (w wantedSetting) in(reported []ConfigOption) *ConfigOption {
	at := slices.IndexFunc(reported, func(option ConfigOption) bool { return option.ID == w.id })
	if at < 0 {
		return nil
	}
	return &reported[at]
}

func (w wantedSetting) inForce(reported []ConfigOption) bool {
	option := w.in(reported)
	return option != nil && option.CurrentValue == w.value
}

func (w wantedSetting) offered(reported []ConfigOption) bool {
	option := w.in(reported)
	return option != nil && slices.ContainsFunc(option.Options, func(value ConfigValue) bool { return value.Value == w.value })
}
