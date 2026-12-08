//go:build darwin

package fileclipboard

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework AppKit
#import <AppKit/AppKit.h>
static unsigned long long clipboard_revision(void) {
    @autoreleasepool {
        return (unsigned long long)[NSPasteboard generalPasteboard].changeCount;
    }
}
*/
import "C"

// Revision identifies a system clipboard write, including a replacement containing
// exactly the same paths. Reading the counter does not read any clipboard content.
func Revision() (uint64, bool) { return uint64(C.clipboard_revision()), true }
