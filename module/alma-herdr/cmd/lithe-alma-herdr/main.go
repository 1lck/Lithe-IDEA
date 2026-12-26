// Command lithe-alma-herdr is the backend of the Lithe plugin: Lithe starts it,
// speaks to it over its standard streams and shows the windows it draws.
package main

import (
	"flag"
	"log"
	"runtime"

	"alma-herdr/plugin"
)

func init() { runtime.LockOSThread() }

func main() {
	state := flag.String("state", "", "folder for drafts, pins and such")
	flag.Parse()
	if err := plugin.Run(*state, plugin.Live()); err != nil {
		log.Fatal(err)
	}
}
