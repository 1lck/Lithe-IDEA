package pluginservice

import (
	"context"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginicons"
)

// The places of a ui.fileMenus entry: the text of a file, its tab, and its row in the project tree.
const (
	FileMenuEditor      = "editor"
	FileMenuEditorTab   = "editorTab"
	FileMenuProjectTree = "projectTree"
)

// fileMenuTimeout bounds the function behind a menu entry, which nothing in the window waits for.
const fileMenuTimeout = 15 * time.Minute

// FileMenu is one menu a plugin declares under ui.fileMenus (plan API-03): entries it adds to the
// context menu of the files its patterns name.
type FileMenu struct {
	core.FileMenuOffer
	PluginID   string
	PluginName string
	Version    string
	// Package is the installed package directory, read only.
	Package string
	Items   []FileMenuItem
}

// FileMenuItem calls Function, or opens a submenu of Items.
type FileMenuItem struct {
	ID              string
	Title           string
	Function        string
	Items           []FileMenuItem
	SeparatorBefore bool
	// IconHost names a host icon; Icon instead names read-only package resources.
	IconHost string
	Icon     pluginicons.Declaration
}

// FileMenus lists the file menus in the order Core's catalog sorted them.
func (snapshot InstalledSnapshot) FileMenus() []FileMenu {
	var menus []FileMenu
	for _, declared := range snapshot.catalog.FileMenus {
		installed := snapshot.manifests[declared.PluginIndex].entry.Installed
		menus = append(menus, FileMenu{
			FileMenuOffer: core.FileMenuOffer{ID: declared.ID, Files: declared.Files, Places: declared.Places, Mode: declared.Mode},
			PluginID:      declared.PluginID, PluginName: declared.PluginName, Version: installed.Version, Package: installed.Path,
			Items: fileMenuItems(declared.Items),
		})
	}
	return menus
}

func fileMenuItems(declared []core.ContributedFileMenuItem) []FileMenuItem {
	var items []FileMenuItem
	for _, entry := range declared {
		item := FileMenuItem{ID: entry.ID, Title: entry.Title, Function: entry.Function, Items: fileMenuItems(entry.Items), SeparatorBefore: entry.SeparatorBefore}
		item.IconHost, item.Icon = declaredIcon(entry.Icon)
		items = append(items, item)
	}
	return items
}

// Icons lists the package icons of the menu's entries.
func (menu FileMenu) Icons() []pluginicons.Declaration {
	var icons []pluginicons.Declaration
	for _, item := range menu.Items {
		if item.Icon.Path != "" {
			icons = append(icons, item.Icon)
		}
		icons = append(icons, FileMenu{Items: item.Items}.Icons()...)
	}
	return icons
}

// FileMenuRequest is what the function behind an entry is told about the file.
type FileMenuRequest struct {
	ItemID string `json:"itemID"`
	Place  string `json:"place"`
	// Resource is the file in the workspace, nil for one outside it.
	Resource *Resource `json:"resource"`
	// Document is the file's open document, absent when it is not open.
	Document *EditedDocument `json:"document,omitempty"`
	Language string          `json:"language"`
}

// RunFileMenuItem calls the function behind item for the workspace at workspacePath, starting the
// plugin's backend first. path is the file in the workspace, empty for one outside it. What the
// function answers means nothing to the host.
func (s *Service) RunFileMenuItem(ctx context.Context, menu FileMenu, item FileMenuItem, workspacePath, path string, request FileMenuRequest) error {
	if s == nil || s.Host == nil {
		return ErrBackendUnavailable
	}
	workspace, ok := s.Contexts.ByPath(workspacePath)
	if !ok || !workspace.Trusted {
		return ErrContextExpired
	}
	if path != "" {
		request.Resource = &Resource{RootID: s.Contexts.RootID(menu.PluginID, workspace.Path), Path: path}
	}
	session, err := s.Host.EnsureBackendVersion(ctx, menu.PluginID, menu.Version)
	if err != nil {
		return err
	}
	request.ItemID = item.ID
	_, err = session.Call(ctx, item.Function, mustMarshal(request), mustMarshal(workspace.ContextRef), fileMenuTimeout)
	return err
}
