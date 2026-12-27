package library

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

const (
	savedFile  = "saved-providers.json"
	modelsFile = "models.json"
	// maxChosen is how many models of an agent may be hidden, and how many of the global ones active.
	maxChosen = 1024
)

// savedProvider is a provider Lithe keeps for an agent whose CLI holds only the one in use.
type savedProvider struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	BaseURL  string `json:"baseUrl"`
	Protocol string `json:"protocol,omitempty"`
	Model    string `json:"model,omitempty"`
	KeySet   bool   `json:"keySet"`
}

// savedInUse is the provider of saved the CLI uses. The address tells, as the CLI may call it otherwise.
func (r *providers) savedInUse(saved []savedProvider) *savedProvider {
	current := r.current()
	if current == nil || current.BuiltIn || current.BaseURL == "" {
		return nil
	}
	return first(saved, func(provider *savedProvider) bool { return provider.BaseURL == current.BaseURL })
}

// agentModels is what the user chose of the models of an agent.
type agentModels struct {
	Hidden []string `json:"hidden,omitempty"`
	// GlobalEntries are the IDs a renamed global provider keeps in the agent, by its ID now.
	GlobalEntries map[string]string `json:"globalEntries,omitempty"`
	// ActiveGlobal are the models of the global providers the agent offers, as modelKey names them.
	ActiveGlobal []string `json:"activeGlobal,omitempty"`
	HideBuiltin  bool     `json:"hideBuiltin,omitzero"`
}

func modelKey(provider, model string) string { return provider + "/" + model }

// entry is the ID the global provider has in the agent.
func (m *agentModels) entry(provider string) string {
	if id := m.GlobalEntries[provider]; id != "" {
		return id
	}
	return provider
}

// active are the models of the global provider the agent offers.
func (m *agentModels) active(provider string) []string {
	var models []string
	for _, key := range m.ActiveGlobal {
		if model, of := strings.CutPrefix(key, provider+"/"); of {
			models = append(models, model)
		}
	}
	return models
}

// checkActive says whether models of the global provider may be offered.
func (m *agentModels) checkActive(provider string) error {
	for owner, entry := range m.GlobalEntries {
		if owner != provider && entry == provider {
			return providerExists()
		}
	}
	if len(m.ActiveGlobal) > maxChosen {
		return invalidProviderChange("An agent has at most %d activated global models.", maxChosen)
	}
	return nil
}

func (m agentModels) clone() agentModels {
	m.Hidden, m.GlobalEntries, m.ActiveGlobal = slices.Clone(m.Hidden), maps.Clone(m.GlobalEntries), slices.Clone(m.ActiveGlobal)
	return m
}

func (m *agentModels) same(other *agentModels) bool {
	return slices.Equal(m.Hidden, other.Hidden) && maps.Equal(m.GlobalEntries, other.GlobalEntries) &&
		slices.Equal(m.ActiveGlobal, other.ActiveGlobal) && m.HideBuiltin == other.HideBuiltin
}

func (m *agentModels) valid() bool {
	for id, entry := range m.GlobalEntries {
		if !validProviderID(id) || !validProviderID(entry) {
			return false
		}
	}
	return validModelIDs(m.Hidden, maxChosen) && distinct(m.ActiveGlobal, maxChosen, func(key *string) string { return *key }, func(key *string) bool {
		provider, model, _ := strings.Cut(*key, "/")
		return validProviderID(provider) && validGlobalModel(model)
	})
}

// validGlobalModel says whether an agent may be told to use a model of this ID.
func validGlobalModel(id string) bool { return validName(id) && !hasSpace(id) }

// byAgent is a file with something for each agent.
type byAgent[T any] struct {
	Version int          `json:"version"`
	Agents  map[string]T `json:"agents"`
}

func loadByAgent[T any](at *place, name string) (map[string]T, error) {
	var held byAgent[T]
	if _, err := readJSON(at.path(name), &held); err != nil || held.Version != 0 {
		return nil, unreadable()
	}
	if held.Agents == nil {
		held.Agents = map[string]T{}
	}
	return held.Agents, nil
}

func storeByAgent[T any](at *place, name string, agents map[string]T) error {
	if writeJSON(at.path(name), byAgent[T]{Agents: agents}) != nil {
		return writeFailed()
	}
	return nil
}

func (at *place) savedProviders(agent string) ([]savedProvider, error) {
	all, err := loadByAgent[[]savedProvider](at, savedFile)
	return all[agent], err
}

// storeSaved replaces the saved providers of an agent.
func (at *place) storeSaved(agent string, providers []savedProvider) error {
	all, err := loadByAgent[[]savedProvider](at, savedFile)
	if err != nil {
		return err
	}
	if all[agent] = providers; len(providers) == 0 {
		delete(all, agent)
	}
	return storeByAgent(at, savedFile, all)
}

func (at *place) allModels() (map[string]agentModels, error) {
	all, err := loadByAgent[agentModels](at, modelsFile)
	for _, models := range all {
		if !models.valid() {
			return nil, unreadable()
		}
	}
	return all, err
}

func (at *place) agentModels(agent string) (agentModels, error) {
	all, err := at.allModels()
	return all[agent], err
}

func (at *place) storeModels(agent string, models agentModels) error {
	all, err := at.allModels()
	if err != nil {
		return err
	}
	if all[agent] = models; models.same(&agentModels{}) {
		delete(all, agent)
	}
	return storeByAgent(at, modelsFile, all)
}

// renameModels has the agents follow a global provider to its new ID. What the CLIs call it stays.
// It is undone when commit fails.
func (at *place) renameModels(old, new string, commit func() error) error {
	all, err := at.allModels()
	if err != nil {
		return err
	}
	former := map[string]agentModels{}
	for agent, models := range all {
		_, renamed := models.GlobalEntries[old]
		if !renamed && len(models.active(old)) == 0 {
			continue
		}
		former[agent] = models
		models = models.clone()
		entry := models.entry(old)
		delete(models.GlobalEntries, old)
		if models.GlobalEntries[new] != "" || slices.Contains(slices.Collect(maps.Values(models.GlobalEntries)), new) {
			return providerExists()
		}
		if entry != new {
			if models.GlobalEntries == nil {
				models.GlobalEntries = map[string]string{}
			}
			models.GlobalEntries[new] = entry
		}
		var active []string
		for _, key := range models.ActiveGlobal {
			if model, of := strings.CutPrefix(key, old+"/"); of {
				key = modelKey(new, model)
			}
			if !slices.Contains(active, key) {
				active = append(active, key)
			}
		}
		models.ActiveGlobal = active
		all[agent] = models
	}
	if len(former) == 0 {
		return commit()
	}
	if err := storeByAgent(at, modelsFile, all); err != nil {
		return err
	}
	if err := commit(); err != nil {
		maps.Copy(all, former)
		if undo := storeByAgent(at, modelsFile, all); undo != nil {
			return undo
		}
		return err
	}
	return nil
}

func invalidProvider(field string) error {
	return agents.Refuse(coreapi.CodeInvalidRequest, "aiProviders.invalidProvider", fmt.Sprintf("The provider breaks a rule at %s.", field))
}
