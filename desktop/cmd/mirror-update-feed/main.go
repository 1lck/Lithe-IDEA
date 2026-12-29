// Command mirror-update-feed writes the update feed of a download mirror from
// the feed "viva feed" wrote: the same archives and patches at the mirror's
// addresses, signed again with $VIVA_UPDATE_KEY. Running viva feed a second time
// would cut every patch again, which is most of the time a feed takes.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/vivaui/viva/update"
)

func main() {
	in := flag.String("in", "", "feed viva feed wrote")
	out := flag.String("out", "", "feed to write for the mirror; its signature goes to <out>.sig")
	from := flag.String("from", "", "address the feed's archives are served from")
	to := flag.String("to", "", "address the mirror serves the same archives from")
	notes := flag.String("notes", "", "page describing the release on the mirror")
	flag.Parse()
	if err := run(*in, *out, *from, *to, *notes, os.Getenv("VIVA_UPDATE_KEY")); err != nil {
		fmt.Fprintln(os.Stderr, "mirror-update-feed:", err)
		os.Exit(1)
	}
}

func run(in, out, from, to, notes, key string) error {
	for _, address := range []string{from, to, notes} {
		if !strings.HasPrefix(address, "https://") {
			return fmt.Errorf("-from, -to and -notes must be HTTPS addresses, not %q", address)
		}
	}
	private, err := update.ParsePrivateKey(key)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(in)
	if err != nil {
		return err
	}
	mirrored, err := mirror(data, from, to, notes)
	if err != nil {
		return err
	}
	signature, err := update.Sign(mirrored, private)
	if err != nil {
		return err
	}
	if err := os.WriteFile(out, mirrored, 0o644); err != nil {
		return err
	}
	return os.WriteFile(out+".sig", []byte(signature), 0o644)
}

// mirror moves every download of the feed in data from one address to another.
// A download outside from fails it: the mirror's feed would send clients
// somewhere else than the mirror.
func mirror(data []byte, from, to, notes string) ([]byte, error) {
	var feed update.Feed
	if err := json.Unmarshal(data, &feed); err != nil {
		return nil, err
	}
	if len(feed.Latest.Assets) == 0 {
		return nil, errors.New("the feed lists no archives")
	}
	from, to = strings.TrimRight(from, "/")+"/", strings.TrimRight(to, "/")+"/"
	move := func(address *string) error {
		name, found := strings.CutPrefix(*address, from)
		if !found {
			return fmt.Errorf("%s is not served from %s", *address, from)
		}
		*address = to + name
		return nil
	}
	for i := range feed.Latest.Assets {
		asset := &feed.Latest.Assets[i]
		if err := move(&asset.URL); err != nil {
			return nil, err
		}
		for j := range asset.Patches {
			if err := move(&asset.Patches[j].URL); err != nil {
				return nil, err
			}
		}
	}
	feed.Latest.NotesURL = notes
	return json.MarshalIndent(feed, "", "  ")
}
