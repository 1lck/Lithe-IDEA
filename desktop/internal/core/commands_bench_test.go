package core

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const (
	benchFiles   = 2000
	benchCommits = 200
	benchChanges = 200
)

// benchRepository is a repository of benchFiles files in folders of 100 and long.txt of 2,000
// lines, with benchCommits commits, benchChanges changed files and 100 branches.
func benchRepository(b *testing.B) string {
	b.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		b.Fatal(err)
	}
	root, config := b.TempDir(), filepath.Join(b.TempDir(), "gitconfig")
	if err := os.WriteFile(config, []byte("[user]\n\tname = Bench\n\temail = bench@example.invalid\n[gc]\n\tauto = 0\n"), 0o600); err != nil {
		b.Fatal(err)
	}
	// Core starts git itself, so the machine's configuration is kept out of its commands too.
	b.Setenv("GIT_CONFIG_GLOBAL", config)
	b.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	git := func(stdin string, args ...string) {
		command := exec.Command("git", args...)
		command.Dir, command.Stdin = root, strings.NewReader(stdin)
		if output, err := command.CombinedOutput(); err != nil {
			b.Fatalf("git %s: %v\n%s", args[0], err, output)
		}
	}
	write := func(path, text string) {
		path = filepath.Join(root, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			b.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			b.Fatal(err)
		}
	}
	for i := range benchFiles {
		write(benchFile(i), fmt.Sprintf("package sample\n\nconst value%d = %d\n", i, i))
	}
	long := func(round string) string {
		var text strings.Builder
		for line := range 2000 {
			if line%10 == 0 {
				fmt.Fprintf(&text, "line %d %s\n", line, round)
			} else {
				fmt.Fprintf(&text, "line %d\n", line)
			}
		}
		return text.String()
	}
	write("long.txt", long("before"))
	git("", "init", "-q")
	git("", "symbolic-ref", "HEAD", "refs/heads/main")
	git("", "add", ".")
	git("", "commit", "-q", "-m", "base")
	// One fast-import instead of a process for each commit and branch.
	var stream strings.Builder
	for i := range benchCommits - 1 {
		fmt.Fprintf(&stream, "commit refs/heads/main\ncommitter Bench <bench@example.invalid> %d +0000\ndata 6\nchange\n", 2000000000+i)
		if i == 0 {
			stream.WriteString("from refs/heads/main^0\n")
		}
		fmt.Fprintf(&stream, "M 100644 inline history.txt\ndata 4\n%04d\n", i)
	}
	for i := range 100 {
		fmt.Fprintf(&stream, "reset refs/heads/team%d/topic%03d\nfrom refs/heads/main^0\n", i/10, i)
	}
	git(stream.String(), "fast-import", "--quiet")
	git("", "reset", "-q", "--hard")
	for i := range benchChanges {
		write(benchFile(i*10), "package sample\n\n// changed\n")
	}
	write("long.txt", long("after"))
	return root
}

func benchFile(i int) string { return fmt.Sprintf("src/pkg%02d/file%04d.go", i/100, i) }

// BenchmarkCoreCommand measures the Core commands the workbench sends most, through the bridge
// the app uses, so a new Core revision is compared together with the JSON on both sides. Git
// commands start git, and their time includes it.
func BenchmarkCoreCommand(b *testing.B) {
	client, root := NewClient(), benchRepository(b)
	history, err := client.GitHistoryPage(b.Context(), root, "", "", 100, 0)
	if err != nil {
		b.Fatal(err)
	}
	folder := make([]string, benchFiles/100)
	for i := range folder {
		folder[i] = fmt.Sprintf("src/pkg%02d", i)
	}
	tree := ProjectTreeQuery{Compact: true, Nodes: []ProjectTreeNode{{Open: true, Folder: true, Listed: true}}}
	for i := range 20000 {
		tree.Nodes = append(tree.Nodes, ProjectTreeNode{Path: fmt.Sprintf("file%05d.go", i), Depth: 1})
	}
	graph := GraphRequest{}
	for i := range 5000 {
		graph.Commits = append(graph.Commits, GraphCommit{Hash: fmt.Sprintf("%040x", i+1), ParentHashes: []string{fmt.Sprintf("%040x", i+2)}})
	}
	var markdown strings.Builder
	toc := MarkdownTocRequest{BlockCount: 1500, Numbering: true, Query: "Section"}
	for i := range 500 {
		toc.Headings = append(toc.Headings, MarkdownTocHeadingInput{
			Level: 2, Text: fmt.Sprintf("Section %d", i), BlockIndex: 3 * i, Start: markdown.Len(), Line: 8*i + 1,
		})
		fmt.Fprintf(&markdown, "## Section %d\n\nSome *text* with `code` and a [link](page.md).\n\n```go\nfunc f%d() {}\n```\n\n", i, i)
	}
	markdownSource := sliceTextSource(markdown.String())
	completions := make([]CompletionMergeList, 2)
	for i := range 4000 {
		completions[i%2].Labels = append(completions[i%2].Labels, fmt.Sprintf("candidate%04d", i/3))
	}
	global := `{"server":"example.plugin:sample","servers":{"example.plugin:sample":{"arguments":["--stdio"],"environment":{"MODE":"fast"}}}}`
	project := `{"servers":{"example.plugin:sample":{"workspaceConfiguration":{"check":true},"script":{"path":"scripts/tune.sh"}}}}`
	serverRequest := ServerConfigurationRequest{
		Candidates: []ServerCandidate{{PluginID: "example.plugin", ServerID: "sample", DisplayName: "Sample"}},
		Layers:     ServerLayers{Global: &global, Project: &project}, ProjectCodeAllowed: true,
	}
	outputWindow := strings.Repeat("build complete!\n", 2048)
	outputPage := map[string]any{"operation": "workspaceOutputPage", "operationID": "build-1", "first": 0, "length": len(outputWindow), "offset": 0, "text": outputWindow}
	want := func(what string, got, atLeast int, err error) error {
		if err == nil && got < atLeast {
			err = fmt.Errorf("%d %s, want at least %d", got, what, atLeast)
		}
		return err
	}
	for _, command := range []struct {
		name string
		run  func(ctx context.Context) error
	}{
		{"WorkspaceOutputPage/32KiB", func(ctx context.Context) error {
			var result struct{ Output string }
			err := client.PluginWorkflow(ctx, outputPage, &result)
			return want("output bytes", len(result.Output), 32<<10, err)
		}},
		{"GitStatus/2000files", func(ctx context.Context) error {
			status, err := client.GitStatus(ctx, root)
			return want("changes", len(status.Changes), benchChanges, err)
		}},
		{"GitDiff/2000lines", func(ctx context.Context) error {
			files, err := client.GitDiff(ctx, GitDiffRequest{Root: root, Path: "long.txt", WholeFile: true})
			return want("diffs", len(files), 1, err)
		}},
		{"GitHistoryPage/100", func(ctx context.Context) error {
			page, err := client.GitHistoryPage(ctx, root, "", "", 100, 0)
			if err == nil && page.NextCursor != "" {
				_, err = client.CloseGitHistoryCursor(ctx, root, page.NextCursor)
			}
			return want("commits", len(page.Commits), 100, err)
		}},
		{"GitCommitFiles", func(ctx context.Context) error {
			files, err := client.GitCommitFiles(ctx, root, history.Commits[0].Hash)
			return want("files", len(files), 1, err)
		}},
		{"GitReferences/100", func(ctx context.Context) error {
			refs, err := client.GitReferences(ctx, root)
			return want("references", len(refs.References), 100, err)
		}},
		{"GitBlame/2000lines", func(ctx context.Context) error {
			lines, err := client.GitBlame(ctx, root, "long.txt")
			return want("lines", len(lines), 2000, err)
		}},
		{"GitGraph/5000", func(ctx context.Context) error {
			result, err := client.GitGraph(ctx, graph)
			return want("rows", len(result.Rows), 5000, err)
		}},
		{"ListDirectories/2000files", func(ctx context.Context) error {
			listings, err := client.ListDirectories(ctx, root, folder)
			return want("folders", len(listings), len(folder), err)
		}},
		{"ReadFile/2000lines", func(ctx context.Context) error {
			file, err := client.ReadWorkspaceFile(ctx, root, "long.txt", nil)
			return want("bytes", file.ByteCount, 2000, err)
		}},
		{"ProjectTreeRows/20000", func(ctx context.Context) error {
			rows, err := client.ProjectTreeRows(ctx, tree)
			return want("rows", len(rows.Rows), 20000, err)
		}},
		{"ServerConfigurationResolve", func(ctx context.Context) error {
			result, err := client.ResolveServerConfiguration(ctx, serverRequest)
			return want("servers", len(result.Servers), 1, err)
		}},
		{"ServerConfigurationEdit", func(ctx context.Context) error {
			text, err := client.EditServerConfiguration(ctx, &project, []ServerConfigurationEdit{{Kind: "select", Server: "example.plugin:sample"}})
			return want("bytes", len(text), len(project), err)
		}},
		{"MarkdownEditPlan", func(ctx context.Context) error {
			items, err := client.MarkdownEditPlan(ctx, MarkdownEditRequest{Action: "slash", Source: "/table", SelectionStart: 6})
			return want("templates", len(items), 1, err)
		}},
		{"MarkdownStats/500", func(ctx context.Context) error {
			stats, err := client.MarkdownStatsChunks(ctx, markdownSource)
			return want("code lines", stats.CodeLines, 1500, err)
		}},
		{"MarkdownOutline/500", func(ctx context.Context) error {
			symbols, err := client.MarkdownOutline(ctx, markdown.String())
			return want("headings", len(symbols), 500, err)
		}},
		{"MarkdownToc/500", func(ctx context.Context) error {
			projection, err := client.MarkdownToc(ctx, toc)
			return want("visible headings", len(projection.VisibleRows), 500, err)
		}},
		{"ClassifyNavigationTarget", func(ctx context.Context) error {
			target, err := client.ClassifyNavigationTarget(ctx, NavigationTargetClassificationRequest{
				Platform: "posix", WorkspaceRoot: "/work/project", Path: "/lib/source.go", LanguageID: "go", SourceLanguageID: "go",
			})
			if err == nil && (target.Classification != NavigationTargetExternalReadOnly || !target.IsReadOnly) {
				return fmt.Errorf("unexpected navigation classification: %+v", target)
			}
			return err
		}},
		{"HoverDoc", func(ctx context.Context) error {
			doc, err := client.RenderHoverDoc(ctx, []byte(markdown.String()[:2000]), true, "go")
			return want("blocks", len(doc.Blocks), 1, err)
		}},
		{"MergeCompletions/4000", func(ctx context.Context) error {
			merged, err := client.MergeCompletions(ctx, completions)
			return want("lists", len(merged.Keep), 2, err)
		}},
	} {
		b.Run(command.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if err := command.run(b.Context()); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
