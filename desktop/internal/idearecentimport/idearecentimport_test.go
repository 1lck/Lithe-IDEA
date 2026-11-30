package idearecentimport

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// ideaXML wraps entries the way IDEA's RecentProjectsManager writes them.
func ideaXML(entries string) string {
	return `<?xml version="1.0" encoding="UTF-8"?>
<application>
  <component name="RecentProjectsManager">
    <option name="additionalInfo">
      <map>` + entries + `</map>
    </option>
  </component>
</application>`
}

func ideaEntry(key string, options string) string {
	return `
        <entry key="` + key + `">
          <value>
            <RecentProjectMetaInfo frameTitle="demo" projectWorkspaceId="id">` + options + `
            </RecentProjectMetaInfo>
          </value>
        </entry>`
}

// The real format: $USER_HOME$ paths, activation and open timestamps, and the frame and
// color fields IDEA writes alongside them.
func TestParseReadsTheIDEAFormat(t *testing.T) {
	data := ideaXML(
		ideaEntry("$USER_HOME$/Code/alpha", `
              <option name="activationTimestamp" value="3000" />
              <option name="binFolder" value="$APPLICATION_HOME_DIR$/bin" />
              <option name="build" value="IU-262.8665.337" />
              <option name="colorInfo"><RecentProjectColorInfo associatedIndex="8" /></option>
              <frame x="260" y="50" width="1400" height="920" />
              <option name="projectOpenTimestamp" value="2000" />`) +
			ideaEntry("$USER_HOME$/Code/beta", `
              <option name="projectOpenTimestamp" value="1000" />`))
	entries, skipped, err := parseRecentProjects([]byte(data), "/home/tester")
	if err != nil {
		t.Fatal(err)
	}
	want := []Recent{
		{Path: "/home/tester/Code/alpha", OpenedAt: 3000},
		{Path: "/home/tester/Code/beta", OpenedAt: 1000},
	}
	if !slices.Equal(entries, want) || skipped != 0 {
		t.Fatalf("entries = %+v, skipped = %d, want %+v", entries, skipped, want)
	}
}

// Absolute paths outside the home directory are stored expanded and kept as they are.
func TestParseKeepsAbsolutePaths(t *testing.T) {
	data := ideaXML(ideaEntry("/srv/team/project", `
              <option name="activationTimestamp" value="42" />`))
	entries, skipped, err := parseRecentProjects([]byte(data), "/home/tester")
	if err != nil {
		t.Fatal(err)
	}
	if want := []Recent{{Path: "/srv/team/project", OpenedAt: 42}}; !slices.Equal(entries, want) || skipped != 0 {
		t.Fatalf("entries = %+v, skipped = %d", entries, skipped)
	}
}

// Unknown macros, relative paths and entries without a usable time are skipped, not
// guessed; a negative or malformed timestamp does not become an open time.
func TestParseSkipsUnusableEntries(t *testing.T) {
	data := ideaXML(
		ideaEntry("$APPLICATION_HOME_DIR$/bin", `<option name="activationTimestamp" value="10" />`) +
			ideaEntry("$CUSTOM_MACRO$/project", `<option name="activationTimestamp" value="10" />`) +
			ideaEntry("relative/project", `<option name="activationTimestamp" value="10" />`) +
			ideaEntry("$USER_HOME$/Code/no-time", `<option name="build" value="IU-262" />`) +
			ideaEntry("$USER_HOME$/Code/negative", `<option name="activationTimestamp" value="-5" />`) +
			ideaEntry("$USER_HOME$/Code/malformed", `<option name="activationTimestamp" value="soon" />`) +
			ideaEntry("$USER_HOME$/Code/ok", `<option name="activationTimestamp" value="7" />`))
	entries, skipped, err := parseRecentProjects([]byte(data), "/home/tester")
	if err != nil {
		t.Fatal(err)
	}
	if want := []Recent{{Path: "/home/tester/Code/ok", OpenedAt: 7}}; !slices.Equal(entries, want) || skipped != 6 {
		t.Fatalf("entries = %+v, skipped = %d, want one entry and six skips", entries, skipped)
	}
}

// Without a home directory the $USER_HOME$ macro cannot expand; absolute paths survive.
func TestParseWithoutHomeSkipsMacroPaths(t *testing.T) {
	data := ideaXML(
		ideaEntry("$USER_HOME$/Code/alpha", `<option name="activationTimestamp" value="10" />`) +
			ideaEntry("/srv/project", `<option name="activationTimestamp" value="10" />`))
	entries, skipped, err := parseRecentProjects([]byte(data), "")
	if err != nil {
		t.Fatal(err)
	}
	if want := []Recent{{Path: "/srv/project", OpenedAt: 10}}; !slices.Equal(entries, want) || skipped != 1 {
		t.Fatalf("entries = %+v, skipped = %d", entries, skipped)
	}
}

// Other components and newer fields inside the meta info are skipped whole instead of
// failing the read.
func TestParseSkipsUnknownBranches(t *testing.T) {
	data := `<?xml version="1.0"?>
<application>
  <component name="OtherComponent">
    <option name="additionalInfo"><map><entry key="/wrong"><value>
      <RecentProjectMetaInfo><option name="activationTimestamp" value="99" /></RecentProjectMetaInfo>
    </value></entry></map></option>
  </component>
  <component name="RecentProjectsManager">
    <option name="lastOpenedProject" value="/ignored" />
    <option name="additionalInfo">
      <map>` + ideaEntry("$USER_HOME$/Code/alpha", `
              <option name="activationTimestamp" value="10" />
              <option name="futureField"><nested depth="1"><deeper>x</deeper></nested></option>`) + `
      </map>
    </option>
  </component>
</application>`
	entries, skipped, err := parseRecentProjects([]byte(data), "/home/tester")
	if err != nil {
		t.Fatal(err)
	}
	if want := []Recent{{Path: "/home/tester/Code/alpha", OpenedAt: 10}}; !slices.Equal(entries, want) || skipped != 0 {
		t.Fatalf("entries = %+v, skipped = %d", entries, skipped)
	}
}

func TestParseRejectsUnsafeDocuments(t *testing.T) {
	tests := []struct {
		name string
		data string
	}{
		{"doctype", `<!DOCTYPE application [<!ENTITY x "y">]>` + ideaXML("")},
		{"entity reference", ideaXML(ideaEntry("$USER_HOME$/a&x;", `<option name="activationTimestamp" value="1" />`))},
		{"namespace", strings.Replace(ideaXML(""), "<application>", `<application xmlns="urn:x">`, 1)},
		{"duplicate attribute", `<application><component name="RecentProjectsManager" name="other"></component></application>`},
		{"second root", ideaXML("") + "<application></application>"},
		{"wrong root", `<keymap></keymap>`},
		{"unbalanced", `<application><component name="RecentProjectsManager">`},
		{"text content", strings.Replace(ideaXML(""), "<map>", "<map>text", 1)},
		{"deep nesting", `<application>` + strings.Repeat("<a>", maxDepth+1) + strings.Repeat("</a>", maxDepth+1) + `</application>`},
		{"empty", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, _, err := parseRecentProjects([]byte(tt.data), "/home/tester"); !errors.Is(err, ErrDocument) {
				t.Fatalf("err = %v, want ErrDocument", err)
			}
		})
	}
}

// writeSource lays out one IDEA configuration directory with a recentProjects.xml.
func writeSource(t *testing.T, base, product, content string) string {
	t.Helper()
	dir := filepath.Join(base, product, "options")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "recentProjects.xml"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(base, product)
}

// Discovery reads every product version, keeps the newest existing directories and
// counts the gone ones; the sources are named by product and version.
func TestReadFromDiscoversSources(t *testing.T) {
	base := t.TempDir()
	projects := t.TempDir()
	alpha := filepath.Join(projects, "alpha")
	beta := filepath.Join(projects, "beta")
	for _, dir := range []string{alpha, beta} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	gone := filepath.Join(projects, "gone")
	writeSource(t, base, "IntelliJIdea2026.2", ideaXML(
		ideaEntry(alpha, `<option name="activationTimestamp" value="3000" />`)+
			ideaEntry(gone, `<option name="activationTimestamp" value="2500" />`)))
	writeSource(t, base, "IdeaIC2025.1", ideaXML(
		ideaEntry(beta, `<option name="projectOpenTimestamp" value="1000" />`)))
	// A product directory without the file and an unrelated directory are not sources.
	if err := os.MkdirAll(filepath.Join(base, "IntelliJIdea2024.3", "options"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(base, "GoLand2026.2"), 0o700); err != nil {
		t.Fatal(err)
	}

	found, err := readFrom(context.Background(), []string{base, filepath.Join(base, "missing")})
	if err != nil {
		t.Fatal(err)
	}
	if len(found.Sources) != 2 {
		t.Fatalf("sources = %+v", found.Sources)
	}
	ultimate, community := found.Sources[0], found.Sources[1]
	if community.Name != "IntelliJ IDEA Community 2025.1" || ultimate.Name != "IntelliJ IDEA 2026.2" {
		t.Fatalf("names = %q, %q", community.Name, ultimate.Name)
	}
	if want := []Recent{{Path: beta, OpenedAt: 1000}}; !slices.Equal(community.Recent, want) {
		t.Fatalf("community = %+v", community.Recent)
	}
	if want := []Recent{{Path: alpha, OpenedAt: 3000}}; !slices.Equal(ultimate.Recent, want) || ultimate.Skipped != 1 {
		t.Fatalf("ultimate = %+v, skipped = %d", ultimate.Recent, ultimate.Skipped)
	}
	if want := []Recent{{Path: alpha, OpenedAt: 3000}, {Path: beta, OpenedAt: 1000}}; !slices.Equal(found.Entries(), want) {
		t.Fatalf("entries = %+v", found.Entries())
	}
}

// Nothing readable is ErrNotFound, not an empty success.
func TestReadFromWithoutSources(t *testing.T) {
	if _, err := readFrom(context.Background(), []string{t.TempDir(), filepath.Join(t.TempDir(), "missing")}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

// A corrupt or oversized file fails the read so the import boundary reports it.
func TestReadFromRejectsBadFiles(t *testing.T) {
	base := t.TempDir()
	writeSource(t, base, "IntelliJIdea2026.2", "<application><broken>")
	if _, err := readFrom(context.Background(), []string{base}); !errors.Is(err, ErrDocument) {
		t.Fatalf("err = %v, want ErrDocument", err)
	}

	base = t.TempDir()
	writeSource(t, base, "IntelliJIdea2026.2", strings.Repeat("x", maxFileBytes+1))
	if _, err := readFrom(context.Background(), []string{base}); !errors.Is(err, errTooLarge) {
		t.Fatalf("err = %v, want errTooLarge", err)
	}
}

// A recentProjects.xml that is not a regular file is refused, not followed.
func TestReadFromRefusesNonRegularFile(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "IntelliJIdea2026.2", "options")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "elsewhere.xml")
	if err := os.WriteFile(target, []byte(ideaXML("")), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(dir, "recentProjects.xml")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if _, err := readFrom(context.Background(), []string{base}); !errors.Is(err, ErrDocument) {
		t.Fatalf("err = %v, want ErrDocument", err)
	}
}

// The source cap keeps the newest versions when many installations are present.
func TestReadFromCapsSources(t *testing.T) {
	base := t.TempDir()
	project := filepath.Join(t.TempDir(), "project")
	if err := os.Mkdir(project, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, version := range []string{"2018.1", "2019.2", "2020.3", "2021.1", "2022.2", "2023.3", "2024.1", "2025.2", "2026.1"} {
		writeSource(t, base, "IntelliJIdea"+version, ideaXML(
			ideaEntry(project, `<option name="activationTimestamp" value="1000" />`)))
	}
	found, err := readFrom(context.Background(), []string{base})
	if err != nil {
		t.Fatal(err)
	}
	if len(found.Sources) != maxSources {
		t.Fatalf("sources = %d, want %d", len(found.Sources), maxSources)
	}
	for _, source := range found.Sources {
		if strings.Contains(source.Name, "2018.1") {
			t.Fatalf("the oldest version survived the cap: %+v", found.Sources)
		}
	}
}

// Entries merges the sources newest first, keeps the newest time of a repeated path and
// stays within the request bound.
func TestEntriesMergesNewestFirst(t *testing.T) {
	found := Found{Sources: []Source{
		{Name: "a", Recent: []Recent{{Path: "/p/shared", OpenedAt: 10}, {Path: "/p/old", OpenedAt: 1}}},
		{Name: "b", Recent: []Recent{{Path: "/p/shared", OpenedAt: 20}, {Path: "/p/new", OpenedAt: 30}}},
	}}
	want := []Recent{{Path: "/p/new", OpenedAt: 30}, {Path: "/p/shared", OpenedAt: 20}, {Path: "/p/old", OpenedAt: 1}}
	if got := found.Entries(); !slices.Equal(got, want) {
		t.Fatalf("entries = %+v, want %+v", got, want)
	}

	var many Source
	for i := range maxTotalEntries + 50 {
		many.Recent = append(many.Recent, Recent{Path: "/p/" + strings.Repeat("x", i+1), OpenedAt: int64(i)})
	}
	merged := Found{Sources: []Source{many}}.Entries()
	if len(merged) != maxTotalEntries {
		t.Fatalf("merged = %d, want %d", len(merged), maxTotalEntries)
	}
	if merged[0].OpenedAt != maxTotalEntries+49 {
		t.Fatalf("newest = %d, want the newest kept", merged[0].OpenedAt)
	}
}

// A cancelled context stops the read.
func TestReadFromHonorsCancellation(t *testing.T) {
	base := t.TempDir()
	writeSource(t, base, "IntelliJIdea2026.2", ideaXML(""))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := readFrom(ctx, []string{base}); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}
