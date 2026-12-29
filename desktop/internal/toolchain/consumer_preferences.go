package toolchain

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/configfile"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

const (
	// maxRunLocalDocumentBytes matches Core's 4 MiB limit for .lithe/run/local.yaml and local.json.
	maxRunLocalDocumentBytes = 4 << 20
	runLocalYAMLPath         = ".lithe/run/local.yaml"
	runLocalJSONPath         = ".lithe/run/local.json"
	emptyPreferencesDocument = `{"version":1}`
)

// ConsumerPreferencesReader is the subset of Core commands needed to read
// consumer tool preferences from a workspace.
type ConsumerPreferencesReader interface {
	ProjectToolchain(ctx context.Context, request core.RunProjectToolchainRequest) (core.RunProjectToolchain, error)
	ResolveToolchainConsumerPreferences(ctx context.Context, request core.ToolchainConsumerPreferenceRequest) (core.ToolchainConsumerPreferences, error)
}

// ConsumerPreferencesWriter is the subset of Core commands needed to edit and
// plan writing consumer tool preferences back to .lithe/run/local.yaml.
type ConsumerPreferencesWriter interface {
	EditToolchainConsumerPreferences(ctx context.Context, request core.ToolchainConsumerPreferenceEditRequest) (core.ToolchainConsumerPreferenceEdit, error)
	UpdateRunToolPreferences(ctx context.Context, root string, preferences json.RawMessage) ([]core.RunConfigChange, error)
}

// ConsumerInfo describes one enabled build-system consumer and the canonical
// tool IDs it declares.
type ConsumerInfo struct {
	ID          string
	DisplayName string
	PluginID    string
	ToolIDs     []string
}

// ConsumerPreference is one workspace-level consumer override row (either
// declared by an enabled build system or already stored in the local document).
type ConsumerPreference struct {
	ConsumerID   string
	ConsumerName string
	ToolID       string
	// StoredKind is "", "home", "executable", "inherit:workspace", or "inherit:tool".
	StoredKind string
	// StoredValue holds the saved home or executable path for fixed overrides.
	StoredValue string
	Effective   core.ToolchainConsumerPreferences
}

// ConsumerPreferenceEdit replaces or clears one workspace-level consumer
// override. A nil Value removes the override so it inherits the project tool.
type ConsumerPreferenceEdit struct {
	ConsumerID string
	ToolID     string
	Value      *core.ToolchainConsumerPreferenceValue
}

// ConsumerPreferencesSnapshot captures the read-only local Run source files,
// workspace identity, resolved workspace-level tool defaults, and consumer
// override entries for optimistic concurrency when saving.
type ConsumerPreferencesSnapshot struct {
	Root           string
	Consumers      []ConsumerInfo
	WorkspaceTools map[string]core.ToolchainConsumerPreferences
	Entries        []ConsumerPreference

	rootIdentity os.FileInfo
	yamlFile     configfile.Snapshot
	jsonFile     configfile.Snapshot
	hasYAML      bool
	hasFile      bool
	document     json.RawMessage
}

// StoredDocument returns a defensive copy of the canonical v1 preferences document.
func (s ConsumerPreferencesSnapshot) StoredDocument() json.RawMessage {
	if len(s.document) == 0 {
		return json.RawMessage(emptyPreferencesDocument)
	}
	return bytes.Clone(s.document)
}

// CheckWorkspace verifies that currentRoot still refers to the same native
// directory captured when the snapshot was loaded.
func (s ConsumerPreferencesSnapshot) CheckWorkspace(ctx context.Context, currentRoot string) error {
	if s.Root == "" || s.rootIdentity == nil {
		return ErrConsumerPreferencesConflict
	}
	if err := checkDirectoryIdentity(ctx, currentRoot, s.rootIdentity); err != nil {
		return errors.Join(ErrConsumerPreferencesConflict, err)
	}
	return nil
}

// VerifySources rechecks the captured local Run source snapshots against disk.
func (s ConsumerPreferencesSnapshot) VerifySources(ctx context.Context) error {
	if s.Root == "" {
		return ErrConsumerPreferencesConflict
	}
	if err := s.yamlFile.Verify(ctx); err != nil {
		return consumerPrefsSourceError(err)
	}
	if !s.hasYAML {
		if err := s.jsonFile.Verify(ctx); err != nil {
			return consumerPrefsSourceError(err)
		}
	}
	return nil
}

// MatchesChangeBase verifies that a RunConfigChange returned by Core targets
// one of the captured local Run files and matches its load-time byte digest.
func (s ConsumerPreferencesSnapshot) MatchesChangeBase(change core.RunConfigChange) bool {
	switch change.Path {
	case runLocalYAMLPath:
		return snapshotMatchesBaseSHA256(s.yamlFile, change.BaseSHA256)
	case runLocalJSONPath:
		if s.hasYAML {
			return false
		}
		return snapshotMatchesBaseSHA256(s.jsonFile, change.BaseSHA256)
	default:
		return false
	}
}

func snapshotMatchesBaseSHA256(snap configfile.Snapshot, base *string) bool {
	if base == nil {
		return !snap.Exists()
	}
	if !snap.Exists() {
		return false
	}
	sum := sha256.Sum256(snap.Bytes())
	return hex.EncodeToString(sum[:]) == *base
}

func consumerPrefsSourceError(err error) error {
	if errors.Is(err, configfile.ErrConflict) {
		return errors.Join(ErrConsumerPreferencesConflict, err)
	}
	return err
}

func compactJSON(raw json.RawMessage) (json.RawMessage, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return json.RawMessage(emptyPreferencesDocument), nil
	}
	var buf bytes.Buffer
	if err := json.Compact(&buf, trimmed); err != nil {
		return nil, err
	}
	return json.RawMessage(buf.Bytes()), nil
}

// ParseStoredConsumerPreference classifies the raw JSON stored for one
// consumer/tool entry.
func ParseStoredConsumerPreference(raw json.RawMessage) (kind, value string) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return "", ""
	}
	var decoded struct {
		Home       string `json:"home"`
		Executable string `json:"executable"`
		Inherit    string `json:"inherit"`
	}
	if json.Unmarshal(trimmed, &decoded) != nil {
		return "", ""
	}
	switch {
	case decoded.Home != "":
		return "home", decoded.Home
	case decoded.Executable != "":
		return "executable", decoded.Executable
	case decoded.Inherit != "":
		return "inherit:" + decoded.Inherit, ""
	default:
		return "", ""
	}
}

// DiscoverConsumers extracts build-system consumers and the canonical tool IDs
// they reference from enabled plugin manifests.
func DiscoverConsumers(manifests []json.RawMessage, tools []Tool) []ConsumerInfo {
	var consumers []ConsumerInfo
	seenConsumers := make(map[string]bool)
	resolveToolID := func(wanted string) (string, bool) {
		for _, tool := range tools {
			if tool.MatchesID(wanted) {
				return tool.ID, true
			}
		}
		return "", false
	}
	for _, raw := range manifests {
		var manifest struct {
			ID           string `json:"id"`
			BuildSystems []struct {
				ID          string `json:"id"`
				DisplayName string `json:"displayName"`
				Invocation  struct {
					Executables []struct {
						Kind        string `json:"kind"`
						ToolchainID string `json:"toolchainID"`
					} `json:"executables"`
					RuntimeDependencies []struct {
						ID          string `json:"id"`
						Executables []struct {
							Kind        string `json:"kind"`
							ToolchainID string `json:"toolchainID"`
						} `json:"executables"`
					} `json:"runtimeDependencies"`
				} `json:"invocation"`
			} `json:"buildSystems"`
		}
		if json.Unmarshal(raw, &manifest) != nil || manifest.ID == "" {
			continue
		}
		for _, system := range manifest.BuildSystems {
			if system.ID == "" {
				continue
			}
			consumerID := manifest.ID + "/" + system.ID
			if seenConsumers[consumerID] {
				continue
			}
			seenConsumers[consumerID] = true
			toolSet := make(map[string]bool)
			addTool := func(rawID string) {
				if rawID == "" {
					return
				}
				if canonical, ok := resolveToolID(rawID); ok {
					toolSet[canonical] = true
				}
			}
			for _, exe := range system.Invocation.Executables {
				if exe.Kind == "toolchain" {
					addTool(exe.ToolchainID)
				}
			}
			for _, dep := range system.Invocation.RuntimeDependencies {
				if len(dep.Executables) == 0 {
					addTool(dep.ID)
					continue
				}
				for _, exe := range dep.Executables {
					if exe.Kind == "toolchain" {
						addTool(exe.ToolchainID)
					}
				}
			}
			if len(toolSet) == 0 {
				continue
			}
			toolIDs := make([]string, 0, len(toolSet))
			for id := range toolSet {
				toolIDs = append(toolIDs, id)
			}
			slices.Sort(toolIDs)
			name := strings.TrimSpace(system.DisplayName)
			if name == "" {
				name = system.ID
			}
			consumers = append(consumers, ConsumerInfo{
				ID:          consumerID,
				DisplayName: name,
				PluginID:    manifest.ID,
				ToolIDs:     toolIDs,
			})
		}
	}
	slices.SortFunc(consumers, func(a, b ConsumerInfo) int {
		if c := cmp.Compare(a.DisplayName, b.DisplayName); c != 0 {
			return c
		}
		return cmp.Compare(a.ID, b.ID)
	})
	return consumers
}

// LoadConsumerPreferences reads the workspace's local Run preferences read-only
// and resolves every declared or previously stored workspace-level consumer
// override through Core. When neither local.yaml nor legacy local.json exists
// it skips calling Core and creates no files.
func LoadConsumerPreferences(ctx context.Context, reader ConsumerPreferencesReader, root string, manifests []json.RawMessage, tools []Tool) (ConsumerPreferencesSnapshot, error) {
	if reader == nil {
		return ConsumerPreferencesSnapshot{}, fmt.Errorf("toolchain: no Core client")
	}
	if err := ctx.Err(); err != nil {
		return ConsumerPreferencesSnapshot{}, err
	}
	identity, err := directoryIdentity(ctx, root)
	if err != nil {
		return ConsumerPreferencesSnapshot{}, err
	}
	yamlSnap, err := configfile.Capture(ctx, root, runLocalYAMLPath, maxRunLocalDocumentBytes)
	if err != nil {
		return ConsumerPreferencesSnapshot{}, consumerPrefsSourceError(err)
	}
	hasYAML := yamlSnap.Exists()
	var jsonSnap configfile.Snapshot
	if !hasYAML {
		jsonSnap, err = configfile.Capture(ctx, root, runLocalJSONPath, maxRunLocalDocumentBytes)
		if err != nil {
			return ConsumerPreferencesSnapshot{}, consumerPrefsSourceError(err)
		}
	}
	hasFile := hasYAML || jsonSnap.Exists()
	doc := json.RawMessage(emptyPreferencesDocument)
	if hasFile {
		res, err := reader.ProjectToolchain(ctx, core.RunProjectToolchainRequest{
			Root: root,
			Path: ".",
		})
		if err != nil {
			return ConsumerPreferencesSnapshot{}, err
		}
		if trimmed := bytes.TrimSpace(res.ToolPreferences); len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) {
			doc, err = compactJSON(trimmed)
			if err != nil {
				return ConsumerPreferencesSnapshot{}, err
			}
		}
	}
	snap := ConsumerPreferencesSnapshot{
		Root:         root,
		Consumers:    DiscoverConsumers(manifests, tools),
		rootIdentity: identity,
		yamlFile:     yamlSnap,
		jsonFile:     jsonSnap,
		hasYAML:      hasYAML,
		hasFile:      hasFile,
		document:     doc,
	}
	if err := snap.CheckWorkspace(ctx, root); err != nil {
		return ConsumerPreferencesSnapshot{}, err
	}
	if err := snap.VerifySources(ctx); err != nil {
		return ConsumerPreferencesSnapshot{}, err
	}

	type pair struct{ consumerID, toolID string }
	consumerNames := make(map[string]string, len(snap.Consumers))
	seen := make(map[pair]bool)
	var pairs []pair
	for _, consumer := range snap.Consumers {
		consumerNames[consumer.ID] = consumer.DisplayName
		for _, toolID := range consumer.ToolIDs {
			key := pair{consumerID: consumer.ID, toolID: toolID}
			if !seen[key] {
				seen[key] = true
				pairs = append(pairs, key)
			}
		}
	}
	// Include dormant/pre-existing workspace consumer overrides so users can always inspect or reset them.
	var parsedDoc struct {
		Workspace struct {
			Consumers map[string]map[string]json.RawMessage `json:"consumers"`
		} `json:"workspace"`
	}
	if err := json.Unmarshal(doc, &parsedDoc); err != nil {
		return ConsumerPreferencesSnapshot{}, fmt.Errorf("toolchain: parse consumer preferences document: %w", err)
	}
	for consumerID, toolsMap := range parsedDoc.Workspace.Consumers {
		if _, ok := consumerNames[consumerID]; !ok {
			consumerNames[consumerID] = consumerID
		}
		for toolID := range toolsMap {
			key := pair{consumerID: consumerID, toolID: toolID}
			if !seen[key] {
				seen[key] = true
				pairs = append(pairs, key)
			}
		}
	}

	workspaceTools := make(map[string]core.ToolchainConsumerPreferences)
	for _, item := range pairs {
		if _, ok := workspaceTools[item.toolID]; ok {
			continue
		}
		baseline, err := reader.ResolveToolchainConsumerPreferences(ctx, core.ToolchainConsumerPreferenceRequest{
			Document:  doc,
			Directory: ".",
			Tool:      item.toolID,
		})
		if err != nil {
			return ConsumerPreferencesSnapshot{}, err
		}
		workspaceTools[item.toolID] = baseline
	}

	entries := make([]ConsumerPreference, 0, len(pairs))
	for _, item := range pairs {
		resolved, err := reader.ResolveToolchainConsumerPreferences(ctx, core.ToolchainConsumerPreferenceRequest{
			Document:  doc,
			Directory: ".",
			Consumer:  item.consumerID,
			Tool:      item.toolID,
		})
		if err != nil {
			return ConsumerPreferencesSnapshot{}, err
		}
		kind, value := ParseStoredConsumerPreference(resolved.Stored)
		entries = append(entries, ConsumerPreference{
			ConsumerID:   item.consumerID,
			ConsumerName: consumerNames[item.consumerID],
			ToolID:       item.toolID,
			StoredKind:   kind,
			StoredValue:  value,
			Effective:    resolved,
		})
	}
	slices.SortFunc(entries, func(a, b ConsumerPreference) int {
		if c := cmp.Compare(a.ToolID, b.ToolID); c != 0 {
			return c
		}
		if c := cmp.Compare(a.ConsumerName, b.ConsumerName); c != 0 {
			return c
		}
		return cmp.Compare(a.ConsumerID, b.ConsumerID)
	})
	snap.WorkspaceTools = workspaceTools
	snap.Entries = entries

	if err := snap.CheckWorkspace(ctx, root); err != nil {
		return ConsumerPreferencesSnapshot{}, err
	}
	if err := snap.VerifySources(ctx); err != nil {
		return ConsumerPreferencesSnapshot{}, err
	}
	return snap, nil
}

// PlanConsumerPreferencesUpdate applies edits through Core
// toolchains.editConsumerPreferences, skips disk writes on no-op edits while
// still verifying source freshness, and plans the local Run layer changes via
// runConfig.updateToolPreferences after validating every returned base hash
// against the load-time snapshot.
func PlanConsumerPreferencesUpdate(ctx context.Context, writer ConsumerPreferencesWriter, snapshot ConsumerPreferencesSnapshot, edits []ConsumerPreferenceEdit) (changed bool, changes []core.RunConfigChange, err error) {
	if writer == nil {
		return false, nil, fmt.Errorf("toolchain: no Core client")
	}
	if err := ctx.Err(); err != nil {
		return false, nil, err
	}
	if err := snapshot.CheckWorkspace(ctx, snapshot.Root); err != nil {
		return false, nil, err
	}
	if err := snapshot.VerifySources(ctx); err != nil {
		return false, nil, err
	}
	baseDoc, err := compactJSON(snapshot.StoredDocument())
	if err != nil {
		return false, nil, err
	}
	sorted := slices.Clone(edits)
	slices.SortFunc(sorted, func(a, b ConsumerPreferenceEdit) int {
		if c := cmp.Compare(a.ConsumerID, b.ConsumerID); c != 0 {
			return c
		}
		return cmp.Compare(a.ToolID, b.ToolID)
	})
	currentDoc := baseDoc
	for _, edit := range sorted {
		edited, err := writer.EditToolchainConsumerPreferences(ctx, core.ToolchainConsumerPreferenceEditRequest{
			Document:  currentDoc,
			Directory: ".",
			Consumer:  edit.ConsumerID,
			Tool:      edit.ToolID,
			Value:     edit.Value,
		})
		if err != nil {
			return false, nil, err
		}
		currentDoc, err = compactJSON(edited.Document)
		if err != nil {
			return false, nil, err
		}
	}
	// Recheck source freshness even on a no-op so concurrent external edits fail closed.
	if err := snapshot.CheckWorkspace(ctx, snapshot.Root); err != nil {
		return false, nil, err
	}
	if err := snapshot.VerifySources(ctx); err != nil {
		return false, nil, err
	}
	if bytes.Equal(currentDoc, baseDoc) {
		return false, nil, nil
	}
	planned, err := writer.UpdateRunToolPreferences(ctx, snapshot.Root, currentDoc)
	if err != nil {
		return false, nil, err
	}
	for _, change := range planned {
		if !snapshot.MatchesChangeBase(change) {
			return false, nil, ErrConsumerPreferencesConflict
		}
	}
	if err := snapshot.CheckWorkspace(ctx, snapshot.Root); err != nil {
		return false, nil, err
	}
	if err := snapshot.VerifySources(ctx); err != nil {
		return false, nil, err
	}
	return true, planned, nil
}
