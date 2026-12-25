package configfile

import (
	"os"

	"github.com/1lck/Lithe-IDEA/desktop/internal/nativeroot"
)

func openSource(root *nativeroot.Root, name string, writable bool) (*os.File, error) {
	flags := os.O_RDONLY
	if writable {
		flags = os.O_RDWR
	}
	return root.OpenFile(name, flags, 0)
}
