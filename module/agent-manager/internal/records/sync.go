package records

import (
	"context"
	"errors"

	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/sessions"
)

// target names an agent.
type target struct{ PluginID, AgentID string }

func (t target) key() string { return t.PluginID + "/" + t.AgentID }

// sync reads what the agent wrote since the last time.
func (r *Records) sync(ctx context.Context, request target) (agents.SyncReport, error) {
	report := agents.SyncReport{TruncatedSources: []string{}}
	release, err := r.exclusive(ctx)
	if err != nil {
		return report, err
	}
	defer release()
	at, err := r.at()
	if err != nil {
		return report, err
	}
	known, err := r.readable(request.key())
	if err != nil {
		return report, err
	}
	sources := at.sources(known)
	conversion, err := at.openConversion(ctx, known.Key, sources)
	if err != nil {
		return report, err
	}
	// Whatever happens, only the converted files the cache has records of stay.
	defer func() { r.reportFailure("agent_conversion", conversion.close(ctx, at.store)) }()

	var files []string
	for i := range sources {
		from := &sources[i]
		if from.converted() {
			converted, err := r.convert(ctx, at, known, from, conversion)
			if err != nil {
				return report, err
			}
			files = append(files, converted...)
			continue
		}
		found := from.written.Discover(at.cache)
		if found.Truncated {
			report.TruncatedSources = append(report.TruncatedSources, from.ID)
		}
		report.UnreadableEntries += found.Unreadable
		for _, path := range found.Files {
			if !forConverter(sources, path) {
				files = append(files, path)
			}
		}
	}

	parser := &parser{records: r, at: at, known: known, sources: sources}
	var done sessions.SyncReport
	if conversion != nil {
		done, err = at.store.SyncSnapshot(ctx, known.Key, files, parser, func() error { return r.authorized(known) })
		if err == nil {
			parser.committed = newer(parser.committed, parser.converted)
		}
	} else {
		done, err = at.store.Sync(ctx, known.Key, files, parser)
	}
	if parser.committed != nil {
		r.keepLimits(known.Key, *parser.committed)
	}
	if err != nil {
		return report, err
	}
	if done.Failed > 0 {
		r.failed("agent_session_files", &coreapi.Error{Code: done.Failures[0].Code})
	}
	report.FilesListed, report.FilesUnchanged, report.FilesRead = done.Listed, done.Unchanged, done.Read
	report.FilesRestarted, report.FilesRemoved, report.FilesFailed = done.Restarted, done.Removed, done.Failed
	report.BytesRead, report.SkippedLines = int64(done.BytesRead), int(done.SkippedLines)
	report.Sessions, report.Calls, report.Spans = done.Sessions, done.Calls, done.Spans
	return report, nil
}

func (r *Records) reportFailure(operation string, err error) {
	if err != nil && !errors.Is(err, context.Canceled) {
		r.failed(operation, err)
	}
}

type forgotten struct {
	Files int `json:"files"`
}

// forget drops everything about the sessions of an agent, as when the user withdraws access to
// them. The prices and alerts the user set stay for when its plugin comes back.
func (r *Records) forget(ctx context.Context, request target) (forgotten, error) {
	release, err := r.exclusive(ctx)
	if err != nil {
		return forgotten{}, err
	}
	defer release()
	at, err := r.at()
	if err != nil {
		return forgotten{}, err
	}
	key := request.key()
	files, err := at.store.RemoveAgent(ctx, key)
	if err != nil {
		return forgotten{}, err
	}
	r.reportFailure("agent_conversion", at.removeConversion(ctx, key))
	r.titles.forget(key)

	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.limits[key]; ok {
		delete(r.limits, key)
		r.reportFailure("agent_rate_limits", r.saveLimits(at.cache))
	}
	r.reportFailure("agent_rate_limits", r.kept.forgetHistory(key))
	r.reportFailure("agent_archive", r.kept.forgetArchived(key))
	return forgotten{files}, nil
}
