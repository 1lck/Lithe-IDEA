package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/appearance"
	"github.com/1lck/Lithe-IDEA/desktop/internal/buildinfo"
	"github.com/1lck/Lithe-IDEA/desktop/internal/cli"
	"github.com/1lck/Lithe-IDEA/desktop/internal/configfile"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
)

// runTheme stays attached to the invoking shell and never starts a window,
// a plugin process or a project. Only set is handed to the running owner.
func runTheme(client *core.Client, cmd core.ThemeCommand) int {
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	language := i18n.Detect([]string{os.Getenv("LC_ALL"), os.Getenv("LC_MESSAGES"), os.Getenv("LANG")})
	preferences, err := store.Open()
	var result core.ThemeEdit
	if err == nil {
		result, err = executeTheme(ctx, client, preferences, cmd)
	}
	if err != nil {
		code := "theme_io"
		switch {
		case errors.Is(err, cli.ErrNoThemeOwner):
			code = "theme_owner_unavailable"
		case errors.Is(err, context.DeadlineExceeded):
			code = "theme_timeout"
		case errors.Is(err, configfile.ErrConflict):
			code = "settings_conflict"
		case errors.Is(err, configfile.ErrTooLarge):
			code = "file_too_large"
		case errors.Is(err, configfile.ErrEncoding):
			code = "invalid_utf8"
		case errors.Is(err, configfile.ErrTarget):
			code = "invalid_target"
		case errors.Is(err, os.ErrNotExist):
			code = "file_missing"
		case errors.Is(err, os.ErrPermission):
			code = "permission_denied"
		}
		result = core.ThemeEdit{Diagnostics: []core.ThemeDiagnostic{{Code: code, Path: "$", Severity: "error"}}}
	}
	if err := writeThemeResult(os.Stdout, cmd, result); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if !result.OK {
		if !cmd.JSON {
			code := "theme_invalid"
			if len(result.Diagnostics) > 0 {
				code = result.Diagnostics[0].Code
			}
			fmt.Fprintln(os.Stderr, i18n.SharedFormat(language, "desktop.theme.cliFailure", map[string]string{"code": code}))
		}
		return 1
	}
	return 0
}

func executeTheme(ctx context.Context, client *core.Client, prefs *store.Store, cmd core.ThemeCommand) (core.ThemeEdit, error) {
	if cmd.Operation == "schema" {
		doc, err := client.ThemeSchemas(ctx)
		return core.ThemeEdit{OK: err == nil, Document: doc}, err
	}
	if cmd.Operation == "set" {
		build := ""
		if buildinfo.Development {
			build = cli.DevelopmentBuild()
		}
		return cli.SetTheme(ctx, cli.InstanceID(prefs.Dir(), build), cmd)
	}
	root, err := pluginpkg.DefaultRoot()
	if err != nil {
		return core.ThemeEdit{}, err
	}
	plugins, catalogErr := pluginservice.ReadThemes(ctx, client, prefs, root)
	if err := ctx.Err(); err != nil {
		return core.ThemeEdit{}, err
	}
	// A damaged unrelated package is not a reason to reject a standalone
	// theme. Preserve valid projections and report the partial inventory
	// without leaking a manifest's text, the package path or its log.
	result, err := planThemeFiles(ctx, client, prefs, cmd, plugins, app.SystemAppearance() == app.AppearanceDark)
	if catalogErr != nil {
		result.Diagnostics = append(result.Diagnostics, core.ThemeDiagnostic{Code: "plugin_catalog_partial", Path: "plugins", Severity: "warning"})
	}
	return result, err
}

func planThemeFiles(ctx context.Context, client *core.Client, prefs *store.Store, cmd core.ThemeCommand, plugins []core.ThemePlugin, dark bool) (reply core.ThemeEdit, err error) {
	switch cmd.Operation {
	case "create", "generate", "import", "update", "delete":
		// A theme can be selected by another process at any time. The
		// in-use check, read and replacement share the application's lock.
		var unlock func() error
		unlock, err = prefs.LockSettings(ctx)
		if err != nil {
			return core.ThemeEdit{}, err
		}
		defer func() { err = errors.Join(err, unlock()) }()
	}
	sources, err := appearance.Read(ctx, prefs.Dir(), plugins, appearance.NativeANSI(), dark)
	if err != nil {
		return core.ThemeEdit{}, err
	}
	var source *string
	if cmd.Path != "" {
		var localID string
		source, localID, err = sources.ReadDocument(ctx, cmd.Path)
		if err != nil {
			return core.ThemeEdit{}, err
		}
		if cmd.Operation == "validate" {
			cmd.ID = localID
		}
	}
	result, err := client.PlanThemeEdit(ctx, sources.Input, cmd, source)
	if err != nil {
		return core.ThemeEdit{}, err
	}
	if result.OK && result.Target != "" {
		if err := sources.Write(ctx, result, nil); err != nil {
			return core.ThemeEdit{}, err
		}
		result.Content = ""
	}
	return result, nil
}

func writeThemeResult(out io.Writer, cmd core.ThemeCommand, result core.ThemeEdit) error {
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	if len(result.Document) > 0 && result.OK {
		return encoder.Encode(result.Document)
	}
	if cmd.JSON || cmd.Resolved || cmd.Operation == "validate" || cmd.Operation == "show" || !result.OK {
		return encoder.Encode(result)
	}
	if cmd.Operation == "list" {
		for _, entry := range result.Choices {
			if _, err := fmt.Fprintf(out, "%s\t%s\n", entry.ID, entry.Name); err != nil {
				return err
			}
		}
		return nil
	}
	if result.Theme != nil {
		_, err := fmt.Fprintln(out, result.Theme.ID)
		return err
	}
	_, err := fmt.Fprintln(out, result.Target)
	return err
}
