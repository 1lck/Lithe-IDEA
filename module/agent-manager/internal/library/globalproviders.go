package library

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/1lck/Lithe-IDEA/desktop/internal/atomicfile"
	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

const (
	globalFile         = "ai-providers.json"
	iconDirectory      = "ai-provider-icons"
	maxGlobalProviders = 256
	maxEndpoints       = 3
	maxAccounts        = 32
	maxGlobalModels    = 4096
	maxIcon            = 256 << 10
	iconFromFile       = "file"
	iconBuiltin        = "builtin"
)

// iconExtensions are the formats an icon may have.
var iconExtensions = map[string]string{"png": ".png", "jpeg": ".jpg", "ico": ".ico", "webp": ".webp", "gif": ".gif"}

type globalContent struct {
	Version   int                     `json:"version"`
	Providers []agents.GlobalProvider `json:"providers"`
}

func isSpaceOrControl(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }

// reachable is validEndpoint, and an address requests can go to.
func reachable(address string) bool {
	parsed, err := url.Parse(address)
	if err != nil || parsed.Hostname() == "" {
		return false
	}
	port, err := strconv.ParseUint(parsed.Port(), 10, 16)
	return validEndpoint(address) && (parsed.Port() == "" || err == nil && port > 0)
}

// brokenProvider names the first field of a global provider that breaks a rule. Addresses and model IDs
// that were stored before the rules became stricter may stay, so that the user can repair them.
func brokenProvider(p *agents.GlobalProvider, stored bool) string {
	address, validModel := reachable, validGlobalModel
	if stored {
		address = validEndpoint
		validModel = func(id string) bool { return id != "" && len(id) <= 256 && !hasSpace(id) }
	}
	isProtocol := func(name string) bool { return slices.Contains(agents.WireProtocols, name) }
	switch {
	case !validProviderID(p.ID):
		return "id"
	case !validName(p.Name):
		return "name"
	case !address(p.BaseURL):
		return "baseUrl"
	case !isProtocol(p.Protocol):
		return "protocol"
	case !distinct(p.Endpoints, maxEndpoints, func(e *agents.GlobalEndpoint) string { return e.Protocol }, func(e *agents.GlobalEndpoint) bool {
		return isProtocol(e.Protocol) && e.Protocol != p.Protocol && address(e.BaseURL)
	}):
		return "endpoints"
	case !distinct(p.Accounts, maxAccounts, func(a *agents.GlobalAccount) string { return a.ID }, func(a *agents.GlobalAccount) bool {
		return validProviderID(a.ID) && validOptionalName(a.Label) && optional(a.Protocol, isProtocol)
	}):
		return "accounts"
	case (len(p.Accounts) > 0 || p.ActiveAccount != "") && !slices.ContainsFunc(p.Accounts, func(a agents.GlobalAccount) bool { return a.ID == p.ActiveAccount }):
		return "activeAccount"
	case p.Icon != nil && !(p.Icon.Kind == iconBuiltin && validProviderID(p.Icon.Name) || p.Icon.Kind == iconFromFile && iconExtensions[p.Icon.Format] != ""):
		return "icon"
	case !optional(p.TrialModel, validModel):
		return "trialModel"
	case !distinct(p.Models, maxGlobalModels, func(m *agents.GlobalModel) string { return m.ID }, func(m *agents.GlobalModel) bool {
		return validModel(m.ID) && validOptionalName(m.Name) && m.ContextWindow <= maxContextWindow && optional(m.Protocol, isProtocol)
	}):
		return "models"
	}
	return ""
}

func (at *place) globalProviders() ([]agents.GlobalProvider, error) {
	data, err := readFile(at.path(globalFile), maxLibraryFile)
	if err != nil {
		return nil, unreadable()
	}
	var held globalContent
	if data != nil {
		_, err = readJSON(at.path(globalFile), &held)
	}
	if err != nil || held.Version != 0 || slices.ContainsFunc(held.Providers, func(p agents.GlobalProvider) bool { return brokenProvider(&p, true) != "" }) {
		return nil, agents.Refuse(coreapi.CodeParseFailed, "aiProviders.invalidFile", "Lithe's provider list could not be read.")
	}
	return held.Providers, nil
}

func (at *place) globalProvider(id string) (*agents.GlobalProvider, error) {
	list, err := at.globalProviders()
	if err != nil {
		return nil, err
	}
	if found := first(list, func(p *agents.GlobalProvider) bool { return p.ID == id }); found != nil {
		return found, nil
	}
	return nil, unknownProvider()
}

func unknownProvider() error {
	return agents.Refuse(coreapi.CodeEntryNotFound, "aiProviders.unknownProvider", "Lithe's provider list has no provider with that ID.")
}

func (at *place) storeGlobal(list []agents.GlobalProvider) error {
	data, err := encodeJSON(globalContent{Providers: orEmpty(list)})
	if err != nil {
		return writeFailed()
	}
	if len(data) > maxLibraryFile {
		return agents.Refuse(coreapi.CodeInvalidRequest, "aiProviders.listTooLarge", "The provider list would be larger than Lithe reads back.")
	}
	if atomicfile.Write(at.path(globalFile), data, 0o600) != nil {
		return writeFailed()
	}
	return nil
}

type globalAnswer struct {
	Providers []agents.GlobalProvider `json:"providers"`
}

// shownGlobal is the list with where the icons are.
func (at *place) shownGlobal(list []agents.GlobalProvider) globalAnswer {
	shown := slices.Clone(orEmpty(list))
	for i := range shown {
		shown[i].IconPath = at.icon(&shown[i])
	}
	return globalAnswer{shown}
}

func (l *Library) listGlobal(at *place, _ struct{}) (globalAnswer, error) {
	list, err := at.globalProviders()
	if err != nil {
		return globalAnswer{}, err
	}
	return at.shownGlobal(list), nil
}

type saveGlobalRequest struct {
	Provider   agents.GlobalProvider `json:"provider"`
	PreviousID string                `json:"previousId"`
}

func (l *Library) saveGlobal(at *place, asked saveGlobalRequest) (globalAnswer, error) {
	next := asked.Provider
	next.IconPath = ""
	if field := brokenProvider(&next, false); field != "" {
		return globalAnswer{}, invalidProvider(field)
	}
	previous := asked.PreviousID
	if previous == "" {
		previous = next.ID
	}
	renamed := previous != next.ID
	if renamed {
		l.renaming.Lock()
		defer l.renaming.Unlock()
	}
	l.writing.Lock()
	defer l.writing.Unlock()
	list, err := at.globalProviders()
	if err != nil {
		return globalAnswer{}, err
	}
	index := slices.IndexFunc(list, func(p agents.GlobalProvider) bool { return p.ID == previous })
	switch {
	case index < 0 && asked.PreviousID != "":
		return globalAnswer{}, unknownProvider()
	case renamed && slices.ContainsFunc(list, func(p agents.GlobalProvider) bool { return p.ID == next.ID }):
		return globalAnswer{}, agents.Refuse(coreapi.CodeEntryExists, "aiProviders.duplicateId", "Another provider of the list has that ID.")
	case index < 0 && len(list) >= maxGlobalProviders:
		return globalAnswer{}, invalidProvider("providers")
	}
	var old, copied string
	if index >= 0 {
		old = at.icon(&list[index])
	}
	// Only setGlobalIcon brings a file. A save keeps the one there is, or takes it away.
	if next.Icon != nil && next.Icon.Kind == iconFromFile {
		image, err := readFile(old, maxIcon)
		if next.Icon = nil; old != "" && err == nil && image != nil {
			next.Icon = list[index].Icon
			if copied = at.iconFile(&next); copied != old && atomicfile.Write(copied, image, 0o600) != nil {
				return globalAnswer{}, writeFailed()
			}
		}
	}
	if index < 0 {
		list = append(list, next)
	} else {
		list[index] = next
	}
	store := func() error { return at.storeGlobal(list) }
	if renamed {
		err = at.renameModels(previous, next.ID, store)
	} else {
		err = store()
	}
	if err != nil {
		if copied != "" && copied != old {
			l.remove(copied)
		}
		return globalAnswer{}, err
	}
	l.retireIcon(at, list, old)
	return at.shownGlobal(list), nil
}

type globalRequest struct {
	ID string `json:"id"`
	// Data is an image in base64, "" for no icon.
	Data string `json:"data"`
}

// changeGlobal changes the list with the provider of id in it.
func (l *Library) changeGlobal(at *place, id string, change func(list []agents.GlobalProvider, index int) ([]agents.GlobalProvider, error)) (globalAnswer, error) {
	l.writing.Lock()
	defer l.writing.Unlock()
	list, err := at.globalProviders()
	if err != nil {
		return globalAnswer{}, err
	}
	index := slices.IndexFunc(list, func(p agents.GlobalProvider) bool { return p.ID == id })
	if index < 0 {
		return globalAnswer{}, unknownProvider()
	}
	old := at.icon(&list[index])
	if list, err = change(list, index); err != nil {
		return globalAnswer{}, err
	}
	if err := at.storeGlobal(list); err != nil {
		return globalAnswer{}, err
	}
	l.retireIcon(at, list, old)
	return at.shownGlobal(list), nil
}

func (l *Library) removeGlobal(at *place, asked globalRequest) (globalAnswer, error) {
	return l.changeGlobal(at, asked.ID, func(list []agents.GlobalProvider, index int) ([]agents.GlobalProvider, error) {
		return slices.Delete(list, index, index+1), nil
	})
}

func (l *Library) setGlobalIcon(at *place, asked globalRequest) (globalAnswer, error) {
	image, err := base64.StdEncoding.DecodeString(asked.Data)
	format := imageFormat(image)
	if asked.Data != "" && (err != nil || format == "" || len(image) > maxIcon) {
		return globalAnswer{}, agents.Refuse(coreapi.CodeInvalidRequest, "aiProviders.invalidIcon", "An icon is a PNG, JPEG, ICO, WebP or GIF image of at most 256 KiB.")
	}
	return l.changeGlobal(at, asked.ID, func(list []agents.GlobalProvider, index int) ([]agents.GlobalProvider, error) {
		if list[index].Icon = nil; format != "" {
			list[index].Icon = &agents.GlobalIcon{Kind: iconFromFile, Format: format}
			if atomicfile.Write(at.iconFile(&list[index]), image, 0o600) != nil {
				return nil, writeFailed()
			}
		}
		return list, nil
	})
}

func imageFormat(image []byte) string {
	switch {
	case bytes.HasPrefix(image, []byte("\x89PNG\r\n\x1a\n")):
		return "png"
	case bytes.HasPrefix(image, []byte{0xff, 0xd8, 0xff}):
		return "jpeg"
	case bytes.HasPrefix(image, []byte{0, 0, 1, 0}):
		return "ico"
	case len(image) > 12 && string(image[:4]) == "RIFF" && string(image[8:12]) == "WEBP":
		return "webp"
	case bytes.HasPrefix(image, []byte("GIF87a")), bytes.HasPrefix(image, []byte("GIF89a")):
		return "gif"
	}
	return ""
}

// iconFile is where the icon of a provider goes. IDs that differ only in case get files of their own.
func (at *place) iconFile(p *agents.GlobalProvider) string {
	name := []byte(strings.ToLower(p.ID[:min(len(p.ID), 32)]))
	for i, c := range name {
		if !only(string(c), "") {
			name[i] = '-'
		}
	}
	sum := sha256.Sum256([]byte(p.ID))
	return at.path(iconDirectory, string(name)+"-"+hex.EncodeToString(sum[:8])+iconExtensions[p.Icon.Format])
}

// icon is the file with the icon of a provider, "" when it has none.
func (at *place) icon(p *agents.GlobalProvider) string {
	if p.Icon == nil || p.Icon.Kind != iconFromFile {
		return ""
	}
	path := at.iconFile(p)
	// Icons were once named by the ID alone.
	if former := at.path(iconDirectory, p.ID+iconExtensions[p.Icon.Format]); !exists(path) && portable(p.ID) {
		if info, err := os.Lstat(former); err == nil && info.Mode().IsRegular() {
			return former
		}
	}
	return path
}

// retireIcon removes the file of an icon no provider of the list has any more.
func (l *Library) retireIcon(at *place, list []agents.GlobalProvider, path string) {
	if path != "" && !slices.ContainsFunc(list, func(p agents.GlobalProvider) bool { return strings.EqualFold(at.icon(&p), path) }) {
		l.remove(path)
	}
}
