package records

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/atomicfile"
	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
	"github.com/1lck/Lithe-IDEA/desktop/internal/filelock"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/adapter"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/sessions"
)

// A CLI may not write JSON lines. Its plugin then converts all of its files at once, to files Lithe
// keeps below session-snapshots in a directory of the agent and the source, each in one named by its
// digest. Scans and reads work on them as on those of any other agent.

const (
	convertTimeout = time.Minute

	maxInputs         = 1024
	maxConvertedFiles = 4096
	maxConvertedFile  = 8 << 20
	maxConverted      = 16 << 20
	maxConvertedName  = 128
	maxConvertParams  = 1 << 20
	maxConvertedPages = 256
	maxConvertedPage  = 1 << 20
	maxPageCursor     = 128
)

func invalidConversion() error {
	return agents.Refuse(coreapi.CodeParseFailed, "agentSessions.invalidConversion", "The converter returned an invalid JSON Lines snapshot.")
}

func conversionLimit() error {
	return agents.Refuse(coreapi.CodeInvalidRequest, "agentSessions.conversionLimit", "The session conversion exceeds a file count or byte limit.")
}

func conversionTimeout() error {
	return agents.Refuse(coreapi.CodeProcessFailed, "agentSessions.conversionTimeout", "The agent session converter timed out.")
}

func conversionCacheFailed() error {
	return agents.Refuse(coreapi.CodePermissionDenied, "agentSessions.conversionCacheFailed", "The private session snapshot cache is unavailable or unsafe.")
}

func digestOf(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

func (at *place) convertedFiles(key string) string {
	return filepath.Join(at.cache, sessions.SnapshotDirectory, digestOf(key))
}

// conversion holds the converted files of an agent, for no other process to change them.
type conversion struct {
	key, directory string
	committed      []string
	unlock         func() error
}

// openConversion is nil for an agent without converted files. One that had some keeps the lock too,
// as its old ones are to be deleted.
func (at *place) openConversion(ctx context.Context, key string, sources []rooted) (*conversion, error) {
	directory := at.convertedFiles(key)
	if _, err := os.Lstat(directory); err != nil && !slices.ContainsFunc(sources, func(s rooted) bool { return s.converted() }) {
		return nil, nil
	}
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return nil, conversionCacheFailed()
	}
	unlock, err := filelock.TryAcquire(filepath.Join(directory, ".lock"))
	if errors.Is(err, filelock.ErrBusy) {
		return nil, agents.Refuse(coreapi.CodeProcessFailed, "agentSessions.conversionBusy", "Another session conversion is in progress.")
	}
	if err != nil {
		return nil, conversionCacheFailed()
	}
	committed, err := at.store.SnapshotPaths(ctx, key)
	if err != nil {
		return nil, errors.Join(err, unlock())
	}
	return &conversion{key: key, directory: directory, committed: committed, unlock: unlock}, nil
}

// close deletes the converted files the cache has no records of, also those of a conversion that did
// not finish.
func (c *conversion) close(ctx context.Context, store *sessions.Store) error {
	if c == nil {
		return nil
	}
	keep, err := store.SnapshotPaths(context.WithoutCancel(ctx), c.key)
	if err == nil {
		err = c.prune(keep)
	}
	return errors.Join(err, c.unlock())
}

func (c *conversion) prune(keep []string) error {
	root, err := os.OpenRoot(c.directory)
	if err != nil {
		return err
	}
	defer root.Close()
	live := map[string]bool{}
	for _, path := range keep {
		if directory, err := filepath.Rel(c.directory, filepath.Dir(path)); err == nil {
			live[directory] = true
		}
	}
	found, err := fs.Glob(root.FS(), "*/*")
	if err != nil {
		return err
	}
	for _, directory := range found {
		if directory = filepath.FromSlash(directory); !live[directory] {
			err = errors.Join(err, root.RemoveAll(directory))
		}
	}
	return err
}

func (at *place) removeConversion(ctx context.Context, key string) error {
	held, err := at.openConversion(ctx, key, nil)
	if held == nil {
		return err
	}
	return errors.Join(held.prune(nil), held.unlock())
}

// convertedFile is a file as a converter returns it.
type convertedFile struct{ Name, Content string }

// convert has the plugin convert the files of from and answers the paths of the converted ones.
func (r *Records) convert(ctx context.Context, at *place, known *agent, from *rooted, held *conversion) ([]string, error) {
	inputs, err := from.written.Inputs(at.cache, maxInputs)
	if err != nil || len(inputs) == 0 {
		return nil, err
	}
	ctx, cancel := context.WithTimeoutCause(ctx, convertTimeout, conversionTimeout())
	defer cancel()
	call := func(params map[string]any) (json.RawMessage, error) {
		if encoded, err := json.Marshal(params); err != nil || len(encoded) > maxConvertParams {
			return nil, conversionLimit()
		}
		if err := r.authorized(known); err != nil {
			return nil, err
		}
		answer, err := r.ask(ctx, known, from.Convert, params, convertTimeout)
		if ctx.Err() != nil {
			return nil, context.Cause(ctx)
		}
		return answer, cmp.Or(convertFailure(err), r.authorized(known))
	}
	params := map[string]any{"agentID": known.AgentID, "sourceID": from.ID, "paths": inputs}
	var files []convertedFile
	var paths []string
	if from.Paged {
		files, paths, err = convertPages(params, knownFiles(from.directory, held.committed), call)
	} else {
		var answer json.RawMessage
		if answer, err = call(params); err == nil {
			files, err = decodeConversion(answer)
		}
	}
	if err != nil {
		return nil, err
	}
	for _, file := range files {
		if ctx.Err() != nil {
			return nil, context.Cause(ctx)
		}
		content := []byte(file.Content)
		path := filepath.Join(from.directory, sessions.SnapshotDigest(file.Name, content), file.Name)
		// The directory is the digest, so a file that is intact there is this one.
		if _, err := sessions.ReadSnapshot(path); err != nil {
			if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o700), atomicfile.Write(path, content, 0o600)); err != nil {
				return nil, conversionCacheFailed()
			}
		}
		paths = append(paths, path)
	}
	return paths, nil
}

func convertFailure(err error) error {
	var failure *adapter.Failure
	switch {
	case err == nil:
		return nil
	case !errors.As(err, &failure):
	case failure.Code == adapter.Unavailable:
		return backendUnavailable()
	case failure.Code == "plugin.function.invalidResult":
		return conversionLimit()
	case failure.Code == "plugin.function.timeout" || failure.Code == "requestTimeout":
		return conversionTimeout()
	}
	return agents.Refuse(coreapi.CodeProcessFailed, "agentSessions.convertFailed", "The agent plugin could not convert its session files.")
}

func decodeConversion(data json.RawMessage) ([]convertedFile, error) {
	var answer struct{ Files []convertedFile }
	if decode(data, &answer) != nil || answer.Files == nil {
		return nil, invalidConversion()
	}
	return answer.Files, checkConverted(answer.Files)
}

func checkConverted(files []convertedFile) error {
	if len(files) > maxConvertedFiles {
		return conversionLimit()
	}
	names, total := map[string]bool{}, 0
	for _, file := range files {
		total += len(file.Content)
		if len(file.Name) > maxConvertedName || len(file.Content) > maxConvertedFile || total > maxConverted {
			return conversionLimit()
		}
		folded := strings.ToLower(file.Name)
		if !validConvertedName(file.Name) || names[folded] || !validLines(file.Content) {
			return invalidConversion()
		}
		names[folded] = true
	}
	return nil
}

func validConvertedName(name string) bool {
	_, err := pluginpkg.ValidatePath(name)
	return err == nil && strings.HasSuffix(name, ".jsonl") && name[0] != '.' && !strings.ContainsAny(name, `/<>"|?*`)
}

func validLines(content string) bool {
	if !strings.HasSuffix(content, "\n") {
		return false
	}
	for line := range strings.Lines(content) {
		if !json.Valid([]byte(line)) {
			return false
		}
	}
	return true
}

// knownFile is a converted file of before, which a converter need not send again.
type knownFile struct {
	path, hash string
	size       int
}

// knownFiles are the committed files below directory that are intact, by name.
func knownFiles(directory string, committed []string) map[string]knownFile {
	found, room := map[string]knownFile{}, maxConvertParams/2
	for _, path := range committed {
		name := filepath.Base(path)
		if filepath.Dir(filepath.Dir(path)) != directory || !validConvertedName(name) {
			continue
		}
		content, err := sessions.ReadSnapshot(path)
		if err != nil {
			continue
		}
		// `"name":"hash",`
		if room -= len(name) + sha256.Size*2 + 6; room < 0 {
			break
		}
		found[name] = knownFile{path, digestOf(string(content)), len(content)}
	}
	return found
}

// convertedPage has the files of a page. A file that goes on in the next item has more.
type convertedPage struct {
	Files []struct {
		Name      string
		Content   *string
		More      bool
		Unchanged bool
	}
	NextCursor *string
}

// convertPages calls a converter until it has no next page. It answers the new files, and the paths
// of those it says did not change.
func convertPages(params map[string]any, before map[string]knownFile, call func(map[string]any) (json.RawMessage, error)) ([]convertedFile, []string, error) {
	hashes := map[string]string{}
	for name, file := range before {
		hashes[name] = file.hash
	}
	next := maps.Clone(params)
	next["known"] = hashes
	files, unchanged := []convertedFile{}, []string{}
	names, cursors, open, total := map[string]bool{}, map[string]bool{}, false, 0
	for range maxConvertedPages {
		data, err := call(next)
		if err != nil {
			return nil, nil, err
		}
		if len(data) > maxConvertedPage {
			return nil, nil, conversionLimit()
		}
		var page convertedPage
		if decode(data, &page) != nil || page.Files == nil {
			return nil, nil, invalidConversion()
		}
		for _, item := range page.Files {
			if open {
				last := &files[len(files)-1]
				if item.Name != last.Name || item.Content == nil || item.Unchanged || !validLines(*item.Content) {
					return nil, nil, invalidConversion()
				}
				if total += len(*item.Content); total > maxConverted || len(last.Content)+len(*item.Content) > maxConvertedFile {
					return nil, nil, conversionLimit()
				}
				last.Content += *item.Content
				open = item.More
				continue
			}
			if folded := strings.ToLower(item.Name); names[folded] {
				return nil, nil, invalidConversion()
			} else if names[folded] = true; len(names) > maxConvertedFiles {
				return nil, nil, conversionLimit()
			}
			if item.Unchanged {
				file, ok := before[item.Name]
				if !ok || item.Content != nil || item.More {
					return nil, nil, invalidConversion()
				}
				total += file.size
				unchanged = append(unchanged, file.path)
			} else if item.Content == nil {
				return nil, nil, invalidConversion()
			} else {
				total += len(*item.Content)
				files, open = append(files, convertedFile{item.Name, *item.Content}), item.More
			}
			if total > maxConverted {
				return nil, nil, conversionLimit()
			}
		}
		if page.NextCursor == nil {
			if open {
				return nil, nil, invalidConversion()
			}
			return files, unchanged, checkConverted(files)
		}
		cursor := *page.NextCursor
		if cursor == "" || len(cursor) > maxPageCursor || cursors[cursor] || strings.ContainsFunc(cursor, func(r rune) bool { return r > '~' }) {
			return nil, nil, invalidConversion()
		}
		cursors[cursor] = true
		next = maps.Clone(params)
		next["cursor"] = cursor
	}
	return nil, nil, conversionLimit()
}
