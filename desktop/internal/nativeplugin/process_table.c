//go:build cgo

/* The tables of a library: the keys of their rows and columns, and what is chosen, sorted
 * and focused. */
#include "process_model.h"

typedef struct {
    uint32_t key;
    bool declared, several; /* several rows can be chosen */
    uint32_t sent;          /* the page that has the library's last change, PROC_WAITING until it is sent */
    Buf rows, columns, chosen;
    VTableOut seen;
} Table;

static Buf tables;
static struct { bool open; VTable head; Buf rows, columns; } next;

static size_t count_of(const Buf *keys) { return keys->n / sizeof(uint64_t); }

static int32_t index_of(const Buf *keys, uint64_t key) {
    const uint64_t *all = (const uint64_t *)keys->p;
    if (key)
        for (size_t i = 0; i < count_of(keys); i++)
            if (all[i] == key) return (int32_t)i;
    return -1;
}

static Table *find(uint32_t key) {
    Table *all = (Table *)tables.p;
    for (size_t i = 0; i < tables.n / sizeof *all; i++)
        if (all[i].key == key) return &all[i];
    return NULL;
}

static void clear(Table *t) {
    release(&t->rows);
    release(&t->columns);
    release(&t->chosen);
}

static bool flag(uint32_t flags, uint32_t all) { return !(flags & ~all); }

static int by_value(const void *a, const void *b) {
    uint64_t x = *(const uint64_t *)a, y = *(const uint64_t *)b;
    return (x > y) - (x < y);
}

static bool unique(const Buf *keys) {
    const uint64_t *all = (const uint64_t *)keys->p;
    size_t n = count_of(keys), i = 1;
    while (i < n && all[i - 1] < all[i]) i++;
    if (i >= n) return true;
    Buf sorted = {0};
    put(&sorted, keys->p, keys->n);
    qsort(sorted.p, n, sizeof *all, by_value);
    all = (const uint64_t *)sorted.p;
    for (i = 1; i < n && all[i - 1] != all[i];) i++;
    release(&sorted);
    return i == n;
}

static int32_t begin(const VTable *a) {
    if (a->size < sizeof *a || a->reserved || !flag(a->flags, V_TABLE_FLAGS_ALL) || !a->columns || a->frozen > a->columns ||
        !proc_in_range(a->row_height, 0, 10000) || !proc_in_range(a->font_size, 0, 512) || !proc_in_range(a->padding, 0, 10000)) return V_INVALID;
    if (a->columns > V_TABLE_MAX_COLUMNS || a->rows > V_TABLE_MAX_ROWS || a->rows * a->columns > V_TABLE_MAX_CELLS) return V_LIMIT;
    next.open = true;
    next.head = *a;
    next.rows.n = next.columns.n = 0;
    return V_OK;
}

static int32_t column(const VTableColumn *a) {
    if (a->size < sizeof *a || a->reserved || a->reserved2 || a->alignment > V_TABLE_ALIGN_MAX || !flag(a->flags, V_TABLE_COLUMN_FLAGS_ALL) || !a->key ||
        !proc_in_range(a->width, 0, 100000) || !proc_in_range(a->inset, 0, 10000) || !proc_in_range(a->end_inset, 0, 10000)) return V_INVALID;
    if (next.rows.n || count_of(&next.columns) >= next.head.columns) return V_INVALID;
    put(&next.columns, &a->key, sizeof a->key);
    return V_OK;
}

static int32_t row(const VTableRow *a) {
    if (a->size < sizeof *a || a->reserved || a->reserved2 || !a->key || a->count != next.head.columns || !a->cells ||
        count_of(&next.columns) != next.head.columns || count_of(&next.rows) >= next.head.rows) return V_INVALID;
    put(&next.rows, &a->key, sizeof a->key);
    return V_OK;
}

static int32_t finish(const VLeaf *a) {
    const Table *t = find(next.head.key);
    bool whole = count_of(&next.columns) == next.head.columns && count_of(&next.rows) == next.head.rows;
    return a->size < sizeof *a || a->reserved || !whole || (t && t->declared) || !unique(&next.rows) || !unique(&next.columns) ? V_INVALID : V_OK;
}

bool proc_table_open(void) { return next.open; }
uint32_t proc_table_key(void) { return next.head.key; }

void proc_table_close(void) {
    next.open = false;
    next.rows.n = next.columns.n = 0;
    trim(&next.rows);
}

int32_t proc_table_part(uint32_t op, const void *args) {
    if ((op == V_OP_TABLE_BEGIN) == next.open) return V_INVALID;
    switch (op) {
    case V_OP_TABLE_BEGIN: return begin(args);
    case V_OP_TABLE_COLUMN: return column(args);
    case V_OP_TABLE_ROW: return row(args);
    case V_OP_TABLE_END: return finish(args);
    }
    return V_INVALID;
}

/* Rows that are gone are not chosen any more. */
static void keep_rows(Table *t) {
    uint64_t *chosen = (uint64_t *)t->chosen.p;
    size_t kept = 0;
    for (size_t i = 0; i < count_of(&t->chosen); i++)
        if (index_of(&t->rows, chosen[i]) >= 0) chosen[kept++] = chosen[i];
    t->chosen.n = kept * sizeof *chosen;
    if (index_of(&t->rows, t->seen.selected_key) < 0) t->seen.selected_key = 0;
}

static bool same(const Buf *a, const Buf *b) { return a->n == b->n && (!a->n || !memcmp(a->p, b->p, a->n)); }

static void swap(Buf *a, Buf *b) {
    const Buf c = *a;
    *a = *b;
    *b = c;
}

/* Ends the table that is open. */
void proc_table_answer(uint32_t edges, VTableOut *out) {
    Table *t = find(next.head.key);
    if (!t) {
        const Table fresh = {.key = next.head.key};
        put(&tables, &fresh, sizeof fresh);
        t = find(next.head.key);
    }
    t->declared = true;
    t->several = next.head.flags & (V_TABLE_MULTI_SELECT | V_TABLE_CHECKBOXES);
    bool changed = !same(&t->rows, &next.rows);
    swap(&t->rows, &next.rows);
    swap(&t->columns, &next.columns);
    if (changed) keep_rows(t);
    if (index_of(&t->columns, t->seen.sort_column_key) < 0) t->seen.sort_column_key = 0;

    const VTableOut *s = &t->seen;
    VTableOut o = {.size = sizeof o, .row_count = next.head.rows, .column_count = next.head.columns,
        .selected_row = index_of(&t->rows, s->selected_key), .focused_row = index_of(&t->rows, s->focused_key),
        .sort_column = index_of(&t->columns, s->sort_column_key), .clicked_row = -1, .clicked_column = -1, .clicked_filter = -1};
    o.selected_count = t->several ? (uint32_t)count_of(&t->chosen) : o.selected_row >= 0;
    if (edges & V_TABLE_CLICKED_ROW) o.clicked_row = index_of(&t->rows, s->clicked_row_key);
    if (edges & V_TABLE_CLICKED_HEADER) o.clicked_column = index_of(&t->columns, s->clicked_column_key);
    if (edges & V_TABLE_CLICKED_FILTER) o.clicked_filter = index_of(&t->columns, s->clicked_filter_key);
    o.flags = edges & (V_TABLE_CHANGED | V_TABLE_SORT_CHANGED);
    if (o.clicked_row >= 0) o.flags |= V_TABLE_CLICKED_ROW, o.clicked_row_key = s->clicked_row_key;
    if (o.clicked_column >= 0) o.flags |= V_TABLE_CLICKED_HEADER, o.clicked_column_key = s->clicked_column_key;
    if (o.clicked_filter >= 0) o.flags |= V_TABLE_CLICKED_FILTER, o.clicked_filter_key = s->clicked_filter_key;
    if (o.focused_row >= 0) o.flags |= V_TABLE_FOCUSED, o.focused_key = s->focused_key;
    if (o.selected_row >= 0) o.selected_key = s->selected_key;
    if (o.sort_column >= 0) o.sort_column_key = s->sort_column_key, o.sort_direction = s->sort_direction;
    *out = o;
}

static bool order(Table *t, uint32_t op, uint32_t mode, uint64_t item) {
    const VTableAct args = {.size = sizeof args, .key = t->key, .mode = mode, .item = item, .index = -1};
    if (!proc_order(op, t->key, &args, sizeof args, NULL, 0)) return false;
    if (op != V_OP_TABLE_FOCUS) t->sent = PROC_WAITING;
    return true;
}

static int32_t choose(Table *t, uint32_t mode, uint64_t key) {
    int32_t at = t->several ? index_of(&t->chosen, key) : t->seen.selected_key == key && key ? 0 : -1;
    size_t n = t->several ? count_of(&t->chosen) : t->seen.selected_key != 0;
    /* What makes no difference is no order, or a library that chooses a row whenever it
     * draws would never come to rest. */
    if (mode == V_TABLE_CLEAR && !n && !t->seen.selected_key) return V_OK;
    if (mode == V_TABLE_REPLACE && at >= 0 && n == 1 && t->seen.selected_key == key) return V_OK;
    if (mode == V_TABLE_ADD && at >= 0 && t->seen.selected_key == key) return V_OK;
    if (!order(t, V_OP_TABLE_SELECT, mode, mode == V_TABLE_CLEAR ? 0 : key)) return V_LIMIT;
    if (mode == V_TABLE_CLEAR || mode == V_TABLE_REPLACE) t->chosen.n = 0, at = mode == V_TABLE_CLEAR ? 0 : -1;
    if (mode == V_TABLE_CLEAR) {
        t->seen.selected_key = 0;
    } else if (mode == V_TABLE_TOGGLE && at >= 0) {
        if (t->several) {
            t->chosen.n -= sizeof key;
            memmove(t->chosen.p + (size_t)at * sizeof key, t->chosen.p + ((size_t)at + 1) * sizeof key, t->chosen.n - (size_t)at * sizeof key);
        }
        if (t->seen.selected_key == key) t->seen.selected_key = 0;
    } else {
        if (t->several && at < 0) put(&t->chosen, &key, sizeof key);
        t->seen.selected_key = key;
    }
    return V_OK;
}

static int32_t sort(Table *t, uint32_t direction, uint64_t key) {
    if (t->seen.sort_column_key == key && (!key || t->seen.sort_direction == direction)) return V_OK;
    if (!order(t, V_OP_TABLE_SORT, direction, key)) return V_LIMIT;
    t->seen.sort_column_key = key;
    t->seen.sort_direction = direction;
    return V_OK;
}

int32_t proc_table_call(uint32_t op, const void *args, void *out) {
    const VTableAct *a = args;
    if (a->size < sizeof *a || a->reserved || a->reserved2) return V_INVALID;
    Table *t = find(a->key);
    uint32_t most = op == V_OP_TABLE_SELECT ? V_TABLE_CLEAR : op == V_OP_TABLE_SORT ? V_TABLE_SORT_MAX : op == V_OP_TABLE_FOCUS ? V_TABLE_FOCUS_CLEAR : 0;
    if (!t || a->mode > most) return V_INVALID;
    bool none = (op == V_OP_TABLE_SELECT && a->mode == V_TABLE_CLEAR) || (op == V_OP_TABLE_SORT && !a->mode) || (op == V_OP_TABLE_FOCUS && a->mode);
    const Buf *keys = op == V_OP_TABLE_SORT ? &t->columns : &t->rows;
    int32_t i = a->item ? index_of(keys, a->item) : a->index;
    if (!none && (i < 0 || (size_t)i >= count_of(keys))) return V_INVALID;
    uint64_t key = none ? 0 : ((const uint64_t *)keys->p)[i];
    if (op == V_OP_TABLE_SELECT) return choose(t, a->mode, key);
    if (op == V_OP_TABLE_SORT) return sort(t, a->mode, key);
    if (op == V_OP_TABLE_FOCUS) return order(t, op, a->mode, key) ? V_OK : V_LIMIT;
    if (!out) return V_INVALID;
    *(uint32_t *)out = t->several ? index_of(&t->chosen, key) >= 0 : t->seen.selected_key == key;
    return V_OK;
}

void proc_table_saw(uint32_t key, uint32_t edges, const VTableOut *seen, const uint8_t *chosen, size_t n, uint32_t page) {
    Table *t = find(key);
    if (!t) return;
    VTableOut last = t->seen;
    t->seen = *seen;
    if (!(edges & V_TABLE_CLICKED_ROW)) t->seen.clicked_row_key = last.clicked_row_key;
    if (!(edges & V_TABLE_CLICKED_HEADER)) t->seen.clicked_column_key = last.clicked_column_key;
    if (!(edges & V_TABLE_CLICKED_FILTER)) t->seen.clicked_filter_key = last.clicked_filter_key;
    if (page < t->sent) { /* the desktop did not have the library's last change yet */
        t->seen.selected_key = last.selected_key;
        t->seen.sort_column_key = last.sort_column_key;
        t->seen.sort_direction = last.sort_direction;
        return;
    }
    t->chosen.n = 0;
    put(&t->chosen, chosen, n - n % sizeof(uint64_t));
}

void proc_tables_sent(uint32_t page) {
    Table *all = (Table *)tables.p;
    for (size_t i = 0; i < tables.n / sizeof *all; i++)
        if (all[i].sent == PROC_WAITING) all[i].sent = page;
}

void proc_tables_prune(void) {
    Table *all = (Table *)tables.p;
    size_t kept = 0;
    for (size_t i = 0; i < tables.n / sizeof *all; i++) {
        if (!all[i].declared) {
            clear(&all[i]);
            continue;
        }
        all[i].declared = false;
        if (kept != i) all[kept] = all[i];
        kept++;
    }
    tables.n = kept * sizeof *all;
}
