#ifndef LITHE_PROCESS_H
#define LITHE_PROCESS_H

#include <stdint.h>

/* What the desktop and a process that runs one plugin library say to each other, over a
 * socket pair, or a named pipe on Windows. That process is the desktop's own executable,
 * which is taken over before Go starts, so a crash of the library ends that process and
 * not the desktop. An update can replace the executable while the desktop runs, and the
 * desktop then starts the new one. PROC_VERSION catches that, but only a new one that
 * still knows PROC_ARGUMENT, which must stay as it is once it was released.
 *
 * Every message is a ProcHeader and its payload, in the byte order of the machine.
 * A nonzero id asks for one PROC_REPLY with that id. It is sent at the end of the
 * turn, after everything that shows the effect of the request.
 *
 * What a library is opened as is its surface: a view, a terminal, or its settings. A surface
 * has its own messages, which start at PROC_OWN. Nothing here or in process* depends on
 * what they are. */
#define PROC_ARGUMENT "--lithe-plugin-process"

enum {
    PROC_VERSION = 5,
    PROC_SOCKET = 3,                 /* the descriptor the process inherits; on Windows its second argument is the handle */
    PROC_MAX_MESSAGE = 17 << 20,
    PROC_CRASHED = 128               /* the exit code after a crash, plus the signal; on Windows it is that of the exception */
};

enum {
    /* To the process, once: u32 version and the lengths of three strings, the path of the
     * library, the symbol of its descriptor, which may be empty, and that of the surface's
     * entry point; the strings; what the surface needs. The reply has a u64, what the
     * library can do. */
    PROC_OPEN = 1,
    /* From the process. */
    PROC_REPLY,        /* status; the payload depends on the request */
    PROC_FAILED,       /* status; text: the library misbehaved but did not crash */
    PROC_OWN = 16
};

/* Why PROC_OPEN failed: the status of its reply. */
enum { PROC_NOT_LOADED = 1, PROC_NO_ENTRY, PROC_OTHER_VIVA, PROC_REFUSED, PROC_BAD_TABLE, PROC_UPDATED };

typedef struct ProcHeader {
    uint32_t type, size, id;
    int32_t status;
} ProcHeader;

#endif
