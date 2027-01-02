package workbench

import (
	"context"
	"encoding/json"
	"iter"
)

type workspaceBuildQuery struct {
	InstanceID, ProjectID, Section string
	Offset                         int
	Limit                          *int
}

type workspaceBuildView struct {
	selected                 map[string]string
	instances                []buildInstance
	loaded, loading, running bool
	failed                   string
}

func (a *App) workspaceBuildPage(ctx context.Context, conn *workspaceAccess, arguments json.RawMessage) any {
	var query workspaceBuildQuery
	if err := workspaceActionDecodeArguments(arguments, &query); err != nil {
		return workspaceActionFailure("INVALID_ARGUMENTS", "Invalid build query")
	}
	answer := a.onWorkspaceProject(ctx, conn, func(p *project) any {
		selected := map[string]string{"projectID": p.build.projectID, "targetID": p.build.targetID, "taskID": p.build.taskID, "instanceID": ""}
		if instance := p.selectedBuildInstance(); instance != nil {
			selected["instanceID"] = instance.ID
		}
		view := workspaceBuildView{selected: selected, loaded: p.build.loaded, loading: p.build.loading, failed: p.build.failed, running: p.build.active()}
		// Model and option snapshots are replaced on refresh. Copy the instance
		// headers while the selection and the corresponding model agree.
		for i := range p.build.instances {
			instance := &p.build.instances[i]
			if query.InstanceID == "" || query.InstanceID == instance.ID {
				view.instances = append(view.instances, *instance)
			}
		}
		if query.InstanceID != "" && len(view.instances) == 0 {
			return workspaceActionFailure("NOT_FOUND", "Unknown build instance")
		}
		return view
	})
	view, ok := answer.(workspaceBuildView)
	if !ok {
		return answer
	}
	const batchSize = 128
	request := map[string]any{"operation": "workspaceBuildPage", "offset": query.Offset, "limit": query.Limit, "selected": view.selected}
	if query.Section != "" {
		request["section"] = query.Section
	}
	if query.ProjectID != "" {
		request["projectID"] = query.ProjectID
	}
	if query.Section == "" || query.Section == "summary" {
		request["status"] = map[string]any{"loaded": view.loaded, "loading": view.loading, "failed": view.failed, "running": view.running}
	}
	rows := make([]map[string]any, 0, batchSize)
	project := func(more bool) any {
		request["rows"], request["more"] = rows, more
		var result map[string]any
		if err := a.kernel.PluginWorkflow(ctx, request, &result); err != nil {
			return a.workspaceProjectionFailure(ctx, err)
		}
		if previous := result["previous"]; previous != nil {
			request["previous"] = previous
			return nil
		}
		return result
	}
	for row := range view.rows(query.Section) {
		if len(rows) == batchSize {
			if result := project(true); result != nil {
				return result
			}
			rows = rows[:0]
		}
		rows = append(rows, row)
	}
	return project(false)
}

// Expose only build identities and user-facing fields. Internal command
// templates, provider properties and launch arguments never cross this boundary.
func (v workspaceBuildView) rows(section string) iter.Seq[map[string]any] {
	return func(yield func(map[string]any) bool) {
		for i := range v.instances {
			instance := &v.instances[i]
			model := instance.Model
			if !instance.modelLoaded {
				model.Projects = nil
				model.Tasks = nil
				model.Targets = nil
			}
			switch section {
			case "", "summary":
				declared := 0
				for _, task := range instance.System.Tasks {
					if !task.FromModel {
						declared++
					}
				}
				if !yield(map[string]any{
					"instanceID": instance.ID, "pluginID": instance.PluginID, "buildSystemID": instance.BuildSystemID,
					"displayName": instance.DisplayName, "root": instance.Root, "selected": instance.ID == v.selected["instanceID"],
					"modelSource": instance.ModelSource, "modelLoaded": instance.modelLoaded, "modelLoading": instance.modelLoading, "modelError": instance.modelError,
					"projectCount": len(model.Projects), "targetCount": len(model.Targets), "modelTaskCount": len(model.Tasks),
					"declaredTaskCount": declared, "optionCount": len(instance.System.Options),
				}) {
					return
				}
			case "projects":
				for _, project := range model.Projects {
					if !yield(map[string]any{"projectID": project.ID, "name": project.Name, "path": project.Path, "displayName": project.DisplayName}) {
						return
					}
				}
			case "targets":
				for _, target := range model.Targets {
					if !yield(map[string]any{"targetID": target.ID, "projectID": target.ProjectID, "name": target.Name, "path": target.Path, "tags": target.Tags}) {
						return
					}
				}
			case "modelTasks":
				for _, task := range model.Tasks {
					if !yield(map[string]any{"modelTaskID": task.ID, "projectID": task.ProjectID, "name": task.Name, "path": task.Path, "displayName": task.DisplayName, "execution": task.Execution}) {
						return
					}
				}
			case "declaredTasks":
				for _, task := range instance.System.Tasks {
					if !task.FromModel && !yield(map[string]any{"taskID": task.ID, "displayName": task.DisplayName, "group": task.Group, "scopes": task.Scopes, "execution": task.Source, "requiresUserArguments": task.RequiresUserArguments}) {
						return
					}
				}
			case "options":
				for _, option := range instance.System.Options {
					if !yield(map[string]any{"optionID": option.ID, "displayName": option.DisplayName, "kind": option.Kind, "value": instance.Options[option.ID]}) {
						return
					}
				}
			}
		}
	}
}
