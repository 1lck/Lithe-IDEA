#ifndef LITHE_PROCESS_MODEL_H
#define LITHE_PROCESS_MODEL_H

/* What Viva keeps for a library apart from its declaration, in the library's process:
 * images (process_images.c), trees (process_tree.c) and tables (process_table.c). Each
 * answers as Viva does and has the desktop do the same with an order. The user can change
 * a tree or a table there at the same time. What the desktop reports counts, unless it
 * saw that before the library's last change, which then is done once more. */
#include "process_page.h"

/* Adds an order after all others. false if there are too many. */
bool proc_order(uint32_t op, uint64_t id, const void *head, size_t hn, const void *data, size_t n);

int32_t proc_image_call(uint32_t op, const void *args, void *out);
bool proc_image_known(uint64_t number);
void proc_images_sent(void);

int32_t proc_tree_call(uint32_t op, const void *args, void *out);
bool proc_tree_known(uint64_t number);
void proc_tree_answer(uint64_t number, uint32_t edges, const VTreeState *seen, VTreeState *out);
void proc_tree_saw(uint64_t number, uint32_t edges, const VTreeState *seen, uint32_t page);

/* The calls between V_OP_TABLE_BEGIN and _END, which are only good together. */
bool proc_table_open(void);
int32_t proc_table_part(uint32_t op, const void *args);
void proc_table_close(void);
uint32_t proc_table_key(void);
void proc_table_answer(uint32_t edges, VTableOut *out);
int32_t proc_table_call(uint32_t op, const void *args, void *out);
void proc_table_saw(uint32_t key, uint32_t edges, const VTableOut *seen, const uint8_t *chosen, size_t n, uint32_t page);
void proc_tables_prune(void);

/* Everything ordered until now went out with this page. */
void proc_trees_sent(uint32_t page);
void proc_tables_sent(uint32_t page);
enum { PROC_WAITING = 0xffffffff };

bool proc_utf8(const void *text, size_t n);
static inline bool proc_in_range(float v, float low, float high) { return v >= low && v <= high; }
static inline bool proc_text_good(const VStr *s, uint32_t limit) { return s && s->len <= limit && (!s->len || s->data); }

#endif
