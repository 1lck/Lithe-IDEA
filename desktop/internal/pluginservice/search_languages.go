package pluginservice

import (
	"context"
	"errors"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// SearchLanguageSources reads selectors of enabled language-server contributions.
// It does not load grammars, open source files or start unrelated servers.
func (s *Service) SearchLanguageSources(ctx context.Context) ([]core.SearchLanguageSource, error) {
	if s == nil || s.Manager == nil {
		return nil, ErrAssembly
	}
	entries, err := s.Manager.Installed()
	if err != nil {
		return nil, err
	}
	snapshot, readErr := s.ReadInstalled(ctx, entries)
	sources, err := snapshot.SearchLanguageSources()
	return sources, errors.Join(readErr, err)
}

// SearchLanguageSources lists the language-server selectors Core's catalog read from each manifest.
func (snapshot InstalledSnapshot) SearchLanguageSources() ([]core.SearchLanguageSource, error) {
	var sources []core.SearchLanguageSource
	for index := range snapshot.manifests {
		sources = append(sources, snapshot.contributions(index).SearchLanguages...)
	}
	return sources, snapshot.catalogErr
}
