// Command goruntime is a library with its own Go runtime. It refuses to open:
// the test only needs that runtime initialized inside the host process.
package main

import "C"

//export viva_plugin_open
func viva_plugin_open() C.int { return 1 }

func main() {}
