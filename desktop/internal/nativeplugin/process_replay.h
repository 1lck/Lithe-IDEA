#ifndef LITHE_PROCESS_REPLAY_H
#define LITHE_PROCESS_REPLAY_H

/* What the two halves of the desktop's side of a page share: the declaration
 * (process_page.c) and the orders (process_orders.c). */
#include "process_page.h"

typedef struct Page {
    struct Page *next;
    VCall call;
    uint64_t owner, generation;
    Buf calls, drawings, orders, held;
    Buf widgets; /* reported by the last declaration */
    Buf painted; /* ProcDrawing: what the process was not told in the drawings; size is 1 once it was */
    Buf events, news;
    Buf images;  /* NewImage: arrived and not registered yet */
    Buf handles; /* Handle: what Viva calls the images and trees of the process */
    Buf rows;    /* the keys of the table that is being declared */
    VTable table;
    VTheme theme;
    int64_t frame; /* the clock of the last paint, */
    int64_t clock; /* and what to add to this computer's to get it */
    uintptr_t asks;
    uint32_t process, shown; /* counts the processes: that which is heard, and that of the calls */
    bool drawn, other_theme, other, moved;
    bool edited, submitted;
} Page;

/* The calls come from a process in which anything may have gone wrong. */
typedef struct {
    Page *page; /* NULL only checks the calls */
    const uint8_t *p;
    size_t n;
    uint32_t depth;
    bool paint;
} Walk;

static inline bool take(Walk *w, void *to, size_t n) {
    if (w->n < n) return false;
    memcpy(to, w->p, n);
    w->p += n;
    w->n -= n;
    return true;
}

static inline bool take_node(Walk *w, ProcNode *node, Walk *inner) {
    if (!take(w, node, sizeof *node) || node->size > w->n) return false;
    *inner = (Walk){w->page, w->p, node->size, w->depth + 1, w->paint};
    w->p += node->size;
    w->n -= node->size;
    return true;
}

bool proc_orders_valid(const uint8_t *orders, size_t n);
void proc_orders_begin(Page *page, uint64_t ctx); /* before the page is declared, */
void proc_orders_end(Page *page, uint64_t ctx);   /* and after */
void proc_orders_free(Page *page);
uint64_t proc_handle(const Page *page, uint64_t number, bool tree); /* 0 if Viva has none */

#endif
