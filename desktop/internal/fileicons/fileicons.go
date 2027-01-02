// Package fileicons provides file, folder, Build tool window, and debugger breakpoint icons for the
// desktop client. File and folder names follow the classification rules of the previous macOS client.
// icons.go and icons_tree.go are generated from svg/ by
// scripts/desktop/generate-desktop-file-icons.sh; see NOTICE.
package fileicons

import (
	"slices"
	"strings"
	"sync/atomic"
	"unicode"

	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
)

// kind identifies a file or directory icon family.
type kind uint8

const (
	// kindUnknown identifies a file without a recognized type and is the zero value.
	kindUnknown kind = iota
	// kindFolder identifies a directory.
	kindFolder
	// kindExcludedFolder identifies a directory excluded from the project tree.
	kindExcludedFolder
	// kindSwift identifies a Swift file.
	kindSwift
	// kindJava identifies a Java source file.
	kindJava
	// kindKotlin identifies a Kotlin file.
	kindKotlin
	// kindRust identifies a Rust file.
	kindRust
	// kindGoSource identifies a Go source or module file.
	kindGoSource
	// kindPython identifies a Python file.
	kindPython
	// kindRuby identifies a Ruby file.
	kindRuby
	// kindScala identifies a Scala file.
	kindScala
	// kindGroovy identifies a Groovy file.
	kindGroovy
	// kindGradle identifies a Gradle script written in Groovy or Kotlin.
	kindGradle
	// kindPHP identifies a PHP file.
	kindPHP
	// kindCSource identifies a C or Objective-C source file.
	kindCSource
	// kindCHeader identifies a C-family header file.
	kindCHeader
	// kindCpp identifies a C++ or Objective-C++ source file.
	kindCpp
	// kindCSharp identifies a C# source file.
	kindCSharp
	// kindShell identifies a shell script.
	kindShell
	// kindPowerShell identifies a PowerShell script.
	kindPowerShell
	// kindBatch identifies a Windows batch file.
	kindBatch
	// kindExecutable identifies a Windows program.
	kindExecutable
	// kindLua identifies a Lua file.
	kindLua
	// kindZig identifies a Zig source or ZON file.
	kindZig
	// kindProtobuf identifies a Protocol Buffers definition.
	kindProtobuf
	// kindGraphQL identifies a GraphQL schema or query file.
	kindGraphQL
	// kindCMake identifies a CMake script or CMakeLists.txt.
	kindCMake
	// kindJavaScript identifies a JavaScript file.
	kindJavaScript
	// kindTypeScript identifies a TypeScript file.
	kindTypeScript
	// kindCSS identifies a CSS-family stylesheet.
	kindCSS
	// kindHTML identifies an HTML-family document.
	kindHTML
	// kindXML identifies an XML-family document.
	kindXML
	// kindProperties identifies a properties or environment file.
	kindProperties
	// kindEditorConfig identifies an EditorConfig file.
	kindEditorConfig
	// kindYAML identifies a YAML file.
	kindYAML
	// kindJSON identifies a JSON-family file.
	kindJSON
	// kindTOML identifies a TOML file.
	kindTOML
	// kindCSV identifies a delimited text file.
	kindCSV
	// kindDocker identifies a Docker or Compose file.
	kindDocker
	// kindDatabase identifies a database or SQL file.
	kindDatabase
	// kindGitignore identifies a Git or Docker ignore file.
	kindGitignore
	// kindNodePackage identifies a Node.js package manifest.
	kindNodePackage
	// kindLock identifies a dependency lock file.
	kindLock
	// kindMakefile identifies a Makefile.
	kindMakefile
	// kindMarkdown identifies a Markdown-family document.
	kindMarkdown
	// kindReadme identifies a README file.
	kindReadme
	// kindLicense identifies a license or copyright file.
	kindLicense
	// kindText identifies a plain text file.
	kindText
	// kindI18n identifies a localization strings file.
	kindI18n
	// kindDocument identifies an office document.
	kindDocument
	// kindImage identifies an image file.
	kindImage
	// kindBinary identifies an archive or binary file.
	kindBinary
	// kindSourceFolder identifies a directory explicitly marked as a source root.
	kindSourceFolder
	// kindResourceFolder identifies a directory explicitly marked as a resource root.
	kindResourceFolder
	// kindModuleFolder identifies a directory explicitly marked as a module.
	kindModuleFolder
	// kindPackageFolder identifies a package directory inside a known source root.
	kindPackageFolder
	// kindCount is the number of icon families and is not itself an icon family.
	kindCount
)

// kindIcons stores the light and optional dark icon for each file kind.
var kindIcons = [kindCount][2]*gfx.Icon{
	kindUnknown:        {&Unknown, &UnknownDark},
	kindFolder:         {&Folder, &FolderDark},
	kindExcludedFolder: {&ExcludeRoot, &ExcludeRootDark},
	kindSwift:          {&SwiftLang, &SwiftLangDark},
	kindJava:           {&Java, &JavaDark},
	kindKotlin:         {&Kotlin, nil},
	kindRust:           {&Rust, nil},
	kindGoSource:       {&Go, nil},
	kindPython:         {&Python, nil},
	kindRuby:           {&Ruby, nil},
	kindScala:          {&Scala, nil},
	kindGroovy:         {&Groovy, &GroovyDark},
	kindGradle:         {&Gradle, &GradleDark},
	kindPHP:            {&Php, nil},
	kindCSource:        {&C, &CDark},
	kindCHeader:        {&H, &HDark},
	kindCpp:            {&Cpp, &CppDark},
	kindCSharp:         {&Csharp, &CsharpDark},
	kindShell:          {&Shell, &ShellDark},
	kindPowerShell:     {&Powershell, &PowershellDark},
	kindBatch:          {&Batch, &BatchDark},
	kindExecutable:     {&Executable, &ExecutableDark},
	kindLua:            {&Lua, nil},
	kindZig:            {&Zig, nil},
	kindProtobuf:       {&ProtoFile, &ProtoFileDark},
	kindGraphQL:        {&Graphql, &GraphqlDark},
	kindCMake:          {&Cmake, nil},
	kindJavaScript:     {&JavaScript, &JavaScriptDark},
	kindTypeScript:     {&TypeScript, nil},
	kindCSS:            {&Css, &CssDark},
	kindHTML:           {&Html, &HtmlDark},
	kindXML:            {&Xml, &XmlDark},
	kindProperties:     {&Properties, &PropertiesDark},
	kindEditorConfig:   {&EditorConfig, &EditorConfigDark},
	kindYAML:           {&Yaml, &YamlDark},
	kindJSON:           {&Json, &JsonDark},
	kindTOML:           {&Toml, &TomlDark},
	kindCSV:            {&Csv, &CsvDark},
	kindDocker:         {&Docker, &DockerDark},
	kindDatabase:       {&Sql, &SqlDark},
	kindGitignore:      {&Gitignore, nil},
	kindNodePackage:    {&Nodejs, &NodejsDark},
	kindLock:           {&Lock, &LockDark},
	kindMakefile:       {&Makefile, &MakefileDark},
	kindMarkdown:       {&Markdown, &MarkdownDark},
	kindReadme:         {&Readme, &ReadmeDark},
	kindLicense:        {&License, &LicenseDark},
	kindText:           {&Text, &TextDark},
	kindI18n:           {&I18n, &I18nDark},
	kindDocument:       {&Custom, &CustomDark},
	kindImage:          {&Image, &ImageDark},
	kindBinary:         {&Archive, &ArchiveDark},
	kindSourceFolder:   {&SourceRoot, &SourceRootDark},
	kindResourceFolder: {&ResourcesRoot, &ResourcesRootDark},
	kindModuleFolder:   {&ModuleJava, &ModuleJavaDark},
	kindPackageFolder:  {&Package, &PackageDark},
}

// DirectoryMark identifies a directory role supplied explicitly by the user or by a
// plugin-imported build model. Directory names are not used to guess language layouts.
type DirectoryMark uint8

const (
	// MarkPlain represents an unmarked directory and is the zero value.
	MarkPlain DirectoryMark = iota
	// MarkSources marks a directory as a source root.
	MarkSources
	// MarkResources marks a directory as a resource root.
	MarkResources
	// MarkExcluded marks a directory as excluded from the project tree.
	MarkExcluded
	// MarkModule marks a directory as a module.
	MarkModule
	// MarkPackage marks a directory as a package.
	MarkPackage
)

// ForFile returns the icon for a file basename, using its dark variant when available.
func ForFile(name string, dark bool) gfx.Icon {
	return iconForKind(fileKind(name), dark)
}

// ForLanguage prefers the language mark, then the representative file's icon, then a code glyph.
func ForLanguage(name string, dark bool) gfx.Icon {
	k := fileKind(name)
	switch k {
	case kindGoSource:
		return GoGopher
	case kindRust:
		return RustLogo
	case kindUnknown:
		return icons.FileCode
	}
	return iconForKind(k, dark)
}

// ForDirectory returns the icon for a directory name, using its dark variant when available.
func ForDirectory(name string, dark bool) gfx.Icon {
	return iconForKind(directoryKind(name), dark)
}

// TreeChevron returns the native project's original disclosure icon.
func TreeChevron(expanded, dark bool) gfx.Icon {
	if expanded {
		return iconForVariant(&TreechevronDown, &TreechevronDownDark, dark)
	}
	return iconForVariant(&TreechevronRight, &TreechevronRightDark, dark)
}

// ForDirectoryMark returns the icon for an explicit directory role, treating unknown marks as plain.
func ForDirectoryMark(mark DirectoryMark, dark bool) gfx.Icon {
	iconKind := kindFolder
	switch mark {
	case MarkSources:
		iconKind = kindSourceFolder
	case MarkResources:
		iconKind = kindResourceFolder
	case MarkExcluded:
		iconKind = kindExcludedFolder
	case MarkModule:
		iconKind = kindModuleFolder
	case MarkPackage:
		iconKind = kindPackageFolder
	}
	return iconForKind(iconKind, dark)
}

// ForDirectoryIconName returns the vector icon for a Core-resolved directory icon name: a
// directory role's own folder icon, or the glyph of one of the icons a custom directory type
// can choose. An unknown name is the ordinary folder icon.
func ForDirectoryIconName(name string, dark bool) gfx.Icon {
	switch name {
	case "sources":
		return ForDirectoryMark(MarkSources, dark)
	case "resources":
		return ForDirectoryMark(MarkResources, dark)
	case "excluded":
		return ForDirectoryMark(MarkExcluded, dark)
	case "worktree":
		return icons.GitBranch
	case "module":
		return ForDirectoryMark(MarkModule, dark)
	case "package":
		return ForDirectoryMark(MarkPackage, dark)
	case "tests":
		return icons.Bug
	case "generated", "gear":
		return icons.Settings
	case "star":
		return icons.Sparkles
	case "book":
		return icons.FileText
	case "archive":
		return icons.Archive
	case "database":
		return icons.Server
	default:
		return iconForKind(kindFolder, dark)
	}
}

// ForSourceDirectory returns a package icon for a valid segment inside a known source root,
// unless the directory name identifies an excluded directory.
func ForSourceDirectory(name string, dark bool) gfx.Icon {
	return iconForKind(directoryKindInSourceRoot(name, true), dark)
}

// IsPackageSegmentName reports whether name starts with a Unicode letter, mark, or underscore and
// continues with Unicode letters, marks, numbers, or underscores. These categories preserve
// non-ASCII package names without accepting separators such as dots or hyphens.
func IsPackageSegmentName(name string) bool {
	first := true
	for _, character := range name {
		if first {
			if character != '_' && !unicode.IsLetter(character) && !unicode.IsMark(character) {
				return false
			}
			first = false
			continue
		}
		if character != '_' && !unicode.IsLetter(character) && !unicode.IsMark(character) && !unicode.IsNumber(character) {
			return false
		}
	}
	return !first
}

// ForBreakpoint returns a debugger gutter icon, preferring muted, disabled, verified, then set state.
func ForBreakpoint(enabled, verified, muted, dark bool) gfx.Icon {
	if muted {
		return iconForVariant(&DbMutedBreakpoint, &DbMutedBreakpointDark, dark)
	}
	if !enabled {
		return iconForVariant(&DbDisabledBreakpoint, &DbDisabledBreakpointDark, dark)
	}
	if verified {
		return iconForVariant(&DbVerifiedBreakpoint, &DbVerifiedBreakpointDark, dark)
	}
	return iconForVariant(&DbSetBreakpoint, &DbSetBreakpointDark, dark)
}

// BuildNode identifies a kind of row in the Build tool window's tree. Each kind draws the
// IntelliJ New UI icon of the same node in IntelliJ's Maven and Gradle tool windows.
type BuildNode uint8

const (
	// BuildProject is a project or module of a build system and is the zero value.
	BuildProject BuildNode = iota
	// BuildTaskFolder is a folder of tasks, such as a Maven project's Lifecycle or Plugins.
	BuildTaskFolder
	// BuildTask is a task.
	BuildTask
	// BuildTargets is the folder of a project's targets.
	BuildTargets
	// BuildTarget is a target that a build system builds.
	BuildTarget
	// BuildDependencies is the folder of a project's or a workspace's dependencies.
	BuildDependencies
	// BuildDependency is one dependency.
	BuildDependency
	// BuildTests is the folder of the tests a build system discovered.
	BuildTests
	// buildNodeCount is the number of build node kinds.
	buildNodeCount
)

// buildNodeIcons stores the light and dark icon of each build node kind.
var buildNodeIcons = [buildNodeCount][2]*gfx.Icon{
	BuildProject:      {&Module, &ModuleDark},
	BuildTaskFolder:   {&TaskGroup, &TaskGroupDark},
	BuildTask:         {&Task, &TaskDark},
	BuildTargets:      {&Folder, &FolderDark},
	BuildTarget:       {&Artifact, &ArtifactDark},
	BuildDependencies: {&LibraryFolder, &LibraryFolderDark},
	BuildDependency:   {&Library, &LibraryDark},
	BuildTests:        {&TestGroup, &TestGroupDark},
}

// ForBuildNode returns the icon of a Build tool window row of the given kind, using its dark
// variant when dark is set. An unknown kind gets the icon of a task folder.
func ForBuildNode(node BuildNode, dark bool) gfx.Icon {
	if node >= buildNodeCount {
		node = BuildTaskFolder
	}
	variants := buildNodeIcons[node]
	return iconForVariant(variants[0], variants[1], dark)
}

// symbolKindLimit is one past the largest SymbolKind of the Language Server Protocol, whose
// kinds are numbered 1 (File) through 26 (TypeParameter).
const symbolKindLimit = 27

// symbolKindIcons stores the light and dark IntelliJ New UI node icon of each LSP SymbolKind
// that has one, indexed by the protocol's number. The New UI set has no enum member glyph, so an
// enum member, a named constant value, draws the constant icon; modules, namespaces and packages
// all draw the package icon. Kinds the set has no glyph for, such as File, Struct, String,
// Number, Operator and TypeParameter, have no entry.
var symbolKindIcons = [symbolKindLimit][2]*gfx.Icon{
	2:  {&Package, &PackageDark},         // Module
	3:  {&Package, &PackageDark},         // Namespace
	4:  {&Package, &PackageDark},         // Package
	5:  {&Class, &ClassDark},             // Class
	6:  {&Method, &MethodDark},           // Method
	7:  {&Property, &PropertyDark},       // Property
	8:  {&Field, &FieldDark},             // Field
	9:  {&Constructor, &ConstructorDark}, // Constructor
	10: {&Enum, &EnumDark},               // Enum
	11: {&Interface, &InterfaceDark},     // Interface
	12: {&Function, &FunctionDark},       // Function
	13: {&Variable, &VariableDark},       // Variable
	14: {&Constant, &ConstantDark},       // Constant
	22: {&Constant, &ConstantDark},       // EnumMember
}

// ForSymbolKind returns the icon of a language server symbol of the given LSP SymbolKind, using
// its dark variant when dark is set. It reports false for a kind that has no icon, including a
// number outside the protocol's range; the caller then draws its own fallback.
func ForSymbolKind(symbolKind int, dark bool) (gfx.Icon, bool) {
	if symbolKind <= 0 || symbolKind >= symbolKindLimit {
		return gfx.Icon{}, false
	}
	variants := symbolKindIcons[symbolKind]
	if variants[0] == nil {
		return gfx.Icon{}, false
	}
	return iconForVariant(variants[0], variants[1], dark), true
}

// fileKind selects the icon family for a file basename.
func fileKind(name string) kind {
	lowerName := strings.ToLower(name)
	if lowerName == ".gitignore" || lowerName == ".gitattributes" || lowerName == ".dockerignore" {
		return kindGitignore
	}
	if lowerName == "package.json" {
		return kindNodePackage
	}
	if lowerName == "package-lock.json" || lowerName == "npm-shrinkwrap.json" ||
		lowerName == "pnpm-lock.yaml" || lowerName == "bun.lockb" {
		return kindLock
	}
	if lowerName == "go.mod" || lowerName == "go.sum" || lowerName == "go.work" || lowerName == "go.work.sum" {
		return kindGoSource
	}
	if lowerName == "makefile" || lowerName == "gnumakefile" {
		return kindMakefile
	}
	// CMakeLists.txt needs a name check because its extension is that of plain text.
	if lowerName == "cmakelists.txt" {
		return kindCMake
	}
	stem, ext := splitExt(lowerName)
	if stem == "readme" {
		return kindReadme
	}
	if stem == "license" || stem == "licence" || stem == "copying" || strings.HasPrefix(stem, "license-") {
		return kindLicense
	}
	if lowerName == ".editorconfig" {
		return kindEditorConfig
	}
	if lowerName == "dockerfile" || strings.HasPrefix(lowerName, "dockerfile.") ||
		lowerName == "compose.yaml" || lowerName == "compose.yml" ||
		lowerName == "docker-compose.yaml" || lowerName == "docker-compose.yml" {
		return kindDocker
	}
	// Environment files need a name check because ".env.local" has the extension "local".
	if lowerName == ".env" || strings.HasPrefix(lowerName, ".env.") {
		return kindProperties
	}
	switch ext {
	case "lock":
		return kindLock
	case "mk", "mak":
		return kindMakefile
	case "swift":
		return kindSwift
	case "java":
		return kindJava
	case "gradle":
		return kindGradle
	case "kt", "kts":
		if strings.HasSuffix(lowerName, ".gradle.kts") {
			return kindGradle
		}
		return kindKotlin
	case "rs":
		return kindRust
	case "go":
		return kindGoSource
	case "py", "pyw", "pyi":
		return kindPython
	case "rb", "rake", "gemspec":
		return kindRuby
	case "scala", "sc":
		return kindScala
	case "groovy":
		return kindGroovy
	case "php", "phtml":
		return kindPHP
	case "c", "m":
		return kindCSource
	case "h", "hh", "hpp", "hxx":
		return kindCHeader
	case "cpp", "cc", "cxx", "mm":
		return kindCpp
	case "cs":
		return kindCSharp
	case "js", "jsx", "mjs", "cjs":
		return kindJavaScript
	case "ts", "tsx", "mts", "cts":
		return kindTypeScript
	case "sh", "zsh", "bash", "fish":
		return kindShell
	case "ps1", "psm1", "psd1", "ps1xml", "psc1", "pssc":
		return kindPowerShell
	case "bat", "cmd":
		return kindBatch
	case "exe":
		return kindExecutable
	case "lua":
		return kindLua
	case "zig", "zon":
		return kindZig
	case "proto":
		return kindProtobuf
	case "graphql", "gql":
		return kindGraphQL
	case "cmake":
		return kindCMake
	case "css", "scss", "sass", "less":
		return kindCSS
	case "html", "htm", "xhtml", "vue", "svelte":
		return kindHTML
	case "toml":
		return kindTOML
	case "xml", "xsd", "wsdl":
		return kindXML
	case "properties", "ini", "cfg", "conf", "env":
		return kindProperties
	case "yml", "yaml":
		return kindYAML
	case "json", "json5", "jsonl", "jsonlines", "ndjson", "ldjson":
		return kindJSON
	case "db", "sqlite", "sqlite3", "sql", "mv":
		return kindDatabase
	case "md", "markdown", "rst", "adoc":
		return kindMarkdown
	case "txt", "log":
		return kindText
	case "strings":
		return kindI18n
	case "doc", "docx", "ppt", "pptx":
		return kindDocument
	case "csv", "tsv":
		return kindCSV
	case "png", "jpg", "jpeg", "gif", "webp", "svg", "ico", "bmp", "tiff", "wbmp":
		return kindImage
	case "zip", "gz", "tar", "so", "dylib", "dll", "icns", "pdf", "woff", "woff2", "ttf", "otf":
		return kindBinary
	default:
		return kindUnknown
	}
}

// directoryKind selects the icon family for a directory name.
func directoryKind(name string) kind {
	return directoryKindInSourceRoot(name, false)
}

// hiddenDirectoryNames are the names SetHiddenDirectoryNames last set, ASCII lower case, sorted.
var hiddenDirectoryNames atomic.Pointer[[]string]

// SetHiddenDirectoryNames sets the folder names whose folders take the excluded-folder icon at
// any depth: the names Core hides by default because an enabled plugin declares them, which a
// tree lists only where the user turned the default off. Names match ignoring ASCII case, as
// Core compares them. It reports whether the names differ from the ones set before.
func SetHiddenDirectoryNames(names []string) bool {
	lowered := make([]string, 0, len(names))
	for _, name := range names {
		lowered = append(lowered, lowerASCII(name))
	}
	slices.Sort(lowered)
	lowered = slices.Compact(lowered)
	var before []string
	if previous := hiddenDirectoryNames.Swap(&lowered); previous != nil {
		before = *previous
	}
	return !slices.Equal(before, lowered)
}

// isHiddenDirectoryName reports whether name is one of the names SetHiddenDirectoryNames set.
func isHiddenDirectoryName(name string) bool {
	names := hiddenDirectoryNames.Load()
	if names == nil {
		return false
	}
	_, found := slices.BinarySearch(*names, lowerASCII(name))
	return found
}

// lowerASCII lowers the ASCII letters of name only, leaving other runes as they are.
func lowerASCII(name string) string {
	return strings.Map(func(r rune) rune {
		if 'A' <= r && r <= 'Z' {
			return r + 'a' - 'A'
		}
		return r
	}, name)
}

// directoryKindInSourceRoot checks exclusions before considering package names inside source roots.
func directoryKindInSourceRoot(name string, insideSourceRoot bool) kind {
	if isHiddenDirectoryName(name) {
		return kindExcludedFolder
	}
	if insideSourceRoot && IsPackageSegmentName(name) {
		return kindPackageFolder
	}
	return kindFolder
}

// splitExt separates a base name at its last dot, as NSString does: a name whose only dot
// leads it (".bashrc") or that ends in a dot has no extension, and its stem is the whole name.
func splitExt(name string) (stem, ext string) {
	dot := strings.LastIndexByte(name, '.')
	if dot <= 0 || dot == len(name)-1 {
		return name, ""
	}
	return name[:dot], name[dot+1:]
}

// iconForKind returns a kind's light icon unless a requested dark variant exists.
func iconForKind(iconKind kind, dark bool) gfx.Icon {
	variants := kindIcons[iconKind]
	return iconForVariant(variants[0], variants[1], dark)
}

// iconForVariant returns a dark asset when available and otherwise preserves the light asset.
func iconForVariant(light, darkVariant *gfx.Icon, dark bool) gfx.Icon {
	if dark && darkVariant != nil {
		return *darkVariant
	}
	return *light
}
