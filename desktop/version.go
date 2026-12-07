package desktop

import (
	_ "embed"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/buildinfo"
)

//go:embed viva.toml
var vivaManifest string

// Version returns the packaged version, or the source manifest version for a local build.
func Version() string {
	if buildinfo.PackageVersion != "" {
		return buildinfo.PackageVersion
	}
	inApp := false
	for _, line := range strings.Split(vivaManifest, "\n") {
		line = strings.TrimSpace(line)
		if line == "[app]" {
			inApp = true
			continue
		}
		if strings.HasPrefix(line, "[") {
			inApp = false
			continue
		}
		if !inApp {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok || strings.TrimSpace(key) != "version" {
			continue
		}
		value = strings.TrimSpace(value)
		if len(value) >= 2 && value[0] == '"' && value[len(value)-1] == '"' {
			return value[1 : len(value)-1]
		}
	}
	panic("desktop: viva.toml has no quoted version in its [app] table")
}
