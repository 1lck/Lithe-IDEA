package main

import (
	"math"
	"strconv"
	"strings"
)

type settingsFont struct {
	Family      string  `json:"family"`
	Size        int     `json:"size"`
	Weight      int     `json:"weight"`
	LineSpacing float32 `json:"lineSpacing"`
	Ligatures   bool    `json:"ligatures"`
}

type fontSettings struct {
	Font                 settingsFont `json:"font"`
	FontsLoaded          bool         `json:"fontsLoaded"`
	FontFamilies         []string     `json:"fontFamilies"`
	FontPage             int          `json:"fontPage"`
	FontPages            int          `json:"fontPages"`
	FontAutoLabel        string       `json:"fontAutoLabel"`
	FontMissingLabel     string       `json:"fontMissingLabel"`
	FontSpacingAutoLabel string       `json:"fontSpacingAutoLabel"`
}

type fontEvents struct {
	familyChanged, sizeChanged, spacingChanged    bool
	familyIndex, sizeIndex, spacingIndex          int
	pageDelta                                     int
	ligaturesChanged, ligaturesOn                 bool
	weightChanged, weightFocused, weightSubmitted bool
	weight                                        string
}

// Keep an in-flight number independent of the other cards, including when
// the host sends back the asynchronous list of installed font families.
type weightField struct {
	text              string
	editing, syncText bool
}

func (w *weightField) configure(weight, previous int) {
	if !w.editing || weight != previous {
		w.text, w.editing, w.syncText = strconv.Itoa(weight), false, true
	}
}

const (
	minFontSize      = 6
	maxFontSize      = 72
	minSpacingTenths = 10
	maxSpacingTenths = 30
	maxFontChoices   = 256
)

var sizeLabels = func() []string {
	out := make([]string, maxFontSize-minFontSize+1)
	for i := range out {
		out[i] = strconv.Itoa(i + minFontSize)
	}
	return out
}()

var spacingLabels = func() []string {
	out := make([]string, maxSpacingTenths-minSpacingTenths+1)
	for i := range out {
		out[i] = strconv.FormatFloat(float64(i+minSpacingTenths)/10, 'f', 1, 64)
	}
	return out
}()

func spacingIndex(value float32) int {
	if value == 0 {
		return 0
	}
	return int(math.Round(float64(value)*10)) - minSpacingTenths + 1
}

func (c fontSettings) valid() bool {
	if len(c.FontFamilies) == 0 {
		return true
	}
	f := c.Font
	return len(c.FontFamilies) <= maxFontChoices && c.FontFamilies[0] == "" &&
		f.Size >= minFontSize && f.Size <= maxFontSize && f.Weight >= 100 && f.Weight <= 900 &&
		(f.LineSpacing == 0 || f.LineSpacing >= 1 && f.LineSpacing <= 3)
}

func (s *settingsSession) applyFontEvents(ev fontEvents, patch *settingsPatch) {
	c := &s.cfg.fontSettings
	if len(c.FontFamilies) == 0 {
		return
	}
	f := c.Font
	if ev.pageDelta != 0 && c.FontsLoaded {
		if next := c.FontPage + ev.pageDelta; next >= 0 && next < c.FontPages {
			patch.FontPage = &next
		}
	}
	if ev.familyChanged && c.FontsLoaded && ev.familyIndex >= 0 && ev.familyIndex < len(c.FontFamilies) {
		f.Family = c.FontFamilies[ev.familyIndex]
	}
	if ev.sizeChanged && ev.sizeIndex >= 0 && ev.sizeIndex < len(sizeLabels) {
		f.Size = minFontSize + ev.sizeIndex
	}
	if ev.spacingChanged && ev.spacingIndex >= 0 && ev.spacingIndex <= len(spacingLabels) {
		f.LineSpacing = 0
		if ev.spacingIndex > 0 {
			f.LineSpacing = float32(minSpacingTenths+ev.spacingIndex-1) / 10
		}
	}
	if ev.ligaturesChanged {
		f.Ligatures = ev.ligaturesOn
	}
	w := &s.weightField
	w.syncText = false
	if ev.weightChanged {
		w.text, w.editing = ev.weight, true
	}
	if ev.weightSubmitted || (w.editing && !ev.weightFocused) {
		if n, err := strconv.Atoi(strings.TrimSpace(w.text)); err == nil && n >= 100 && n <= 900 {
			f.Weight = n
		}
		w.editing = false
		w.configure(f.Weight, c.Font.Weight)
	}
	if f != c.Font {
		c.Font, patch.Font = f, &f
	}
}
