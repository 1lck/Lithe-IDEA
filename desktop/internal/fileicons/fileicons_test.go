package fileicons

import (
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
)

// TestFileKind covers the supported name rules and their precedence.
func TestFileKind(t *testing.T) {
	tests := []struct {
		name string
		want kind
	}{
		{"a.jsonl", kindJSON},
		{"a.jsonlines", kindJSON},
		{"a.ndjson", kindJSON},
		{"a.ldjson", kindJSON},
		{"a.wbmp", kindImage},
		{"a.doc", kindDocument},
		{"a.docx", kindDocument},
		{"a.ppt", kindDocument},
		{"a.pptx", kindDocument},
		{"Localizable.strings", kindI18n},
		{"Main.java", kindJava},
		{"README.md", kindReadme},
		{"readme", kindReadme},
		{"LICENSE", kindLicense},
		{"LICENSE.txt", kindLicense},
		{"COPYING", kindLicense},
		{"license-mit.txt", kindLicense},
		{".env", kindProperties},
		{".env.local", kindProperties},
		{"Dockerfile", kindDocker},
		{"Dockerfile.dev", kindDocker},
		{"docker-compose.yml", kindDocker},
		{"package.json", kindNodePackage},
		{"package-lock.json", kindLock},
		{"Cargo.lock", kindLock},
		{"go.mod", kindGoSource},
		{"main.go", kindGoSource},
		{"Makefile", kindMakefile},
		{"rules.mk", kindMakefile},
		{"order.lua", kindLua},
		{"main.zig", kindZig},
		{"build.zig.zon", kindZig},
		{"order.proto", kindProtobuf},
		{"schema.graphql", kindGraphQL},
		{"query.gql", kindGraphQL},
		{"CMakeLists.txt", kindCMake},
		{"toolchain.cmake", kindCMake},
		{"notes.txt", kindText},
		{".gitignore", kindGitignore},
		{".editorconfig", kindEditorConfig},
		{"build.gradle", kindGradle},
		{"settings.gradle", kindGradle},
		{"build.gradle.kts", kindGradle},
		{"settings.gradle.kts", kindGradle},
		{"INIT.GRADLE.KTS", kindGradle},
		{"script.kts", kindKotlin},
		{"build.gradle.tokens", kindUnknown},
		{"notes", kindUnknown},
		{".bashrc", kindUnknown},
		{"file.", kindUnknown},
		{"App.jsx", kindJavaScript},
		{"App.TSX", kindTypeScript},
		{"lib.d.ts", kindTypeScript},
		{"index.mts", kindTypeScript},
		{"index.cts", kindTypeScript},
		{"archive.tar.gz", kindBinary},
		{"deploy.sh", kindShell},
		{"deploy.ps1", kindPowerShell},
		{"deploy.cmd", kindBatch},
		{"DEPLOY.BAT", kindBatch},
		{"tool.exe", kindExecutable},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := fileKind(test.name); got != test.want {
				t.Errorf("fileKind(%q) = %d, want %d", test.name, got, test.want)
			}
		})
	}
}

// useHiddenDirectoryNames sets names for one test and clears them after it.
func useHiddenDirectoryNames(t *testing.T, names ...string) {
	t.Helper()
	SetHiddenDirectoryNames(names)
	t.Cleanup(func() { SetHiddenDirectoryNames(nil) })
}

// TestDirectoryKind covers the configured hidden folder names, matched ignoring ASCII case,
// and regular directories, which no built-in name list turns into excluded folders.
func TestDirectoryKind(t *testing.T) {
	useHiddenDirectoryNames(t, "fixture-out", ".Fixture-Cache")
	tests := []struct {
		name string
		want kind
	}{
		{"fixture-out", kindExcludedFolder},
		{"Fixture-Out", kindExcludedFolder},
		{".fixture-cache", kindExcludedFolder},
		{"target", kindFolder},
		{"node_modules", kindFolder},
		{"src", kindFolder},
		{"META-INF", kindFolder},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := directoryKind(test.name); got != test.want {
				t.Errorf("directoryKind(%q) = %d, want %d", test.name, got, test.want)
			}
		})
	}
}

// TestSetHiddenDirectoryNamesReportsChanges covers the change report the workbench re-lists its
// trees on: the same names in another order, case or with repeats are no change, while new names
// and clearing them are.
func TestSetHiddenDirectoryNamesReportsChanges(t *testing.T) {
	SetHiddenDirectoryNames(nil)
	t.Cleanup(func() { SetHiddenDirectoryNames(nil) })
	steps := []struct {
		names   []string
		changed bool
	}{
		{nil, false},
		{[]string{}, false},
		{[]string{"fixture-out", ".fixture-cache"}, true},
		{[]string{".Fixture-Cache", "FIXTURE-OUT", "fixture-out"}, false},
		{[]string{"fixture-out"}, true},
		{nil, true},
	}
	for index, step := range steps {
		if got := SetHiddenDirectoryNames(step.names); got != step.changed {
			t.Fatalf("step %d: SetHiddenDirectoryNames(%q) = %v, want %v", index, step.names, got, step.changed)
		}
	}
}

// TestSplitExt covers basename extensions and dotfile boundaries.
func TestSplitExt(t *testing.T) {
	tests := []struct {
		name string
		stem string
		ext  string
	}{
		{"", "", ""},
		{".", ".", ""},
		{".bashrc", ".bashrc", ""},
		{"a.", "a.", ""},
		{"a.b.c", "a.b", "c"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			stem, ext := splitExt(test.name)
			if stem != test.stem || ext != test.ext {
				t.Errorf("splitExt(%q) = (%q, %q), want (%q, %q)", test.name, stem, ext, test.stem, test.ext)
			}
		})
	}
}

// TestKindIconsHaveLayeredVectors checks that every kind has a generated layered icon.
func TestKindIconsHaveLayeredVectors(t *testing.T) {
	for iconKind := kind(0); iconKind < kindCount; iconKind++ {
		variants := kindIcons[iconKind]
		light := variants[0]
		if light == nil {
			t.Errorf("kind %d has no light icon", iconKind)
			continue
		}
		if light.ViewBox <= 0 {
			t.Errorf("kind %d has a non-positive light icon view box", iconKind)
		}
		if len(light.Commands) != 0 {
			t.Errorf("kind %d has top-level light icon commands", iconKind)
		}
		if len(light.Layers) == 0 {
			t.Errorf("kind %d has no light icon layers", iconKind)
		}
		if dark := variants[1]; dark != nil && len(dark.Layers) == 0 {
			t.Errorf("kind %d has no dark icon layers", iconKind)
		}
	}
}

// TestForFileUsesDarkVariant checks that the dark look gets a kind's dark sibling when it has
// one and its light icon otherwise.
func TestForFileUsesDarkVariant(t *testing.T) {
	cases := []struct {
		name string
		dark bool
		want *gfx.Icon
	}{
		{"a.json", true, &JsonDark},
		{"a.json", false, &Json},
		{"main.go", true, &Go},
		{"main.go", false, &Go},
		{"build.gradle", false, &Gradle},
		{"build.gradle", true, &GradleDark},
		{"build.gradle.kts", false, &Gradle},
		{"build.gradle.kts", true, &GradleDark},
	}
	for _, c := range cases {
		// The returned icon is a copy that shares the generated icon's layers.
		got := ForFile(c.name, c.dark)
		if len(got.Layers) == 0 || &got.Layers[0] != &c.want.Layers[0] {
			t.Errorf("ForFile(%q, %v) is not the expected generated icon", c.name, c.dark)
		}
	}
}

func TestForDirectoryMark(t *testing.T) {
	if MarkPlain != 0 {
		t.Errorf("MarkPlain = %d, want zero value", MarkPlain)
	}
	cases := []struct {
		name      string
		mark      DirectoryMark
		lightIcon *gfx.Icon
		darkIcon  *gfx.Icon
	}{
		{"plain", MarkPlain, &Folder, &FolderDark},
		{"sources", MarkSources, &SourceRoot, &SourceRootDark},
		{"resources", MarkResources, &ResourcesRoot, &ResourcesRootDark},
		{"excluded", MarkExcluded, &ExcludeRoot, &ExcludeRootDark},
		{"module", MarkModule, &ModuleJava, &ModuleJavaDark},
		{"package", MarkPackage, &Package, &PackageDark},
		{"unknown", DirectoryMark(255), &Folder, &FolderDark},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			requireGeneratedIcon(t, ForDirectoryMark(test.mark, false), test.lightIcon)
			requireGeneratedIcon(t, ForDirectoryMark(test.mark, true), test.darkIcon)
		})
	}
	for _, dark := range []bool{false, true} {
		got := ForDirectoryIconName("worktree", dark)
		if len(got.Commands) == 0 || len(got.Commands) != len(icons.GitBranch.Commands) || &got.Commands[0] != &icons.GitBranch.Commands[0] {
			t.Fatalf("ForDirectoryIconName(worktree, %v) did not return GitBranch", dark)
		}
	}
}

func TestForSourceDirectory(t *testing.T) {
	useHiddenDirectoryNames(t, "fixture-out")
	cases := []struct {
		label     string
		directory string
		lightIcon *gfx.Icon
		darkIcon  *gfx.Icon
	}{
		{"com", "com", &Package, &PackageDark},
		{"_internal", "_internal", &Package, &PackageDark},
		{"v2", "v2", &Package, &PackageDark},
		{"中文", "中文", &Package, &PackageDark},
		{"META-INF", "META-INF", &Folder, &FolderDark},
		{"1abc", "1abc", &Folder, &FolderDark},
		{"my-lib", "my-lib", &Folder, &FolderDark},
		{"a.b", "a.b", &Folder, &FolderDark},
		{"empty", "", &Folder, &FolderDark},
		{"hidden", "fixture-out", &ExcludeRoot, &ExcludeRootDark},
		{"target", "target", &Package, &PackageDark},
	}
	for _, test := range cases {
		t.Run(test.label, func(t *testing.T) {
			requireGeneratedIcon(t, ForSourceDirectory(test.directory, false), test.lightIcon)
			requireGeneratedIcon(t, ForSourceDirectory(test.directory, true), test.darkIcon)
		})
	}
}

func TestIsPackageSegmentName(t *testing.T) {
	cases := []struct {
		label string
		name  string
		want  bool
	}{
		{"com", "com", true},
		{"_internal", "_internal", true},
		{"v2", "v2", true},
		{"中文", "中文", true},
		{"META-INF", "META-INF", false},
		{"1abc", "1abc", false},
		{"my-lib", "my-lib", false},
		{"a.b", "a.b", false},
		{"empty", "", false},
		{"build", "build", true},
		{"target", "target", true},
	}
	for _, test := range cases {
		t.Run(test.label, func(t *testing.T) {
			if got := IsPackageSegmentName(test.name); got != test.want {
				t.Errorf("IsPackageSegmentName(%q) = %v, want %v", test.name, got, test.want)
			}
		})
	}
}

func TestForBreakpoint(t *testing.T) {
	cases := []struct {
		name      string
		enabled   bool
		verified  bool
		muted     bool
		lightIcon *gfx.Icon
		darkIcon  *gfx.Icon
	}{
		{"disabled-unverified", false, false, false, &DbDisabledBreakpoint, &DbDisabledBreakpointDark},
		{"muted-disabled-unverified", false, false, true, &DbMutedBreakpoint, &DbMutedBreakpointDark},
		{"disabled-verified", false, true, false, &DbDisabledBreakpoint, &DbDisabledBreakpointDark},
		{"muted-disabled-verified", false, true, true, &DbMutedBreakpoint, &DbMutedBreakpointDark},
		{"enabled-unverified", true, false, false, &DbSetBreakpoint, &DbSetBreakpointDark},
		{"muted-enabled-unverified", true, false, true, &DbMutedBreakpoint, &DbMutedBreakpointDark},
		{"enabled-verified", true, true, false, &DbVerifiedBreakpoint, &DbVerifiedBreakpointDark},
		{"muted-enabled-verified", true, true, true, &DbMutedBreakpoint, &DbMutedBreakpointDark},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			requireGeneratedIcon(t, ForBreakpoint(test.enabled, test.verified, test.muted, false), test.lightIcon)
			requireGeneratedIcon(t, ForBreakpoint(test.enabled, test.verified, test.muted, true), test.darkIcon)
		})
	}
}

// TestForBuildNode checks that every Build tool window row kind gets its own layered IntelliJ
// icon in both looks, and that an unknown kind falls back to the task folder's.
func TestForBuildNode(t *testing.T) {
	cases := []struct {
		node      BuildNode
		lightIcon *gfx.Icon
		darkIcon  *gfx.Icon
	}{
		{BuildProject, &Module, &ModuleDark},
		{BuildTaskFolder, &TaskGroup, &TaskGroupDark},
		{BuildTask, &Task, &TaskDark},
		{BuildTargets, &Folder, &FolderDark},
		{BuildTarget, &Artifact, &ArtifactDark},
		{BuildDependencies, &LibraryFolder, &LibraryFolderDark},
		{BuildDependency, &Library, &LibraryDark},
		{BuildTests, &TestGroup, &TestGroupDark},
		{buildNodeCount, &TaskGroup, &TaskGroupDark},
	}
	if len(cases) != int(buildNodeCount)+1 {
		t.Fatalf("cases cover %d kinds; want all %d and an unknown one", len(cases), buildNodeCount)
	}
	for _, test := range cases {
		requireGeneratedIcon(t, ForBuildNode(test.node, false), test.lightIcon)
		requireGeneratedIcon(t, ForBuildNode(test.node, true), test.darkIcon)
	}
}

func requireGeneratedIcon(t *testing.T, got gfx.Icon, want *gfx.Icon) {
	t.Helper()
	if len(got.Layers) == 0 || len(want.Layers) == 0 || &got.Layers[0] != &want.Layers[0] {
		t.Errorf("got icon with %d layers; want generated asset with %d layers", len(got.Layers), len(want.Layers))
	}
}

// TestForSymbolKind checks every LSP SymbolKind and numbers outside the protocol: a kind with an
// IntelliJ node icon gets its generated light and dark asset, and every other kind gets none.
func TestForSymbolKind(t *testing.T) {
	want := map[int][2]*gfx.Icon{
		2:  {&Package, &PackageDark},
		3:  {&Package, &PackageDark},
		4:  {&Package, &PackageDark},
		5:  {&Class, &ClassDark},
		6:  {&Method, &MethodDark},
		7:  {&Property, &PropertyDark},
		8:  {&Field, &FieldDark},
		9:  {&Constructor, &ConstructorDark},
		10: {&Enum, &EnumDark},
		11: {&Interface, &InterfaceDark},
		12: {&Function, &FunctionDark},
		13: {&Variable, &VariableDark},
		14: {&Constant, &ConstantDark},
		22: {&Constant, &ConstantDark},
	}
	for symbolKind := -1; symbolKind <= symbolKindLimit; symbolKind++ {
		icons, mapped := want[symbolKind]
		for look, dark := range []bool{false, true} {
			got, ok := ForSymbolKind(symbolKind, dark)
			if ok != mapped {
				t.Errorf("ForSymbolKind(%d, %v) reports %v; want %v", symbolKind, dark, ok, mapped)
				continue
			}
			if !mapped {
				if len(got.Layers) != 0 || len(got.Commands) != 0 {
					t.Errorf("ForSymbolKind(%d, %v) returned vectors for a kind without an icon", symbolKind, dark)
				}
				continue
			}
			requireGeneratedIcon(t, got, icons[look])
		}
	}
}

// TestSymbolKindIconsDistinguishKindsAndLooks checks that the kinds the Structure tool window
// tells apart draw different assets, and that each has a separate dark asset with layers.
func TestSymbolKindIconsDistinguishKindsAndLooks(t *testing.T) {
	kinds := []int{4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14}
	seen := map[*gfx.IconLayer]int{}
	for _, symbolKind := range kinds {
		light, _ := ForSymbolKind(symbolKind, false)
		dark, _ := ForSymbolKind(symbolKind, true)
		if len(light.Layers) == 0 || len(dark.Layers) == 0 {
			t.Fatalf("kind %d has an icon without layers", symbolKind)
		}
		if &light.Layers[0] == &dark.Layers[0] {
			t.Errorf("kind %d draws the same asset in both looks", symbolKind)
		}
		if other, ok := seen[&light.Layers[0]]; ok {
			t.Errorf("kinds %d and %d draw the same light asset", other, symbolKind)
		}
		seen[&light.Layers[0]] = symbolKind
	}
}
