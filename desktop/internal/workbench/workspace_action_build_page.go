package workbench

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
)

type workspaceInspectQuery struct {
	InstanceID string `json:"instanceID"`
	ProjectID  string `json:"projectID"`
	Section    string `json:"section"`
	Offset     int    `json:"offset"`
	Limit      int    `json:"limit"`
}

func workspaceBuildSummary(i *buildInstance, selected bool) map[string]any {
	return map[string]any{
		"instanceID": i.ID, "pluginID": i.PluginID, "buildSystemID": i.BuildSystemID,
		"displayName": i.DisplayName, "root": i.Root, "selected": selected, "modelSource": i.ModelSource,
		"modelLoaded": i.modelLoaded, "modelLoading": i.modelLoading, "modelError": i.modelError,
	}
}

// An instance publishes a new decoded model on reload. Copy the instance
// headers on the window thread, then walk the immutable model and serialize
// only the requested page on the requesting worker.
func (a *App) workspaceBuildPage(ctx context.Context, conn *workspaceAccess, arguments json.RawMessage) any {
	var q workspaceInspectQuery
	if err := workspaceActionDecodeArguments(arguments, &q); err != nil {
		return workspaceActionFailure("INVALID_ARGUMENTS", "Invalid build selection")
	}
	if q.Section == "" {
		q.Section = "summary"
	}
	if q.Limit == 0 {
		q.Limit = 20
	}
	type captured struct {
		p         *project
		status    map[string]any
		instances []buildInstance
		selected  int
	}
	result := a.onWorkspaceProject(ctx, conn, func(p *project) any {
		s := captured{p: p, status: workspaceBuildStatus(p), selected: p.build.selected}
		if q.InstanceID == "" {
			s.instances = slices.Clone(p.build.instances)
			return s
		}
		for i := range p.build.instances {
			if p.build.instances[i].ID == q.InstanceID {
				s.instances = []buildInstance{p.build.instances[i]}
				if i == p.build.selected {
					s.selected = 0
				} else {
					s.selected = -1
				}
				return s
			}
		}
		return workspaceActionFailure("NOT_FOUND", "Unknown build instance")
	})
	s, ok := result.(captured)
	if !ok {
		return result
	}
	page := q.page(s.status, s.instances, s.selected)
	return a.onWorkspaceProject(ctx, conn, func(p *project) any {
		if p != s.p {
			return workspaceActionFailure("WORKSPACE_CLOSED", "The authorized workspace changed")
		}
		return page
	})
}

func (q workspaceInspectQuery) page(status map[string]any, instances []buildInstance, selected int) any {
	const maximum = 32 * 1024
	status["section"] = q.Section
	status["offset"] = q.Offset
	base, err := json.Marshal(status)
	if err != nil || len(base) > maximum-256 {
		return workspaceActionFailure("NOT_AVAILABLE", "Build selection is too large")
	}
	budget := maximum - len(base) - 256
	rows := make([]map[string]any, 0, min(q.Limit, 100))
	matched := 0
	more := false
	add := func(row map[string]any) bool {
		matched++
		if matched <= q.Offset {
			return true
		}
		if len(rows) >= q.Limit {
			more = true
			return false
		}
		data, err := json.Marshal(row)
		if err != nil || len(data)+1 > budget {
			more = true
			return false
		}
		budget -= len(data) + 1
		rows = append(rows, row)
		return true
	}
	if q.Section == "summary" {
		for i := range instances {
			model := &instances[i]
			summary := workspaceBuildSummary(model, i == selected)
			summary["projectCount"] = len(model.Model.Projects)
			summary["targetCount"] = len(model.Model.Targets)
			summary["modelTaskCount"] = len(model.Model.Tasks)
			summary["optionCount"] = len(model.Options)
			summary["modelTruncated"] = model.Model.Truncated
			if !add(summary) {
				break
			}
		}
		status["instances"] = rows
	} else {
		if len(instances) != 1 || q.InstanceID == "" {
			return workspaceActionFailure("INVALID_ARGUMENTS", "Select one build instance")
		}
		instance := &instances[0]
		workspaceBuildRows(instance, q.Section, q.ProjectID, add)
		status["items"] = rows
		status["modelLoaded"] = instance.modelLoaded
		status["modelTruncated"] = instance.Model.Truncated
	}
	if more && len(rows) == 0 {
		return workspaceActionFailure("NOT_AVAILABLE", "A build item exceeds the page budget")
	}
	status["hasMore"] = more
	status["truncated"] = more || status["modelTruncated"] == true
	if more {
		status["nextOffset"] = q.Offset + len(rows)
	}
	return status
}

// Limit each page to the selected fields. Omit model properties, environment
// variables and launch arguments.
func workspaceBuildRows(i *buildInstance, section, projectID string, add func(map[string]any) bool) {
	switch section {
	case "declaredTasks":
		for _, task := range i.System.Tasks {
			if !task.FromModel && !add(map[string]any{"taskID": task.ID, "displayName": task.DisplayName, "group": task.Group, "scopes": task.Scopes, "execution": task.Source, "requiresUserArguments": task.RequiresUserArguments}) {
				return
			}
		}
	case "options":
		for _, id := range slices.Sorted(maps.Keys(i.Options)) {
			if !add(map[string]any{"optionID": id, "value": i.Options[id]}) {
				return
			}
		}
	}
	if !i.modelLoaded {
		return
	}
	matches := func(id string) bool { return projectID == "" || projectID == id }
	switch section {
	case "projects":
		for _, p := range i.Model.Projects {
			if matches(p.ID) && !add(map[string]any{"projectID": p.ID, "name": p.Name, "path": p.Path, "displayName": p.DisplayName}) {
				return
			}
		}
	case "targets":
		for _, t := range i.Model.Targets {
			if matches(t.ProjectID) && !add(map[string]any{"targetID": t.ID, "projectID": t.ProjectID, "name": t.Name, "path": t.Path, "tags": t.Tags}) {
				return
			}
		}
	case "modelTasks":
		for _, t := range i.Model.Tasks {
			if matches(t.ProjectID) && !add(map[string]any{"taskID": t.ID, "projectID": t.ProjectID, "name": t.Name, "path": t.Path, "displayName": t.DisplayName, "execution": t.Execution}) {
				return
			}
		}
	}
}
