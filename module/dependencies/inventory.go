package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

type row struct {
	Name      string `json:"name"`
	Version   string `json:"version"`
	Kind      string `json:"kind"`
	Source    string `json:"source"`
	Ecosystem string `json:"ecosystem"`
	Locked    string `json:"locked"`
	Lookup    string `json:"lookup"`
	Reason    string `json:"reason"`
	Provider  string `json:"provider"`
}

type snapshot struct {
	Rows     []row    `json:"rows"`
	Issue    string   `json:"issue"`
	Warnings []string `json:"warnings"`
	Limited  bool     `json:"limited"`
}

func empty(issue string) snapshot {
	return snapshot{Rows: []row{}, Issue: issue, Warnings: []string{}}
}

func plain(s string, size int) bool {
	return len(s) <= size && utf8.ValidString(s) && !strings.ContainsFunc(s, func(c rune) bool {
		return unicode.IsControl(c) || unicode.In(c, unicode.Bidi_Control) || c == utf8.RuneError
	})
}

func required(s string, size int) bool {
	return plain(s, size) && strings.TrimSpace(s) != ""
}

func (d row) valid() bool {
	return required(d.Name, 1024) && required(d.Version, 1024) && required(d.Kind, 256) &&
		required(d.Source, 1024) && required(d.Ecosystem, 256) && plain(d.Locked, 1024) && plain(d.Reason, 512)
}

func (s *snapshot) warn(message string) {
	if len(s.Warnings) >= 16 {
		s.Limited = true
	} else if required(message, 256) {
		s.Warnings = append(s.Warnings, message)
	}
}

// Core supplies identity, never the provider's inventory or the native view.
func (r *request) providers(id string) (map[string]bool, bool) {
	if !r.ready() {
		return nil, false
	}
	raw, err := r.functions.Providers(id)
	var reply struct {
		Providers []struct {
			PluginID string
			Version  int
		}
	}
	if !r.accept(raw, err) || json.Unmarshal(raw, &reply) != nil || reply.Providers == nil {
		return nil, false
	}
	owners := make(map[string]bool)
	for _, p := range reply.Providers {
		if p.PluginID == pluginID || !required(p.PluginID, 256) {
			continue
		}
		_, duplicate := owners[p.PluginID]
		owners[p.PluginID] = !duplicate && p.Version == 1
	}
	return owners, true
}

type route struct{ owner, lookup string }

// Rebuild the same bounded view on check, including after a backend restart.
// A key binds the whole declaration (including the opaque ID) and generation.
func (r *request) collect(key string) (snapshot, route) {
	var match route
	owners, ok := r.providers(inventory)
	if !ok {
		return empty("unavailable"), match
	}
	var ids []string
	for id, compatible := range owners {
		if compatible {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return empty("noProvider"), match
	}
	slices.Sort(ids)
	data := empty("")
	updates, ok := r.providers(update)
	if !ok {
		data.warn("updateUnavailable")
	}
	// Reserve space for the envelope, issue and 16 JSON-escaped warnings.
	remaining := maxIPC - 32<<10
	success := false
	for i, owner := range ids {
		if i >= maxOwners || len(data.Rows) == maxRows || !r.ready() {
			data.Limited = true
			break
		}
		raw, err := r.invoke(owner, inventory, map[string]any{})
		var page struct {
			Rows     []json.RawMessage
			Issue    string
			Warnings []string
			Limited  bool
		}
		if err != nil || json.Unmarshal(raw, &page) != nil || page.Rows == nil || !plain(page.Issue, 256) {
			data.warn(owner)
			continue
		}
		success = true
		data.Limited = data.Limited || page.Limited
		if page.Issue != "" {
			data.warn(page.Issue)
			// No provider can speak for other plugins or override discovery.
			if len(ids) == 1 && page.Issue != "noProvider" {
				data.Issue = page.Issue
			}
		}
		for _, warning := range page.Warnings {
			data.warn(warning)
		}
		var rows []row
		counts := make(map[string]int)
		for _, encoded := range page.Rows {
			var d row
			if json.Unmarshal(encoded, &d) != nil || !d.valid() {
				data.warn(owner)
				continue
			}
			d.Provider = owner
			counts[d.Lookup]++
			rows = append(rows, d)
		}
		for _, d := range rows {
			if len(data.Rows) == maxRows {
				data.Limited = true
				break
			}
			original := d.Lookup
			if updates[owner] && d.Reason == "" && required(original, 256) && counts[original] == 1 {
				payload, _ := json.Marshal([]any{r.workspace, d})
				hash := sha256.Sum256(payload)
				d.Lookup = hex.EncodeToString(hash[:])
			} else {
				d.Lookup = ""
			}
			encoded, _ := json.Marshal(d)
			if len(encoded)+1 > remaining {
				data.Limited = true
				continue
			}
			remaining -= len(encoded) + 1
			data.Rows = append(data.Rows, d)
			if key != "" && d.Lookup == key {
				return data, route{owner, original}
			}
		}
	}
	if !success {
		data.Issue = "unavailable"
	}
	return data, match
}
