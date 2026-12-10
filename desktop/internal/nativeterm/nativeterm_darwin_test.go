package nativeterm

import (
	"encoding/base64"
	"fmt"
	"html"
	"strconv"
	"strings"
	"testing"
)

var terminalANSIKeys = [16]string{
	"ANSIBlackColor", "ANSIRedColor", "ANSIGreenColor", "ANSIYellowColor",
	"ANSIBlueColor", "ANSIMagentaColor", "ANSICyanColor", "ANSIWhiteColor",
	"ANSIBrightBlackColor", "ANSIBrightRedColor", "ANSIBrightGreenColor", "ANSIBrightYellowColor",
	"ANSIBrightBlueColor", "ANSIBrightMagentaColor", "ANSIBrightCyanColor", "ANSIBrightWhiteColor",
}

func plistDataTag(raw []byte) string {
	return "<data>" + base64.StdEncoding.EncodeToString(raw) + "</data>"
}

// srgbArchive builds an NSKeyedArchiver XML plist for an sRGB NSColor (NSCustomColorSpace NSID=7)
// without a host-dependent ICC profile.
func srgbArchive(r, g, b float64) []byte {
	f := func(v float64) string { return strconv.FormatFloat(v, 'g', 17, 64) }
	components := fmt.Sprintf("%s %s %s 1", f(r), f(g), f(b))
	nsrgb := fmt.Sprintf("%s %s %s\x00", f(r), f(g), f(b))
	xml := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>$archiver</key><string>NSKeyedArchiver</string>
	<key>$objects</key>
	<array>
		<string>$null</string>
		<dict>
			<key>$class</key><dict><key>CF$UID</key><integer>3</integer></dict>
			<key>NSColorSpace</key><integer>1</integer>
			<key>NSComponents</key>%s
			<key>NSCustomColorSpace</key><dict><key>CF$UID</key><integer>2</integer></dict>
			<key>NSRGB</key>%s
		</dict>
		<dict>
			<key>$class</key><dict><key>CF$UID</key><integer>4</integer></dict>
			<key>NSID</key><integer>7</integer>
		</dict>
		<dict>
			<key>$classes</key><array><string>NSColor</string><string>NSObject</string></array>
			<key>$classname</key><string>NSColor</string>
		</dict>
		<dict>
			<key>$classes</key><array><string>NSColorSpace</string><string>NSObject</string></array>
			<key>$classname</key><string>NSColorSpace</string>
		</dict>
	</array>
	<key>$top</key><dict><key>root</key><dict><key>CF$UID</key><integer>1</integer></dict></dict>
	<key>$version</key><integer>100000</integer>
</dict>
</plist>`, plistDataTag([]byte(components)), plistDataTag([]byte(nsrgb)))
	return []byte(xml)
}

func srgbBytesArchive(rgb [3]uint8) []byte {
	return srgbArchive(float64(rgb[0])/255.0, float64(rgb[1])/255.0, float64(rgb[2])/255.0)
}

// calibratedWhiteArchive builds an NSKeyedArchiver XML plist for a grayscale NSColor
// (NSColorSpace=3) to test colorUsingColorSpace:[NSColorSpace sRGBColorSpace].
func calibratedWhiteArchive(white float64) []byte {
	nswhite := strconv.FormatFloat(white, 'g', 17, 64) + "\x00"
	xml := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>$archiver</key><string>NSKeyedArchiver</string>
	<key>$objects</key>
	<array>
		<string>$null</string>
		<dict>
			<key>$class</key><dict><key>CF$UID</key><integer>2</integer></dict>
			<key>NSColorSpace</key><integer>3</integer>
			<key>NSWhite</key>%s
		</dict>
		<dict>
			<key>$classes</key><array><string>NSColor</string><string>NSObject</string></array>
			<key>$classname</key><string>NSColor</string>
		</dict>
	</array>
	<key>$top</key><dict><key>root</key><dict><key>CF$UID</key><integer>1</integer></dict></dict>
	<key>$version</key><integer>100000</integer>
</dict>
</plist>`, plistDataTag([]byte(nswhite)))
	return []byte(xml)
}

// nonColorArchive builds a valid NSKeyedArchiver payload whose root object is NSString.
func nonColorArchive(text string) []byte {
	xml := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>$archiver</key><string>NSKeyedArchiver</string>
	<key>$objects</key>
	<array>
		<string>$null</string>
		<string>%s</string>
	</array>
	<key>$top</key><dict><key>root</key><dict><key>CF$UID</key><integer>1</integer></dict></dict>
	<key>$version</key><integer>100000</integer>
</dict>
</plist>`, html.EscapeString(text))
	return []byte(xml)
}

func terminalPlist(defaultProfile string, profiles map[string]map[string]string) []byte {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>`)
	fmt.Fprintf(&b, "<key>Default Window Settings</key><string>%s</string>", html.EscapeString(defaultProfile))
	b.WriteString("<key>Window Settings</key><dict>")
	for name, entries := range profiles {
		fmt.Fprintf(&b, "<key>%s</key><dict>", html.EscapeString(name))
		for k, valueXML := range entries {
			fmt.Fprintf(&b, "<key>%s</key>%s", html.EscapeString(k), valueXML)
		}
		b.WriteString("</dict>")
	}
	b.WriteString("</dict></dict></plist>")
	return []byte(b.String())
}

func TestDarwinReadPlistAllSixteenANSIKeysInOrder(t *testing.T) {
	var want [16][3]uint8
	selected := make(map[string]string, 16)
	decoy := make(map[string]string, 16)
	for i := range 16 {
		want[i] = [3]uint8{uint8(11 + i*15), uint8(240 - i*13), uint8(37 + i*11)}
		selected[terminalANSIKeys[i]] = plistDataTag(srgbBytesArchive(want[i]))
		decoy[terminalANSIKeys[i]] = plistDataTag(srgbBytesArchive([3]uint8{1, 2, 3}))
	}

	plist := terminalPlist("Basic", map[string]map[string]string{
		"Basic": selected,
		"Other": decoy,
	})
	got, ok := readPlist(plist)
	if !ok {
		t.Fatal("readPlist() ok = false, want true")
	}
	for i := range 16 {
		if !got.Set[i] {
			t.Errorf("slot %d (%s) Set = false, want true", i, terminalANSIKeys[i])
		}
		if got.ANSI[i] != want[i] {
			t.Errorf("slot %d (%s) ANSI = %v, want %v", i, terminalANSIKeys[i], got.ANSI[i], want[i])
		}
	}
}

func TestDarwinReadPlistConversionsClampingAndInvalidEntries(t *testing.T) {
	entries := map[string]string{
		// Exact sRGB round-trip.
		terminalANSIKeys[1]: plistDataTag(srgbBytesArchive([3]uint8{222, 67, 89})),
		// Extended/out-of-gamut channels must clamp to [0, 255] and round 0.5 -> 128.
		terminalANSIKeys[2]: plistDataTag(srgbArchive(1.4, -0.25, 0.5)),
		// Grayscale calibrated white colors must convert into sRGB.
		terminalANSIKeys[0]:  plistDataTag(calibratedWhiteArchive(0)),
		terminalANSIKeys[15]: plistDataTag(calibratedWhiteArchive(1)),
		// Invalid per-slot entries must be skipped without discarding valid slots.
		terminalANSIKeys[3]: "<string>not-nsdata</string>",
		terminalANSIKeys[4]: plistDataTag([]byte("corrupt keyed archive bytes")),
		terminalANSIKeys[5]: plistDataTag(nonColorArchive("not-a-color")),
	}
	plist := terminalPlist("Custom", map[string]map[string]string{"Custom": entries})

	got, ok := readPlist(plist)
	if !ok {
		t.Fatal("readPlist() ok = false, want true")
	}

	wantSet := map[int][3]uint8{
		0:  {0, 0, 0},
		1:  {222, 67, 89},
		2:  {255, 0, 128},
		15: {255, 255, 255},
	}
	for i := range 16 {
		expected, shouldSet := wantSet[i]
		if got.Set[i] != shouldSet {
			t.Errorf("slot %d (%s) Set = %v, want %v", i, terminalANSIKeys[i], got.Set[i], shouldSet)
			continue
		}
		if shouldSet && got.ANSI[i] != expected {
			t.Errorf("slot %d (%s) ANSI = %v, want %v", i, terminalANSIKeys[i], got.ANSI[i], expected)
		}
	}
}

func TestDarwinReadPlistMissingOrMalformedProfiles(t *testing.T) {
	cases := []struct {
		name  string
		plist []byte
	}{
		{
			name:  "empty",
			plist: nil,
		},
		{
			name:  "malformed-xml",
			plist: []byte("<plist><not-closed>"),
		},
		{
			name:  "non-dict-root",
			plist: []byte(`<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><array><string>x</string></array></plist>`),
		},
		{
			name:  "missing-default-name",
			plist: []byte(`<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>Window Settings</key><dict></dict></dict></plist>`),
		},
		{
			name:  "non-string-default-name",
			plist: []byte(`<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>Default Window Settings</key><integer>1</integer><key>Window Settings</key><dict></dict></dict></plist>`),
		},
		{
			name:  "missing-window-settings",
			plist: []byte(`<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>Default Window Settings</key><string>Basic</string></dict></plist>`),
		},
		{
			name:  "non-dict-window-settings",
			plist: []byte(`<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>Default Window Settings</key><string>Basic</string><key>Window Settings</key><array/></dict></plist>`),
		},
		{
			name:  "default-profile-absent",
			plist: terminalPlist("Missing", map[string]map[string]string{"Basic": {}}),
		},
		{
			name:  "default-profile-non-dict",
			plist: []byte(`<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>Default Window Settings</key><string>Basic</string><key>Window Settings</key><dict><key>Basic</key><string>bad</string></dict></dict></plist>`),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got, ok := readPlist(tc.plist); ok {
				t.Fatalf("readPlist() = (%+v, true), want ok=false", got)
			}
		})
	}

	t.Run("valid-profile-without-ansi-keys-yields-nil-from-cache", func(t *testing.T) {
		plist := terminalPlist("Basic", map[string]map[string]string{"Basic": {}})
		got, ok := readPlist(plist)
		if !ok {
			t.Fatal("readPlist() ok = false, want true for valid empty profile")
		}
		for i, set := range got.Set {
			if set {
				t.Fatalf("slot %d Set = true, want false", i)
			}
		}
		cache := ansiCache{
			read: func() (Colors, bool) {
				return readPlist(plist)
			},
		}
		if cached := cache.get(); cached != nil {
			t.Fatalf("cache.get() = %+v, want nil when profile sets no ANSI colors", cached)
		}
	})
}

func TestDarwinANSIReadOnlyIsStable(t *testing.T) {
	first := ANSI()
	second := ANSI()
	if first != second {
		t.Fatalf("ANSI() pointers differ: %p != %p", first, second)
	}
	if first != nil {
		anySet := false
		for _, set := range first.Set {
			if set {
				anySet = true
				break
			}
		}
		if !anySet {
			t.Fatalf("ANSI() returned non-nil Colors %+v with no slot set", *first)
		}
	}
}
