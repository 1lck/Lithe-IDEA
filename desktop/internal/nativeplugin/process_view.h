#ifndef LITHE_PROCESS_VIEW_H
#define LITHE_PROCESS_VIEW_H

/* A view in a process of its own: a tool window, an editor tab or a region of the
 * settings, which is a page and the calls lithe_native.h lets it make to its backend. */
#include "process_page.h"

enum {
    /* PROC_OPEN: u32 how many calls it may have at a time, 0 without a backend, and u32
     * lengths of surface, locale, editor title and editor document; the strings. */
    PROC_COMPLETE = PROC_OWN, /* u64 request, u32 status, the result. One for every PROC_INVOKE, also a cancelled one */
    PROC_FIND_VIEW,           /* with an id: the reply has the hook's status */
    PROC_NOTIFY,              /* batch of (u32 topic length, u32 payload length, topic bytes, payload bytes) */
    /* From the process. */
    PROC_INVOKE = 64,         /* u64 request, u32 length of the function, the function, the parameters */
    PROC_CANCEL               /* u64 request */
};

/* Why PROC_OPEN failed, after those every surface has; and what its reply offers. */
enum { PROC_NOT_BOUND = 64, PROC_NO_TITLE, PROC_NO_DOCUMENT };
enum { PROC_CAN_FIND = 1, PROC_CAN_NOTIFY = 2 };

extern const ProcSurface proc_view;

#endif
