package workbench

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

// hasTagReference reports whether refs includes at least one tag reference, so
// repositories without tags avoid an extra git.tags process invocation.
func hasTagReference(refs []core.GitReference) bool {
	for i := range refs {
		if refs[i].Kind == "tag" {
			return true
		}
	}
	return false
}

func indexGitTags(tags []core.GitTag) map[string]core.GitTag {
	if len(tags) == 0 {
		return nil
	}
	indexed := make(map[string]core.GitTag, len(tags))
	for _, tag := range tags {
		indexed[tag.Name] = tag
	}
	return indexed
}

// readGitTags fetches tag metadata from Core only when refs contains a tag.
func readGitTags(ctx context.Context, kernel Kernel, root string, refs core.GitReferences) (map[string]core.GitTag, error) {
	if kernel == nil || !hasTagReference(refs.References) {
		return nil, nil
	}
	tags, err := kernel.GitTags(ctx, root)
	if err != nil {
		return nil, err
	}
	return indexGitTags(tags), nil
}

func shortTagTarget(targetID string) string {
	trimmed := strings.TrimSpace(targetID)
	if len(trimmed) > 7 {
		return trimmed[:7]
	}
	return trimmed
}

// formatTagDate renders an ISO-8601 creator date in its own timezone offset so
// formatting stays deterministic across machines and CI environments.
func formatTagDate(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	parsed, err := time.Parse(time.RFC3339, trimmed)
	if err != nil {
		return trimmed
	}
	return parsed.Format("2006-01-02 15:04")
}

func tagMessageSingleLine(msg *string) string {
	if msg == nil {
		return ""
	}
	return strings.Join(strings.Fields(*msg), " ")
}

func tagRowTrailing(tag core.GitTag) string {
	if tag.IsAnnotated {
		if msg := tagMessageSingleLine(tag.Message); msg != "" {
			return msg
		}
	}
	return shortTagTarget(tag.TargetID)
}

func (a *App) tagSummaryLine(tag core.GitTag) string {
	hash := shortTagTarget(tag.TargetID)
	if tag.IsAnnotated {
		return i18n.SharedFormat(a.language(), "desktop.tags.summaryAnnotated", map[string]string{"hash": hash})
	}
	return i18n.SharedFormat(a.language(), "desktop.tags.summaryLightweight", map[string]string{"hash": hash})
}

func (a *App) tagDetailLines(tag core.GitTag) []string {
	lang := a.language()
	lines := []string{a.tagSummaryLine(tag)}
	if date := formatTagDate(tag.Date); date != "" {
		lines = append(lines, i18n.SharedFormat(lang, "desktop.tags.createdDate", map[string]string{"date": date}))
	}
	if tag.IsAnnotated {
		if msg := tagMessageSingleLine(tag.Message); msg != "" {
			lines = append(lines, i18n.SharedFormat(lang, "desktop.tags.annotationMessage", map[string]string{"message": msg}))
		}
	}
	return lines
}

func (a *App) tagTooltip(tag core.GitTag) string {
	return strings.Join(a.tagDetailLines(tag), "\n")
}

func (p *project) logTagForRow(r logRefRow) (core.GitTag, bool) {
	if p == nil || r.ref == nil || r.ref.Kind != "tag" {
		return core.GitTag{}, false
	}
	if r.kind == logRefForeign {
		tag, ok := p.nested.references[r.repo].tags[r.ref.ShortName]
		return tag, ok
	}
	tag, ok := p.log.tags[r.ref.ShortName]
	return tag, ok
}

func (p *project) logTagForRoot(root, name string) (core.GitTag, bool) {
	if p == nil || name == "" {
		return core.GitTag{}, false
	}
	if root == "" || root == p.logRepositoryRoot() {
		tag, ok := p.log.tags[name]
		return tag, ok
	}
	for _, repo := range p.workspaceRepositories() {
		if repo.root == root {
			tag, ok := p.nested.references[repo.id].tags[name]
			return tag, ok
		}
	}
	return core.GitTag{}, false
}

func (a *App) logTagReadFailure(err error) {
	if err == nil {
		return
	}
	// log-exempt: 用户取消：取消或项目关闭时放弃标签元数据读取。
	if errors.Is(err, context.Canceled) {
		return
	}
	a.backgroundFailed("git_tags", err)
}
