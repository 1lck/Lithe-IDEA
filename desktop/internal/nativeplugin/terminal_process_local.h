#ifndef LITHE_TERMINAL_PROCESS_LOCAL_H
#define LITHE_TERMINAL_PROCESS_LOCAL_H

/* What the C files behind terminal_process.h share. */
#include "terminal_process.h"
#include "process_local.h"

extern const ProcSurface proc_terminal, proc_terminal_settings;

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

/* The desktop: a Viva plugin that declares the page it was given. */
int32_t proc_page_open(VCall call, uint64_t abi, uint64_t owner, uint64_t generation, const VPlugin **out, void **instance);
bool proc_page_valid(const uint8_t *nodes, size_t n);
void proc_page_set(uintptr_t page, const uint8_t *nodes, size_t n);
void proc_page_hold(uintptr_t page, const uint64_t *widgets, size_t n);
const uint8_t *proc_page_widgets(uintptr_t page, size_t *n);

#endif
