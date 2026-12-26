//go:build cgo

/* Everything a library can be opened as in a process of its own. This is the one place
 * where process.c meets the surfaces. */
#include "process_view.h"
#include "terminal_process_local.h"

static const ProcSurface *const surfaces[] = {&proc_view, &proc_terminal, &proc_terminal_settings, NULL};

#ifdef _WIN32
__attribute__((constructor)) static void lithe_plugin_process(void) { proc_main(__argc, __argv, surfaces); }
#else /* macOS and glibc hand the arguments to constructors */
__attribute__((constructor)) static void lithe_plugin_process(int argc, char **argv) { proc_main(argc, argv, surfaces); }
#endif
