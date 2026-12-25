//go:build cgo

/* The desktop's side of a page: a Viva plugin whose draw makes the calls that the process
 * wrote down, so that Viva lays out, paints and operates the real controls, and which
 * collects what Viva reports about them. */
#include "process_page.h"

#define BOX(op) {op, sizeof(VBox), .local = offsetof(VBox, children), .children = offsetof(VBox, children)}
#define TEXT(op, ...) {op, sizeof(VText), .text = {offsetof(VText, text)}, __VA_ARGS__}
#define CHOICE(op) {op, sizeof(VChoice), sizeof(VChoiceState), .local = offsetof(VChoice, owner), \
    .text = {offsetof(VChoice, label), offsetof(VChoice, placeholder)}, .options = offsetof(VChoice, options), \
    .count = offsetof(VChoice, count), .owner = offsetof(VChoice, owner), .edge = offsetof(VChoiceState, flags), .edges = V_CHOICE_CHANGED}
#define INPUT(op) {op, sizeof(VInput), sizeof(VInputState), .local = offsetof(VInput, on_submit), \
    .text = {offsetof(VInput, label), offsetof(VInput, placeholder), offsetof(VInput, value)}, .owner = offsetof(VInput, owner), \
    .value = offsetof(VInputState, value), .edge = offsetof(VInputState, flags), .edges = V_INPUT_CHANGED | V_INPUT_SUBMITTED}
#define PLAIN(op, type, when) {op, sizeof(type), .kind = when}

static const ProcOp operations[] = {
    BOX(V_OP_COLUMN), BOX(V_OP_ROW), BOX(V_OP_FLOW), BOX(V_OP_STACK),
    PLAIN(V_OP_LAYOUT, VLayout, PROC_ASIDE), PLAIN(V_OP_STYLE, VStyle, PROC_ASIDE),
    PLAIN(V_OP_SPACER, VLeaf, PROC_ELEMENT), PLAIN(V_OP_DIVIDER, VLeaf, PROC_ELEMENT),
    TEXT(V_OP_TEXT), TEXT(V_OP_TOOLTIP, .kind = PROC_ASIDE), TEXT(V_OP_BUTTON, .out = sizeof(uint32_t), .edges = 1),
    {V_OP_KEY, sizeof(VKey), .text = {offsetof(VKey, text)}, .kind = PROC_ASIDE},
    {V_OP_FOCUS, sizeof(VFocus), .local = offsetof(VFocus, on_focus), .owner = offsetof(VFocus, owner), .kind = PROC_ASIDE},
    {V_OP_DRAW, sizeof(VDraw), .local = offsetof(VDraw, paint), .owner = offsetof(VDraw, owner), .kind = PROC_ASIDE},
    {V_OP_PARAGRAPH, sizeof(VParagraph), .text = {offsetof(VParagraph, text)}, .key = offsetof(VParagraph, key)},
    {V_OP_ICON, sizeof(VIcon), .path = offsetof(VIcon, commands), .count = offsetof(VIcon, count)},
    {V_OP_BUTTON_VARIANT, sizeof(VButton), sizeof(uint32_t), .text = {offsetof(VButton, label)}, .edges = 1},
    {V_OP_SCROLL, sizeof(VScroll), sizeof(VScrollState), .local = offsetof(VScroll, children), .children = offsetof(VScroll, children)},
    {V_OP_LIST, sizeof(VList), sizeof(ProcRows), .local = offsetof(VList, row), .children = offsetof(VList, row)},
    {V_OP_POPOVER, sizeof(VPopover), sizeof(uint32_t), .local = offsetof(VPopover, body),
        .text = {offsetof(VPopover, title), offsetof(VPopover, description)}, .children = offsetof(VPopover, body), .edges = V_OVERLAY_DISMISSED,
        .kind = PROC_ASIDE},
    {V_OP_DIALOG, sizeof(VDialog), sizeof(uint32_t), .local = offsetof(VDialog, body),
        .text = {offsetof(VDialog, title), offsetof(VDialog, description)}, .children = offsetof(VDialog, body), .edges = V_OVERLAY_DISMISSED,
        .kind = PROC_ASIDE},
    {V_OP_SHORTCUT, sizeof(VShortcut), sizeof(uint32_t), .text = {offsetof(VShortcut, chord)}, .owner = offsetof(VShortcut, owner),
        .edges = V_SHORTCUT_TRIGGERED, .kind = PROC_ASIDE},
    {V_OP_MARKDOWN, sizeof(VMarkdown), sizeof(VMarkdownState), .text = {offsetof(VMarkdown, source), offsetof(VMarkdown, label)},
        .value = offsetof(VMarkdownState, clicked_link), .key = offsetof(VMarkdown, key), .edge = offsetof(VMarkdownState, flags), .edges = V_MARKDOWN_LINK_CLICKED},
    CHOICE(V_OP_CHECKBOX), CHOICE(V_OP_SWITCH), CHOICE(V_OP_RADIO_GROUP), CHOICE(V_OP_SELECT), CHOICE(V_OP_COMBOBOX),
    INPUT(V_OP_TEXT_FIELD), INPUT(V_OP_TEXT_AREA),

    PLAIN(V_OP_PAINT_RECT, VRect, PROC_PAINTS), PLAIN(V_OP_PAINT_ROUNDED, VRounded, PROC_PAINTS),
    PLAIN(V_OP_PAINT_CLIP, VClip, PROC_PAINTS), PLAIN(V_OP_PAINT_UNCLIP, VClip, PROC_PAINTS),
    {V_OP_PAINT_PATH, sizeof(VPath), .path = offsetof(VPath, commands), .count = offsetof(VPath, count), .kind = PROC_PAINTS},
    {V_OP_PAINT_TEXT, sizeof(VPaintText), .text = {offsetof(VPaintText, text)}, .kind = PROC_PAINTS},

    PLAIN(PROC_FOOTER, VLeaf, PROC_PART), PLAIN(PROC_ROW, uint32_t, PROC_PART),
};
_Static_assert(sizeof(VInput) <= PROC_MAX_ARGS && sizeof(VPopover) <= PROC_MAX_ARGS && sizeof(VPath) <= PROC_MAX_ARGS &&
    sizeof(VInputState) <= PROC_MAX_OUT, "room for the largest structs");

const ProcOp *proc_op(uint32_t op) {
    for (size_t i = 0; i < sizeof operations / sizeof *operations; i++)
        if (operations[i].op == op) return &operations[i];
    return NULL;
}

typedef struct Page {
    struct Page *next;
    VCall call;
    uint64_t owner, generation;
    Buf calls, drawings, orders, held;
    Buf widgets; /* reported by the last declaration */
    Buf painted; /* ProcDrawing: what the process was not told in the drawings; size is 1 once it was */
    Buf events, news;
    VTheme theme;
    int64_t frame; /* the clock of the last paint, */
    int64_t clock; /* and what to add to this computer's to get it */
    bool drawn, other_theme, other;
} Page;

/* The callbacks Viva gets have room for an ID only, so they find the page by its owner.
 * Tests have more than one UI thread. */
static Page *pages;
static atomic_flag lock = ATOMIC_FLAG_INIT;

static void acquire(void) { while (atomic_flag_test_and_set_explicit(&lock, memory_order_acquire)) {} }
static void unlock(void) { atomic_flag_clear_explicit(&lock, memory_order_release); }

static Page *page_of(uint64_t owner) {
    acquire();
    Page *page = pages;
    while (page && page->owner != owner) page = page->next;
    unlock();
    return page;
}

/* The calls come from a process in which anything may have gone wrong. */
typedef struct {
    Page *page; /* NULL only checks the calls */
    const uint8_t *p;
    size_t n;
    uint32_t depth;
    bool paint;
} Walk;

static bool take(Walk *w, void *to, size_t n) {
    if (w->n < n) return false;
    memcpy(to, w->p, n);
    w->p += n;
    w->n -= n;
    return true;
}

static bool take_node(Walk *w, ProcNode *node, Walk *inner) {
    if (!take(w, node, sizeof *node) || node->size > w->n) return false;
    *inner = (Walk){w->page, w->p, node->size, w->depth + 1, w->paint};
    w->p += node->size;
    w->n -= node->size;
    return true;
}

static bool take_text(Walk *w, uint32_t limit, VStr *text, void *at) {
    uint32_t len;
    const VStr *value = NULL;
    if (!take(w, &len, sizeof len)) return false;
    if (len != PROC_NO_TEXT) {
        if (len > limit || len > w->n) return false;
        *text = (VStr){(const char *)w->p, len, 0};
        value = text;
        w->p += len;
        w->n -= len;
    }
    memcpy(at, &value, sizeof value);
    return true;
}

static bool held(const Page *page, uint64_t id) {
    const uint64_t *ids = (const uint64_t *)page->held.p;
    for (size_t i = 0; i < page->held.n / sizeof id; i++)
        if (ids[i] == id) return true;
    return false;
}

/* The library has not seen yet what the user did with this widget, so what it said
 * about its value before must not undo that. */
static void hold(uint32_t op, void *args) {
    if (op == V_OP_POPOVER) ((VPopover *)args)->open = 0;
    else if (op == V_OP_DIALOG) ((VDialog *)args)->open = 0;
    else if (proc_is_input(op)) ((VInput *)args)->value = NULL;
    else if (proc_is_choice(op)) ((VChoice *)args)->flags &= ~V_CHOICE_SET_VALUE;
}

/* Asks for another declaration, before which the process hears what is new. */
static void other(Page *page) {
    const VRedraw again = {sizeof again, 0, page->owner, page->generation};
    page->other = true;
    (void)page->call(0, V_OP_REDRAW, &again, NULL);
}

static void on_edit(uint64_t owner, uint64_t generation, const VEditEvent *event, void *user) {
    Page *page = page_of(owner);
    if (!page || generation != page->generation || event->value.len > PROC_MAX_TEXT) return;
    const ProcNode node = {V_OP_TEXT_FIELD, sizeof event->action + event->value.len, (uintptr_t)user};
    put(&page->events, &node, sizeof node);
    put32(&page->events, event->action);
    put(&page->events, event->value.data, event->value.len);
    other(page);
}

static int32_t declare(uint64_t ctx, void *user);

static void saw(Page *page, uint64_t id, const VPaintInfo *info, const ProcDrawing *known) {
    const ProcDrawing d = {id, info->width, info->height, info->opacity, info->state, info->flags, 0, 0};
    if (known && !memcmp(&known->width, &d.width, offsetof(ProcDrawing, size) - offsetof(ProcDrawing, width))) return;
    ProcDrawing *all = (ProcDrawing *)page->painted.p;
    size_t n = page->painted.n / sizeof d, i = 0;
    while (i < n && all[i].id != id) i++;
    if (i == n) put(&page->painted, &d, sizeof d);
    else if (!memcmp(&all[i], &d, offsetof(ProcDrawing, size))) return;
    else all[i] = d;
    other(page);
}

/* Tells the process that it is time to paint again, once, or asks for the frame at which it is. */
static void again(Page *page, uint64_t ctx, int64_t now, const ProcDrawing *d, uint8_t *at) {
    const int64_t never = PROC_NEVER;
    if (d->due == never) return;
    if (d->due > now) {
        const VFrameIn in = {sizeof in, 0, now < 0 ? d->due : d->due - now};
        (void)page->call(ctx, V_OP_REQUEST_FRAME_IN, &in, NULL);
        return;
    }
    memcpy(at + offsetof(ProcDrawing, due), &never, sizeof never);
    other(page);
}

/* Paints what the library drew in its process, for a size the element may not have any
 * more. Then the next frame has the right one. */
static int32_t on_paint(uint64_t ctx, uint64_t owner, uint64_t generation, const VPaintInfo *info, void *user) {
    Page *page = page_of(owner);
    if (!page || generation != page->generation) return V_STALE;
    if (page->frame != info->now) {
        const VLeaf args = {sizeof args, 0};
        VTheme theme = {.size = sizeof theme};
        page->frame = info->now;
        page->clock = info->now - proc_clock();
        if (page->call(ctx, V_OP_THEME, &args, &theme) == V_OK && memcmp(&theme, &page->theme, sizeof theme)) {
            page->theme = theme;
            page->other_theme = true;
            other(page);
        }
    }
    uint64_t id = (uintptr_t)user;
    Walk all = {page, page->drawings.p, page->drawings.n, 0, true};
    ProcDrawing d;
    while (take(&all, &d, sizeof d)) {
        if (d.id == id) {
            all.n = d.size;
            saw(page, id, info, &d);
            again(page, ctx, info->now, &d, (uint8_t *)all.p - sizeof d);
            return declare(ctx, &all);
        }
        all.p += d.size;
        all.n -= d.size;
    }
    saw(page, id, info, NULL);
    return V_OK;
}

typedef struct { Walk rows; ProcRows asked; } Rows;

/* A row the process did not know Viva would ask for is empty until the next page. */
static int32_t on_row(uint64_t ctx, void *user, uint32_t row, uint32_t key) {
    Rows *list = user;
    ProcRows *asked = &list->asked;
    if (asked->first == asked->last) *asked = (ProcRows){row, row + 1};
    if (row < asked->first) asked->first = row;
    if (row >= asked->last) asked->last = row + 1;
    Walk rows = list->rows, inner;
    ProcNode node;
    uint32_t at;
    while (take_node(&rows, &node, &inner) && take(&inner, &at, sizeof at))
        if (at == row) return declare(ctx, &inner);
    return V_OK;
}

static bool rows_valid(uint64_t ctx, Walk rows) {
    ProcNode node;
    Walk inner;
    uint32_t row;
    while (rows.n)
        if (!take_node(&rows, &node, &inner) || node.op != PROC_ROW || !take(&inner, &row, sizeof row) || declare(ctx, &inner) != V_OK) return false;
    return true;
}

/* The footer of a dialog, taken from before its body. */
static bool take_footer(Walk *body, Walk *footer) {
    Walk rest = *body;
    ProcNode node;
    VLeaf none;
    footer->n = 0;
    if (!rest.n) return true;
    if (!take_node(&rest, &node, footer)) return false;
    if (node.op != PROC_FOOTER) {
        footer->n = 0;
        return true;
    }
    *body = rest;
    return take(footer, &none, sizeof none);
}

/* Does what the library asked for once with this element. */
static void obey(Page *page, uint64_t ctx, const ProcNode *node, void *args) {
    Walk orders = {page, page->orders.p, page->orders.n}, inner;
    ProcNode order;
    while (take_node(&orders, &order, &inner)) {
        if (order.id != node->id) continue;
        if (order.op == V_OP_FOCUS) {
            const VFocus focus = {.size = sizeof focus, .mask = V_FOCUS_REQUEST, .owner = page->owner, .generation = page->generation};
            (void)page->call(ctx, V_OP_FOCUS, &focus, NULL);
        } else if (order.op == V_OP_SCROLL && node->op == V_OP_SCROLL) {
            VScroll *scroll = args;
            uint32_t flags = 0;
            (void)(take(&inner, &flags, sizeof flags) && take(&inner, &scroll->offset, 2 * sizeof(float)));
            scroll->flags |= flags & (V_SCROLL_SET_OFFSET | V_SCROLL_SET_OFFSET_X);
        } else if (order.op == V_OP_TEXT_FIELD && proc_is_input(node->op)) {
            VInput *input = args;
            if (take(&inner, &input->selection_start, 2 * sizeof(uint32_t))) input->flags |= V_INPUT_SET_SELECTION;
        }
    }
}

static void report(Page *page, const ProcOp *o, uint64_t id, int32_t status, uint8_t *out) {
    ProcWidget w = {.id = id, .size = o->out, .status = status};
    VStr text = {0};
    if (o->value) {
        VStr *value = (VStr *)(out + o->value);
        text = *value;
        *value = (VStr){0};
    }
    w.text = text.len;
    uint32_t *edge = (uint32_t *)(out + o->edge);
    w.edges = *edge & o->edges;
    *edge &= ~o->edges;
    put(&page->widgets, &w, sizeof w);
    put(&page->widgets, out, o->out);
    put(&page->widgets, text.data, text.len);
}

/* Fills in what means something in this process only. */
static void localize(Page *page, const ProcOp *o, const ProcNode *node, uint8_t *args, const uint8_t *marks) {
    if (o->owner) memcpy(args + o->owner, &page->owner, 2 * sizeof(uint64_t));
    void *id = (void *)(uintptr_t)node->id;
    if (node->op == V_OP_DRAW) {
        ((VDraw *)args)->paint = on_paint;
        ((VDraw *)args)->user = id;
    } else if (proc_is_input(node->op)) {
        const VInput *asked = (const VInput *)marks;
        VInput *input = (VInput *)args;
        const VOnEdit edit = on_edit;
        if (asked->on_submit) memcpy(&input->on_submit, &edit, sizeof edit), input->submit_user = id;
        if (asked->on_cancel) memcpy(&input->on_cancel, &edit, sizeof edit), input->cancel_user = id;
    }
    if (held(page, node->id)) hold(node->op, args);
}

/* Also the children callback of every call it makes. */
static int32_t declare(uint64_t ctx, void *user) {
    Walk w = *(const Walk *)user;
    if (w.depth > PROC_MAX_DEPTH) return V_LIMIT;
    while (w.n) {
        ProcNode node;
        Walk inner, footer = {0};
        if (!take_node(&w, &node, &inner)) return V_INVALID;
        const ProcOp *o = proc_op(node.op);
        _Alignas(8) uint8_t args[PROC_MAX_ARGS], marks[PROC_MAX_ARGS], out[PROC_MAX_OUT] = {0};
        if (!o || o->kind == PROC_PART || (o->kind == PROC_PAINTS) != w.paint || !take(&inner, args, o->args)) return V_INVALID;
        *(uint32_t *)args = o->args;
        memcpy(marks, args, o->args);
        if (o->local) memset(args + o->local, 0, o->args - o->local);
        VStr text[3];
        for (int i = 0; i < 3 && o->text[i]; i++)
            if (!take_text(&inner, proc_text_limit(node.op), &text[i], args + o->text[i])) return V_INVALID;
        uint32_t count = o->count ? *(uint32_t *)(args + o->count) : 0;
        if (count > (o->path ? V_PATH_MAX_COMMANDS : PROC_MAX_OPTIONS)) return V_INVALID;
        VStr options[(o->options ? count : 0) + 1];
        VPathCommand values[(o->path ? count : 0) + 1];
        const void *list = NULL, *each;
        if (o->path) {
            if (!take(&inner, values, count * sizeof *values)) return V_INVALID;
            if (count) list = values;
            memcpy(args + o->path, &list, sizeof list);
        } else if (o->options) {
            for (uint32_t i = 0; i < count; i++)
                if (!take_text(&inner, PROC_MAX_TEXT, &options[i], &each) || !each) return V_INVALID;
            if (count) list = options;
            memcpy(args + o->options, &list, sizeof list);
        }
        if (inner.n && !o->children) return V_INVALID;
        if (node.op == V_OP_DIALOG && !take_footer(&inner, &footer)) return V_INVALID;
        if (!w.page) {
            if (node.op == V_OP_LIST ? !rows_valid(ctx, inner) : declare(ctx, &inner) != V_OK || declare(ctx, &footer) != V_OK) return V_INVALID;
            continue;
        }
        Rows rows = {inner};
        if (node.op == V_OP_LIST) {
            ((VList *)args)->row = on_row;
            ((VList *)args)->user = &rows;
        } else if (inner.n) {
            const struct { VChildren children; void *user; } body = {declare, &inner};
            memcpy(args + o->children, &body, sizeof body);
        }
        if (footer.n) {
            ((VDialog *)args)->footer = declare;
            ((VDialog *)args)->footer_user = &footer;
        }
        localize(w.page, o, &node, args, marks);
        if (w.page->orders.n && !w.paint) obey(w.page, ctx, &node, args);
        if (o->value || o->edge || node.op == V_OP_SCROLL) *(uint32_t *)out = o->out;
        int32_t rc = w.page->call(ctx, node.op, args, o->out ? out : NULL);
        if (node.op == V_OP_LIST) memcpy(out, &rows.asked, sizeof rows.asked);
        /* Another page has the shortcut, which is for the library to know and no error of this page. */
        bool taken = node.op == V_OP_SHORTCUT && rc == V_LIMIT;
        if (rc != V_OK && !taken) return rc;
        if (o->out) report(w.page, o, node.id, rc, out);
    }
    return V_OK;
}

static bool orders_valid(Walk orders) {
    ProcNode node;
    Walk inner;
    while (orders.n) {
        if (!take_node(&orders, &node, &inner)) return false;
        size_t want = node.op == V_OP_SCROLL ? 12 : node.op == V_OP_TEXT_FIELD ? 8 : 0;
        if (node.op == V_OP_CLIPBOARD_SET ? node.size > PROC_MAX_TEXT : node.size != want || (!want && node.op != V_OP_FOCUS)) return false;
    }
    return true;
}

bool proc_page_valid(const uint8_t *orders, size_t on, const uint8_t *calls, size_t cn, const uint8_t *drawings, size_t dn) {
    Walk page = {.p = calls, .n = cn}, all = {.p = drawings, .n = dn, .paint = true};
    if (cn > PROC_MAX_PAGE || dn > PROC_MAX_PAGE || !orders_valid((Walk){.p = orders, .n = on}) || declare(0, &page) != V_OK) return false;
    ProcDrawing d;
    while (all.n) {
        if (!take(&all, &d, sizeof d) || d.size > all.n) return false;
        Walk one = {.p = all.p, .n = d.size, .paint = true};
        if (declare(0, &one) != V_OK) return false;
        all.p += d.size;
        all.n -= d.size;
    }
    return true;
}

static int32_t draw_page(uint64_t ctx, void *instance) {
    Page *page = instance;
    Walk all = {page, page->calls.p, page->calls.n}, orders = {page, page->orders.p, page->orders.n}, inner;
    page->widgets.n = 0;
    page->drawn = true;
    page->frame = -1;
    ProcNode order;
    while (take_node(&orders, &order, &inner)) {
        if (order.op != V_OP_CLIPBOARD_SET) continue;
        const VStr text = {(const char *)inner.p, (uint32_t)inner.n, 0};
        const VKey copy = {sizeof copy, 0, &text};
        (void)page->call(ctx, V_OP_CLIPBOARD_SET, &copy, NULL);
    }
    int32_t rc = declare(ctx, &all);
    page->orders.n = 0;
    return rc;
}

static int32_t stop_page(void *instance) { return V_OK; }

static int32_t destroy_page(void *instance) {
    Page *page = instance, **at = &pages;
    acquire();
    while (*at && *at != page) at = &(*at)->next;
    if (*at) *at = page->next;
    unlock();
    Buf *all[] = {&page->calls, &page->drawings, &page->orders, &page->held, &page->widgets, &page->painted, &page->events, &page->news};
    for (size_t i = 0; i < sizeof all / sizeof *all; i++) release(all[i]);
    free(page);
    return V_OK;
}

int32_t proc_page_open(VCall call, uint64_t abi, uint64_t owner, uint64_t generation, const VPlugin **out, void **instance) {
    static const VPlugin plugin = {V_MAJOR, V_MINOR, sizeof plugin, V_BUILD, 0, draw_page, stop_page, destroy_page};
    Page *page = calloc(1, sizeof *page);
    if (!page) return V_LIMIT;
    page->call = call;
    page->owner = owner;
    page->generation = generation;
    page->frame = -1;
    acquire();
    page->next = pages;
    pages = page;
    unlock();
    *out = &plugin;
    *instance = page;
    return V_OK;
}

static void set(Buf *b, const void *data, size_t n) {
    b->n = 0;
    trim(b);
    put(b, data, n);
}

void proc_page_set(uintptr_t page, const uint8_t *calls, size_t n) { set(&((Page *)page)->calls, calls, n); }
void proc_page_order(uintptr_t page, const uint8_t *orders, size_t n) { put(&((Page *)page)->orders, orders, n); }
void proc_page_hold(uintptr_t page, const uint64_t *widgets, size_t n) { set(&((Page *)page)->held, widgets, n * sizeof *widgets); }

void proc_page_paint(uintptr_t instance, const uint8_t *drawings, size_t n) {
    Page *page = (Page *)instance;
    set(&page->drawings, drawings, n);
    ProcDrawing *all = (ProcDrawing *)page->painted.p;
    size_t kept = 0;
    for (size_t i = 0; i < page->painted.n / sizeof *all; i++)
        if (!all[i].size) all[kept++] = all[i];
    page->painted.n = kept * sizeof *all;
}

void proc_page_renew(uintptr_t instance) {
    Page *page = (Page *)instance;
    page->painted.n = page->events.n = page->orders.n = 0;
    page->theme = (VTheme){0};
    page->other = page->other_theme = false;
}

const uint8_t *proc_page_widgets(uintptr_t instance, size_t *n) {
    Page *page = (Page *)instance;
    if (!page->drawn) return NULL;
    page->drawn = false;
    *n = page->widgets.n;
    return page->widgets.n ? page->widgets.p : (const uint8_t *)"";
}

const uint8_t *proc_page_news(uintptr_t instance, uint32_t sizes[4], size_t *n) {
    Page *page = (Page *)instance;
    if (!page->other) return NULL;
    page->news.n = 0;
    put(&page->news, &page->clock, sizeof page->clock);
    sizes[0] = (uint32_t)page->news.n;
    if (page->other_theme) put(&page->news, &page->theme, sizeof page->theme);
    sizes[1] = (uint32_t)page->news.n - sizes[0];
    ProcDrawing *all = (ProcDrawing *)page->painted.p;
    for (size_t i = 0; i < page->painted.n / sizeof *all; i++) {
        if (!all[i].size) put(&page->news, &all[i], sizeof *all);
        all[i].size = 1;
    }
    sizes[2] = (uint32_t)page->news.n - sizes[0] - sizes[1];
    sizes[3] = (uint32_t)page->events.n;
    put(&page->news, page->events.p, page->events.n);
    page->events.n = 0;
    page->other = page->other_theme = false;
    *n = page->news.n;
    return page->news.p;
}
