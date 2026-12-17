package fontprefs

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"
)

func TestDefaultCoversEveryScopeWithOneFont(t *testing.T) {
	fonts := Default()
	if len(fonts) != 1 || !slices.Equal(fonts[0].Scopes, Scopes) {
		t.Fatalf("Default() = %+v, want one font for %v", fonts, Scopes)
	}
	if !Equal(Normalize(nil), fonts) || !Equal(Normalize([]Font{}), fonts) {
		t.Fatalf("Normalize of an empty list = %+v, want the default", Normalize(nil))
	}
}

func TestNormalizeGivesEveryScopeExactlyOneFont(t *testing.T) {
	fonts := Normalize([]Font{
		{Family: " Menlo ", Size: 200, LineSpacing: 1.44, Scopes: []Scope{Output, Editor, "unknown"}},
		{Family: "Fira Code", Size: 0, LineSpacing: -1, Scopes: []Scope{Editor}},
		{Family: "Ignored", Scopes: nil},
	})
	if len(fonts) != 2 {
		t.Fatalf("Normalize = %+v, want two fonts", fonts)
	}
	first := fonts[0]
	if first.Family != "Menlo" || first.Size != MaxSize || first.LineSpacing != 1.4 || !slices.Equal(first.Scopes, []Scope{Editor, Output}) {
		t.Fatalf("first font = %+v", first)
	}
	// The terminal, which no stored font named, gets a default font of its own, and the
	// second stored font, whose only scope the first took, is dropped.
	second := fonts[1]
	if second.Family != "" || second.Size != DefaultSize || second.LineSpacing != 0 || !slices.Equal(second.Scopes, []Scope{Terminal}) {
		t.Fatalf("second font = %+v", second)
	}
}

func TestNormalizeSortsFontsByTheirFirstScope(t *testing.T) {
	fonts := Normalize([]Font{
		{Family: "B", Scopes: []Scope{Output}},
		{Family: "A", Scopes: []Scope{Terminal, Editor}},
	})
	if fonts[0].Family != "A" || fonts[1].Family != "B" {
		t.Fatalf("Normalize = %+v, want the font with the editor first", fonts)
	}
}

func TestForResolvesAutomaticLineSpacingPerScope(t *testing.T) {
	fonts := []Font{{Family: "JetBrains Mono", Size: 14, Ligatures: true, Scopes: Scopes}}
	for _, scope := range Scopes {
		got := For(fonts, scope)
		if got.Family != "JetBrains Mono" || got.Size != 14 || !got.Ligatures || !got.Auto || got.LineSpacing != AutoLineSpacing(scope) {
			t.Fatalf("For(%s) = %+v", scope, got)
		}
	}
	fonts[0].LineSpacing = 1.6
	if got := For(fonts, Terminal); got.Auto || got.LineSpacing != 1.6 {
		t.Fatalf("For(terminal) with a set spacing = %+v", got)
	}
}

// TestAssignSetsTheScopesGivenAndJoinsTheSameLook: assigning a look to some scopes takes them
// from the font that had them and leaves the others as they were; assigning the look another
// font has joins the two; the values are clamped; no scope or only unknown ones change nothing,
// and the argument is not changed.
func TestAssignSetsTheScopesGivenAndJoinsTheSameLook(t *testing.T) {
	fonts := []Font{{Family: "A", Size: 15, Scopes: Scopes}}

	split := Assign(fonts, []Scope{Output, Editor}, Font{Family: "B", Size: 2, LineSpacing: 9, Ligatures: true, Scopes: []Scope{Terminal}})
	want := []Font{
		{Family: "B", Size: MinSize, LineSpacing: MaxLineSpacing, Ligatures: true, Scopes: []Scope{Editor, Output}},
		{Family: "A", Size: 15, Scopes: []Scope{Terminal}},
	}
	if !reflect.DeepEqual(split, want) {
		t.Fatalf("split = %+v, want %+v", split, want)
	}

	joined := Assign(split, []Scope{Terminal}, split[0])
	if len(joined) != 1 || !slices.Equal(joined[0].Scopes, Scopes) || joined[0].Family != "B" {
		t.Fatalf("assigning the look of the first font to the terminal = %+v, want one font", joined)
	}
	if back := Assign(split, []Scope{Editor, Output}, Font{Family: "A", Size: 15}); !Equal(back, fonts) {
		t.Fatalf("assigning the terminal's look to the others = %+v, want %+v", back, fonts)
	}

	if got := Assign(split, nil, Font{Family: "C"}); !Equal(got, split) {
		t.Fatalf("no scope changed the list: %+v", got)
	}
	if got := Assign(split, []Scope{"unknown"}, Font{Family: "C"}); !Equal(got, split) {
		t.Fatalf("an unknown scope changed the list: %+v", got)
	}
	if len(fonts[0].Scopes) != len(Scopes) || fonts[0].Family != "A" {
		t.Fatalf("Assign changed its argument: %+v", fonts)
	}
}

func TestClampLineSpacingRoundsToAStep(t *testing.T) {
	cases := map[float32]float32{0: 0, -2: 0, 0.5: MinLineSpacing, 1.26: 1.3, 1.24: 1.2, 4: MaxLineSpacing}
	for in, want := range cases {
		if got := ClampLineSpacing(in); got != want {
			t.Fatalf("ClampLineSpacing(%v) = %v, want %v", in, got, want)
		}
	}
}

func TestFontsRoundTripThroughJSON(t *testing.T) {
	fonts := Assign(Default(), []Scope{Terminal}, Font{Family: "Menlo", Size: DefaultSize, LineSpacing: 1.2})
	data, err := json.Marshal(fonts)
	if err != nil {
		t.Fatal(err)
	}
	var back []Font
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	if !Equal(back, fonts) {
		t.Fatalf("round trip = %+v, want %+v (json %s)", back, fonts, data)
	}
}

// TestFontWeightIsClampedResolvedAndPartOfTheLook covers the font weight: an unknown weight
// is the regular face, every known weight survives normalization and For, and two fonts
// whose weights differ are different looks that do not join.
func TestFontWeightIsClampedResolvedAndPartOfTheLook(t *testing.T) {
	if got := ClampWeight(Weight(901)); got != WeightRegular {
		t.Fatalf("ClampWeight(901) = %d, want regular", got)
	}
	for weight, value := range map[Weight]float32{
		WeightRegular:  0,
		WeightMedium:   0.15,
		WeightSemibold: 0.23,
		WeightBold:     0.40,
	} {
		if got := ClampWeight(weight); got != weight {
			t.Errorf("ClampWeight(%d) = %d", weight, got)
		}
		if got := weight.Value(); got != value {
			t.Errorf("%d.Value() = %v, want %v", weight, got, value)
		}
	}
	fonts := Normalize([]Font{
		{Family: "Menlo", Weight: 99, Scopes: []Scope{Editor}},
		{Family: "Menlo", Weight: WeightSemibold, Scopes: []Scope{Terminal}},
		{Family: "Menlo", Weight: WeightSemibold, Scopes: []Scope{Output}},
	})
	if len(fonts) != 3 || fonts[0].Weight != WeightRegular || fonts[1].Weight != WeightSemibold || fonts[2].Weight != WeightSemibold {
		t.Fatalf("normalized weights = %+v, want regular and then semibold", fonts)
	}
	if got := For([]Font{{Weight: WeightBold, Scopes: Scopes}}, Editor).Weight; got != WeightBold {
		t.Fatalf("For(editor).Weight = %d, want bold", got)
	}
	if SameLook(Font{Weight: WeightBold}, Font{}) {
		t.Fatal("regular and bold compare as the same look")
	}
	joined := Assign([]Font{{Weight: WeightBold, Scopes: Scopes}}, []Scope{Terminal}, Font{Weight: WeightMedium})
	if len(joined) != 2 {
		t.Fatalf("Assign with another weight joined the fonts: %+v", joined)
	}
}

func TestFontWeightNumericAndLegacyJSON(t *testing.T) {
	for raw, want := range map[string]int{
		`""`: 400, `"regular"`: 400, `"medium"`: 500, `"semibold"`: 600, `"bold"`: 700,
		`"black"`: 400, "99": 400, "901": 400, "450.5": 400, "null": 400,
		"100": 100, "450": 450, "900": 900,
	} {
		var f Font
		if err := json.Unmarshal([]byte(`{"weight":`+raw+`,"size":15}`), &f); err != nil || f.Weight.Number() != want || f.Size != 15 {
			t.Fatalf("weight %s: %+v, %v; want %d", raw, f, err, want)
		}
	}
	for w := Weight(100); w <= 900; w++ {
		data, err := json.Marshal(Font{Weight: w, Scopes: Scopes})
		var back Font
		if err != nil || json.Unmarshal(data, &back) != nil || For([]Font{back}, Editor).Weight.Number() != int(w) {
			t.Fatalf("weight %d did not round trip: %s, %v", w, data, err)
		}
		if w > 100 && w.Value() <= (w-1).Value() {
			t.Fatalf("non-increasing style weight at %d", w)
		}
	}
}
