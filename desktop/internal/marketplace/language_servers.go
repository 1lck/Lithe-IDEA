package marketplace

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// The executable catalog is independent of marketplace sources and project files.
// Review a new revision and its digest together before enabling new downloads.
const serverCatalogURL = "https://raw.githubusercontent.com/Lithe-IDEA/Lithe-store/97f09f7519fa3e2eba5b0430bd0e6f0a00183b4f/lithe-language-servers.json"
const serverCatalogSHA256 = "2ae6db513ea5a211236eeec8abc7fe8488fe011939ae3ec72d2e3d87a6f160ef"

// ServerCatalog lists upstream binaries for this host and optional plugin integrations.
type ServerCatalog map[string][]ServerOffer

type ServerOffer struct {
	ID, Name, Icon, Requires, Focus               string
	InitializationOptions, WorkspaceConfiguration json.RawMessage
	Arguments, Probe                              []string
	Environment                                   map[string]string
	Method, Runtime, Package                      string
	ToolVersion                                   string
	Plugin                                        struct{ ID, Version, ServerVersion string }
	Releases                                      []ServerRelease
}

type ServerRelease struct {
	Version, URL, SHA256, Archive, Executable           string
	Compatible, Runtime, Method, Package, Source, State string
	Prerelease                                          bool
	Installer                                           *ServerInstaller
}

// ServerInstaller is resolved from the pinned catalog, never from a project or marketplace entry.
type ServerInstaller struct {
	Steps, Windows [][]string
	Programs       []string
}

func (s *Service) LanguageServers(ctx context.Context, platform string) (ServerCatalog, error) {
	data, _, err := s.fetchJSON(ctx, serverCatalogURL)
	if err != nil {
		return nil, err
	}
	if fmt.Sprintf("%x", sha256.Sum256(data)) != serverCatalogSHA256 {
		return nil, fmt.Errorf("language server catalog digest mismatch")
	}
	return serverOffers(data, platform)
}

func serverOffers(data []byte, platform string) (ServerCatalog, error) {
	var document struct {
		SchemaVersion int
		Installers    map[string]*ServerInstaller
		Servers       []struct {
			ServerOffer
			Languages []string
			Releases  []struct {
				Version, Compatible string
				Prerelease          bool
				Downloads           []struct {
					Platforms                                []string
					URL, SHA256, Archive, Executable, Source string
				}
			}
		}
	}
	if err := json.Unmarshal(data, &document); err != nil {
		return nil, err
	}
	if document.SchemaVersion != 1 {
		return nil, ErrInvalidJSON
	}
	catalog := make(ServerCatalog)
	for _, server := range document.Servers {
		offer := server.ServerOffer
		installer := document.Installers[offer.Method]
		if installer != nil {
			if strings.HasPrefix(platform, "windows-") && len(installer.Windows) > 0 {
				installer = &ServerInstaller{Steps: installer.Windows}
			}
			if len(installer.Steps) == 0 {
				return nil, ErrInvalidJSON
			}
		} else if offer.Method != "archive" && offer.Method != "toolchain" && offer.Method != "plugin" && offer.Method != "" {
			return nil, ErrInvalidJSON
		}
		for _, release := range server.Releases {
			for _, download := range release.Downloads {
				if slices.Contains(download.Platforms, platform) {
					offer.Releases = append(offer.Releases, ServerRelease{
						Version: release.Version, Compatible: release.Compatible, Prerelease: release.Prerelease,
						URL: download.URL, SHA256: download.SHA256, Archive: download.Archive, Executable: download.Executable, Source: download.Source,
						Runtime: offer.Runtime, Method: offer.Method, Package: offer.Package, Installer: installer,
					})
					break
				}
			}
		}
		for _, language := range server.Languages {
			catalog[language] = append(catalog[language], offer)
		}
	}
	return catalog, nil
}
