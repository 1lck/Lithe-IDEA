package crashorigin

import "fmt"

// CauseName is the name developers know the cause by, such as 0xC0000005.
func (c Crash) CauseName() string { return fmt.Sprintf("0x%08X", c.Cause) }
