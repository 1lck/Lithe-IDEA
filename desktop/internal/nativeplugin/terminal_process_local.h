#ifndef LITHE_TERMINAL_PROCESS_LOCAL_H
#define LITHE_TERMINAL_PROCESS_LOCAL_H

/* What the C files behind terminal_process.h share. */
#include "terminal_process.h"
#include "terminal_process_viva.h"

#include <stdbool.h>
#include <stddef.h>
#include <stdlib.h>
#include <string.h>
#include <sys/mman.h>

typedef struct { uint8_t *p; size_t n, cap; } Buf;

/* A large buffer comes from the system and not from malloc, which would keep the
 * megabytes of every flood of output after it is freed. */
enum { SMALL = 64 << 10 };

static inline void release(Buf *b) {
    if (b->cap > SMALL) munmap(b->p, b->cap);
    else free(b->p);
}

static inline void reserve(Buf *b, size_t more) {
    if (b->cap - b->n >= more) return;
    Buf next = {.n = b->n, .cap = b->cap ? b->cap : 4096};
    while (next.cap - next.n < more) next.cap *= 2;
    if (next.cap > SMALL) next.p = mmap(NULL, next.cap, PROT_READ | PROT_WRITE, MAP_PRIVATE | MAP_ANON, -1, 0);
    else next.p = malloc(next.cap);
    if (!next.p || next.p == MAP_FAILED) abort();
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

/* How a Viva call of a settings page travels. The process writes such calls down and
 * the desktop makes them, both from this one table in the one executable they are.
 * Offsets are those of the argument struct and 0 for what it does not have. */
typedef struct ProcOp {
    uint16_t op, args, out;  /* the operation and the sizes of its structs */
    uint16_t local;          /* what follows from here means nothing to another process */
    uint16_t text[3];        /* strings; the last one of an input is its value */
    uint16_t options, count; /* an array of strings */
    uint16_t children, owner;
    uint16_t edge;           /* the word of the out struct that says what the user just did, */
    uint32_t edges;          /* and its bits that do */
    uint32_t refused;        /* flags that ask for something once, which a page that is shown again cannot */
} ProcOp;

const ProcOp *proc_op(uint32_t op);

/* The process: terminal_process.c for both kinds, terminal_process_settings.c for a page. */
enum { OWNER = 1, GENERATION = 1 };

void proc_message(uint32_t type, int32_t status, const void *a, size_t an, const void *b, size_t bn);
void proc_reply(uint32_t id, int32_t status, const void *a, size_t an, const void *b, size_t bn);
void proc_fail(const char *what, int32_t status);
int32_t proc_draw(void);

int32_t settings_open(void *bind, void *instance);
int32_t settings_call(uint64_t ctx, uint32_t op, const void *args, void *out);
void settings_handle(const ProcHeader *h, const uint8_t *p);
void settings_turn(bool woken);

/* The desktop: a Viva plugin that declares the page it was given. */
int32_t proc_page_open(VCall call, uint64_t abi, uint64_t owner, uint64_t generation, const VPlugin **out, void **instance);
bool proc_page_valid(const uint8_t *nodes, size_t n);
void proc_page_set(uintptr_t page, const uint8_t *nodes, size_t n);
void proc_page_hold(uintptr_t page, const uint64_t *widgets, size_t n);
const uint8_t *proc_page_widgets(uintptr_t page, size_t *n);

#endif
