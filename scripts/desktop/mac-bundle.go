// Build this host tool against the same Viva module as the desktop. Viva's
// package command requires a Mac, but its bundle and ZIP writers are portable.
package main

import (
	"fmt"
	"log"
	"os"

	"github.com/vivaui/viva/tools/appbundle"
	"github.com/vivaui/viva/tools/manifest"
)

func main() {
	switch {
	case len(os.Args) == 5 && os.Args[1] == "assemble":
		if err := assemble(os.Args[2], os.Args[3], os.Args[4]); err != nil {
			log.Fatal(err)
		}
	case len(os.Args) == 4 && os.Args[1] == "zip":
		if err := appbundle.Zip(os.Args[2], os.Args[3]); err != nil {
			log.Fatal(err)
		}
	default:
		log.Fatal("usage: mac-bundle assemble DESKTOP PROGRAM APP | zip APP ARCHIVE")
	}
}

func assemble(desktop, program, dest string) error {
	project, err := manifest.Load(desktop)
	if err != nil {
		return err
	}
	app, mac := project.App, project.Mac
	if version := os.Getenv("LITHE_MAC_BUNDLE_VERSION"); version != "" {
		app.Version = version
	}
	required, err := appbundle.RequiredMacOS(program)
	if err != nil {
		return err
	}
	if manifest.CompareVersions(required, mac.MinSystem) > 0 {
		return fmt.Errorf("program requires macOS %s, viva.toml declares %s", required, mac.MinSystem)
	}
	info := appbundle.Info{
		Name: app.Name, ID: app.ID, Version: app.Version, Executable: app.Executable,
		MinSystem: mac.MinSystem, Category: mac.Category, Copyright: mac.Copyright,
		URLSchemes: app.URLSchemes, Localizations: app.Languages,
	}
	for _, kind := range app.FileTypes {
		if kind.EnabledOn("darwin") {
			info.FileTypes = append(info.FileTypes, appbundle.FileType{
				Name: kind.Name, Extensions: kind.Extensions, UTI: kind.UTI,
			})
		}
	}
	for _, entry := range mac.Info {
		info.Extra = append(info.Extra, appbundle.KeyValue{Key: entry.Key, Value: entry.Value})
	}
	_, err = appbundle.Assemble(appbundle.Options{
		Dest: dest, Executable: program, Icon: project.Path(app.Icon), Info: info,
	})
	if err != nil {
		return err
	}
	// The signer must use exactly the entitlements declared in the manifest.
	fmt.Println(project.Path(mac.Entitlements))
	return nil
}
