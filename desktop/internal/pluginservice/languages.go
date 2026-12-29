package pluginservice

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/syntax"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginmanager"
)

// MaxManifestBytes bounds the manifest read from an installed package.
const MaxManifestBytes = pluginmanager.MaxManifestBytes

// ErrPackageRead reports an installed package this service cannot read.
var ErrPackageRead = pluginmanager.ErrPackageRead

// LoadLanguages reads the static language declarations of every enabled plugin.
//
// Grammars are read from the installed package and decoded by Core, so a grammar
// Core rejects is reported rather than registered with the editor. Languages of a
// disabled plugin are not returned at all, which is how disabling one withdraws
// its highlighting.
//
// The returned slice is usable even when the error is non-nil: the error
// summarises the plugins whose declarations could not be read, and the others
// still contribute.
func (s *Service) LoadLanguages(ctx context.Context, entries []pluginmanager.Entry) ([]syntax.PluginLanguage, error) {
	snapshot, readErr := s.ReadInstalled(ctx, entries)
	languages, err := s.LoadLanguagesFromSnapshot(ctx, snapshot)
	return languages, errors.Join(readErr, err)
}

// LoadLanguagesFromSnapshot reads the grammar files Core's contribution catalog names from each
// installed package. Grammar decoding remains in Core.
func (s *Service) LoadLanguagesFromSnapshot(ctx context.Context, snapshot InstalledSnapshot) ([]syntax.PluginLanguage, error) {
	if s == nil || s.kernel == nil {
		return nil, fmt.Errorf("%w: no kernel", ErrAssembly)
	}
	var languages []syntax.PluginLanguage
	failures := []error{snapshot.catalogErr}
	for index, installed := range snapshot.manifests {
		entry := installed.entry
		loaded, err := s.pluginLanguages(ctx, entry.Installed.Path, installed.manifest, snapshot.contributions(index).Languages)
		if err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", entry.Installed.ID, err))
		}
		languages = append(languages, loaded...)
	}
	return languages, errors.Join(failures...)
}

// pluginLanguages reads the grammar file of each language one installed package declares.
func (s *Service) pluginLanguages(ctx context.Context, directory string, manifest json.RawMessage, declared []core.ContributedLanguage) ([]syntax.PluginLanguage, error) {
	languages := make([]syntax.PluginLanguage, 0, len(declared))
	var failures []error
	for _, item := range declared {
		language := syntax.PluginLanguage{
			ID:         item.ID,
			Extensions: item.FileExtensions,
			FileNames:  item.FileNames,
		}
		decoded, err := s.editorLanguage(ctx, directory, manifest, item.ID, item.Grammar.Path, item.Grammar.MaxBytes)
		if err != nil {
			// log-exempt: 预期的缺失：独立首行元数据是语言插件的可选资源。
			if item.Grammar.Required || !errors.Is(err, os.ErrNotExist) {
				failures = append(failures, fmt.Errorf("%s: %w", item.ID, err))
			}
		} else if grammar := decoded.Grammar; grammar != nil {
			language.Grammar = []byte(grammar.Source)
			language.FirstLineMatch = grammar.FirstLineMatch
		} else {
			language.FirstLineMatch = decoded.FirstLineMatch
		}
		if configuration := item.Configuration; configuration != nil {
			language.Comments.Line = configuration.LineComment
			if block := configuration.BlockComment; block != nil {
				language.Comments.Block = syntax.Pair{Open: block[0], Close: block[1]}
			}
			language.Brackets = delimiterPairs(configuration.Brackets)
			language.AutoClosing = delimiterPairs(configuration.AutoClosingPairs)
		}
		if item.RequiresFirstLineMatch && language.FirstLineMatch == "" {
			// Project file names alone describe a project signal, so this language
			// cannot match any document.
			failures = append(failures, fmt.Errorf("%s: declares no file extensions, file names or first-line pattern", item.ID))
			continue
		}
		languages = append(languages, language)
	}
	return languages, errors.Join(failures...)
}

// editorLanguage reads one grammar or metadata file and has Core validate it.
func (s *Service) editorLanguage(ctx context.Context, directory string, manifest json.RawMessage, languageID, name string, limit int64) (core.PluginEditorLanguage, error) {
	path, err := pluginhost.ResolvePackagePath(directory, name)
	if err != nil {
		return core.PluginEditorLanguage{}, err
	}
	source, err := readBounded(path, limit)
	if err != nil {
		return core.PluginEditorLanguage{}, err
	}
	return s.kernel.DecodePluginGrammar(ctx, manifest, languageID, string(source))
}

// delimiterPairs converts the [open, close] pairs Core validated.
func delimiterPairs(values [][2]string) []syntax.Pair {
	if len(values) == 0 {
		return nil
	}
	pairs := make([]syntax.Pair, len(values))
	for index, value := range values {
		pairs[index] = syntax.Pair{Open: value[0], Close: value[1]}
	}
	return pairs
}

// readBounded reads a whole file, refusing one over limit bytes.
func readBounded(path string, limit int64) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrPackageRead, err)
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrPackageRead, err)
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%w: %s is larger than %d bytes", ErrPackageRead, path, limit)
	}
	return data, nil
}
