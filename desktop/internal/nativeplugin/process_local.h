#ifndef LITHE_PROCESS_LOCAL_H
#define LITHE_PROCESS_LOCAL_H

/* What the C files behind process.h share, and what a surface builds on. */
#include "process.h"
#include "process_viva.h"

#include <stdatomic.h>
#include <stdbool.h>
#include <stddef.h>
#include <stdlib.h>
#include <string.h>

/* What a library is opened as: the entry point it exports for that, and what the process
 * does with it between messages. All of it runs on the UI thread. */
typedef struct ProcSurface {
    const char *entry;
    /* Calls the entry point. p is what the surface asked for in PROC_OPEN. */
    int32_t (*open)(void *library, void *entry, void *instance, const uint8_t *p, uint32_t n, uint64_t *features);
    /* What the library asks of Viva in the phase ctx. */
    int32_t (*call)(uint64_t ctx, uint32_t op, const void *args, void *out);
    void (*handle)(const ProcHeader *h, const uint8_t *p);
    /* Does what is due after everything that arrived was handled, and returns for how
     * many nanoseconds nothing more is; negative is until something arrives. */
    int64_t (*turn)(void);
    void (*stop)(void); /* before the library is stopped; may be NULL */
} ProcSurface;

/* The process: process.c. */
enum { OWNER = 1, GENERATION = 1 };
enum { PROC_DECLARE = 1, PROC_PAINT = 2 };

extern atomic_bool proc_bound; /* the library is open */
extern atomic_bool proc_woken; /* it wants another turn */
extern bool proc_failed;       /* it misbehaved, and the desktop was told */
extern uint64_t proc_phase;    /* the ctx in which it may call Viva now, or 0 */

bool proc_again(void); /* asks for another turn, from any thread; false without a library */
void proc_message(uint32_t type, int32_t status, const void *a, size_t an, const void *b, size_t bn);
void proc_reply(uint32_t id, int32_t status, const void *a, size_t an, const void *b, size_t bn);
void proc_fail(const char *what, int32_t status);
int32_t proc_draw(void); /* lets the library declare itself */
_Noreturn void proc_run(const ProcSurface *const *surfaces);

/* The system: process_unix.c and process_windows.c. proc_main returns unless the
 * arguments are those of such a process. Then it takes over the channel to the desktop
 * and this thread, the UI thread, and calls proc_run. The surfaces end with NULL. */
typedef struct { const void *p; size_t n; } ProcPart;
typedef struct { uint8_t *p; size_t n, cap; } Buf;
enum { PROC_PARTS = 3 };

void proc_main(int argc, char **argv, const ProcSurface *const *surfaces);
int64_t proc_clock(void); /* nanoseconds */
/* From any thread. The desktop always reads, so this only waits for its reader to catch
 * up. Without a desktop there is nothing left to do, and the process ends. */
void proc_send(const ProcPart *parts, int count);
ptrdiff_t proc_receive(void *to, size_t cap); /* 0 if nothing is there yet, -1 without a desktop */
void proc_wait(int64_t ns);                   /* for the desktop or proc_wake; negative is without a limit */
void proc_wake(void);                         /* from any thread */
bool proc_ui_thread(void);
void *proc_load(const char *path);
void *proc_symbol(void *library, const char *name);
bool proc_same_image(const void *a, const void *b);
/* Reads at most limit bytes of a file that is one. */
bool proc_file(const char *path, size_t limit, Buf *to);
void *proc_pages(size_t n);
void proc_give_back(void *p, size_t n);
_Noreturn void proc_exit(int code); /* at once, without the library's exit handlers */
void proc_exit_soon(void);          /* in a second, whatever the library does until then */

/* A large buffer comes from the system and not from malloc, which would keep the
 * megabytes of every flood of output after it is freed. */
enum { SMALL = 64 << 10 };

static inline void release(Buf *b) {
    if (b->cap > SMALL) proc_give_back(b->p, b->cap);
    else free(b->p);
}

static inline void reserve(Buf *b, size_t more) {
    if (b->cap - b->n >= more) return;
    Buf next = {.n = b->n, .cap = b->cap ? b->cap : 4096};
    while (next.cap - next.n < more) next.cap *= 2;
    if (next.cap > SMALL) next.p = proc_pages(next.cap);
    else next.p = malloc(next.cap);
    if (!next.p) abort();
    if (b->n) memcpy(next.p, b->p, b->n);
    release(b);
    *b = next;
}

static inline void put(Buf *b, const void *data, size_t n) {
    if (!n) return;
    reserve(b, n);
    memcpy(b->p + b->n, data, n);
    b->n += n;
}

static inline void put32(Buf *b, uint32_t v) { put(b, &v, sizeof v); }

/* Keep what an ordinary turn needs and give the rest back. */
static inline void trim(Buf *b) {
    if (b->n || b->cap <= SMALL) return;
    release(b);
    *b = (Buf){0};
}

#endif
