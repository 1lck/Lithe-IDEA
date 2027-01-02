//go:build cgo

/* The desktop's side of a page: a Viva plugin whose draw makes the calls that the process
 * wrote down, so that Viva lays out, paints and operates the real controls, and which
 * collects what Viva reports about them. */
#include "process_replay.h"

#define BOX(op) {op, sizeof(VBox), .local = offsetof(VBox, children), .children = offsetof(VBox, children)}
#define TEXT(op, ...) {op, sizeof(VText), .text = {offsetof(VText, text)}, __VA_ARGS__}
#define CHOICE(op) {op, sizeof(VChoice), sizeof(VChoiceState), .local = offsetof(VChoice, owner), \
    .text = {offsetof(VChoice, label), offsetof(VChoice, placeholder)}, .options = offsetof(VChoice, options), \
    .count = offsetof(VChoice, count), .owner = offsetof(VChoice, owner), .edge = offsetof(VChoiceState, flags), .edges = V_CHOICE_CHANGED}
#define INPUT(op) {op, sizeof(VInput), sizeof(VInputState), .local = offsetof(VInput, on_submit), \
    .text = {offsetof(VInput, label), offsetof(VInput, placeholder), offsetof(VInput, value)}, .owner = offsetof(VInput, owner), \
    .calls = {offsetof(VInput, on_submit), offsetof(VInput, on_cancel)}, .users = {offsetof(VInput, submit_user), offsetof(VInput, cancel_user)}, \
    .value = offsetof(VInputState, value), .edge = offsetof(VInputState, flags), .edges = V_INPUT_CHANGED | V_INPUT_SUBMITTED}
#define PLAIN(op, type, when) {op, sizeof(type), .kind = when}

static const ProcOp operations[] = {
    BOX(V_OP_COLUMN), BOX(V_OP_ROW), BOX(V_OP_FLOW), BOX(V_OP_STACK),
    PLAIN(V_OP_LAYOUT, VLayout, PROC_ASIDE), PLAIN(V_OP_STYLE, VStyle, PROC_ASIDE),
    PLAIN(V_OP_SPACER, VLeaf, PROC_ELEMENT), PLAIN(V_OP_DIVIDER, VLeaf, PROC_ELEMENT), PLAIN(V_OP_SLOT, VLeaf, PROC_ELEMENT),
    TEXT(V_OP_TEXT), TEXT(V_OP_TOOLTIP, .kind = PROC_ASIDE), TEXT(V_OP_BUTTON, .out = sizeof(uint32_t), .edges = 1),
    {V_OP_KEY, sizeof(VKey), .text = {offsetof(VKey, text)}, .kind = PROC_ASIDE},
    {V_OP_FOCUS, sizeof(VFocus), .local = offsetof(VFocus, on_focus), .owner = offsetof(VFocus, owner), .calls = {offsetof(VFocus, on_focus)},
        .users = {offsetof(VFocus, user)}, .kind = PROC_ASIDE},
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
    {V_OP_IMAGE, sizeof(VImageRelease), .handle = offsetof(VImageRelease, handle)},
    {V_OP_MENU, sizeof(VMenu), sizeof(uint32_t), .local = offsetof(VMenu, items), .children = offsetof(VMenu, items), .edges = V_OVERLAY_DISMISSED,
        .kind = PROC_ASIDE},
    {V_OP_CONTEXT_MENU, sizeof(VContextMenu), sizeof(uint32_t), .local = offsetof(VContextMenu, items), .children = offsetof(VContextMenu, items),
        .kind = PROC_ASIDE},
    {V_OP_MENU_ROW, sizeof(VMenuRow), sizeof(uint32_t), .local = offsetof(VMenuRow, submenu), .text = {offsetof(VMenuRow, label)},
        .children = offsetof(VMenuRow, submenu), .edges = 1, .kind = PROC_ASIDE},
    {V_OP_CONTROL, sizeof(VControl), sizeof(uint32_t), .local = offsetof(VControl, on_key), .text = {offsetof(VControl, label)}, .owner = offsetof(VControl, owner),
        .calls = {offsetof(VControl, on_key), offsetof(VControl, on_pointer), offsetof(VControl, on_scroll)},
        .users = {offsetof(VControl, key_user), offsetof(VControl, pointer_user), offsetof(VControl, scroll_user)}},
    {V_OP_ANIMATE, sizeof(VAnimate), .local = offsetof(VAnimate, callback), .calls = {offsetof(VAnimate, callback)}, .users = {offsetof(VAnimate, user)},
        .kind = PROC_ASIDE},
    {V_OP_DRAG_SOURCE, sizeof(VDragSource), .text = {offsetof(VDragSource, data)}, .owner = offsetof(VDragSource, owner), .kind = PROC_ASIDE},
    {V_OP_DROP_TARGET, sizeof(VDropTarget), .local = offsetof(VDropTarget, on_accept), .owner = offsetof(VDropTarget, owner),
        .calls = {offsetof(VDropTarget, on_accept), offsetof(VDropTarget, on_drop)}, .users = {offsetof(VDropTarget, user), offsetof(VDropTarget, user)},
        .kind = PROC_ASIDE},
    {V_OP_TREE_DECLARE, sizeof(VTreeDeclare), sizeof(VTreeState), .handle = offsetof(VTreeDeclare, handle), .edge = offsetof(VTreeState, flags),
        .edges = V_TREE_TOGGLED | V_TREE_CHOSEN},
    PLAIN(V_OP_TABLE_BEGIN, VTable, PROC_ELEMENT),
    {V_OP_TABLE_COLUMN, sizeof(VTableColumn), .text = {offsetof(VTableColumn, title)}, .kind = PROC_ASIDE},
    {V_OP_TABLE_ROW, sizeof(VTableRow), .options = offsetof(VTableRow, cells), .count = offsetof(VTableRow, count), .kind = PROC_ASIDE},
    {V_OP_TABLE_END, sizeof(VLeaf), sizeof(VTableOut), .edge = offsetof(VTableOut, flags),
        .edges = V_TABLE_CHANGED | V_TABLE_CLICKED_ROW | V_TABLE_CLICKED_HEADER | V_TABLE_CLICKED_FILTER | V_TABLE_SORT_CHANGED, .kind = PROC_ASIDE},
    CHOICE(V_OP_CHECKBOX), CHOICE(V_OP_SWITCH), CHOICE(V_OP_RADIO_GROUP), CHOICE(V_OP_SELECT), CHOICE(V_OP_COMBOBOX),
    INPUT(V_OP_TEXT_FIELD), INPUT(V_OP_TEXT_AREA),

    PLAIN(V_OP_PAINT_RECT, VRect, PROC_PAINTS), PLAIN(V_OP_PAINT_ROUNDED, VRounded, PROC_PAINTS),
    PLAIN(V_OP_PAINT_CLIP, VClip, PROC_PAINTS), PLAIN(V_OP_PAINT_UNCLIP, VClip, PROC_PAINTS),
    {V_OP_PAINT_PATH, sizeof(VPath), .path = offsetof(VPath, commands), .count = offsetof(VPath, count), .kind = PROC_PAINTS},
    {V_OP_PAINT_TEXT, sizeof(VPaintText), .text = {offsetof(VPaintText, text)}, .kind = PROC_PAINTS},
    {V_OP_PAINT_IMAGE, sizeof(VImage), .handle = offsetof(VImage, handle), .kind = PROC_PAINTS},

    PLAIN(PROC_FOOTER, VLeaf, PROC_PART), PLAIN(PROC_ROW, uint32_t, PROC_PART),
};
_Static_assert(sizeof(VInput) <= PROC_MAX_ARGS && sizeof(VPopover) <= PROC_MAX_ARGS && sizeof(VPath) <= PROC_MAX_ARGS &&
    sizeof(VControl) <= PROC_MAX_ARGS && sizeof(VInputState) <= PROC_MAX_OUT && sizeof(VTableOut) <= PROC_MAX_OUT, "room for the largest structs");

const ProcOp *proc_op(uint32_t op) {
    for (size_t i = 0; i < sizeof operations / sizeof *operations; i++)
        if (operations[i].op == op) return &operations[i];
    return NULL;
}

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
    else if (op == V_OP_MENU) ((VMenu *)args)->open = 0;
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

/* Files what happened to an element, for its process to hear before the next declaration. */
static Page *file(uint64_t owner, uint64_t generation, uint32_t op, void *user, const void *head, size_t hn, const VStr *a, const VStr *b) {
    Page *page = page_of(owner);
    size_t an = a ? a->len : 0, bn = b ? b->len : 0;
    if (!page || generation != page->generation || an > PROC_MAX_TEXT || bn > PROC_MAX_TEXT) return NULL;
    const ProcNode node = {op, (uint32_t)(hn + an + bn), (uintptr_t)user};
    put(&page->events, &node, sizeof node);
    put(&page->events, head, hn);
    if (a) put(&page->events, a->data, an);
    if (b) put(&page->events, b->data, bn);
    other(page);
    return page;
}

static void on_edit(uint64_t owner, uint64_t generation, const VEditEvent *event, void *user) {
    Page *page = file(owner, generation, V_OP_TEXT_FIELD, user, &event->action, sizeof event->action, &event->value, NULL);
    if (page && event->action == V_EDIT_SUBMIT) page->submitted = true;
}

static void on_focus(uint64_t owner, uint64_t generation, const VFocusEvent *event, void *user) {
    (void)file(owner, generation, V_OP_FOCUS, user, &event->focused, sizeof event->focused, NULL, NULL);
}

static void on_animate(uint64_t owner, uint64_t generation, uint64_t elapsed, uint64_t duration, void *user) {
    const uint64_t times[] = {elapsed, duration};
    (void)file(owner, generation, V_OP_ANIMATE, user, times, sizeof times, NULL, NULL);
}

/* Viva goes on with some events only if the library does nothing with them, so it waits for
 * the process a moment. One that takes longer than that is taken to handle them, as they
 * reach it nevertheless. */
static int32_t ask(const Page *page, int32_t otherwise) {
    int32_t rc = page && page->asks ? litheProcessPageAsk(page->asks) : -1;
    return rc < 0 ? otherwise : rc;
}

static int32_t on_key(uint64_t owner, uint64_t generation, const VKeyEvent *event, void *user) {
    struct { uint32_t kind; VKeyEvent event; } head = {PROC_ON_KEY, *event};
    head.event.text.data = head.event.typed.data = NULL;
    return ask(file(owner, generation, V_OP_CONTROL, user, &head, sizeof head, &event->text, &event->typed), 1);
}

static int32_t on_pointer(uint64_t owner, uint64_t generation, const VPointerEvent *event, void *user) {
    const struct { uint32_t kind; VPointerEvent event; } head = {PROC_ON_POINTER, *event};
    return ask(file(owner, generation, V_OP_CONTROL, user, &head, sizeof head, NULL, NULL), 1);
}

static int32_t on_scroll(uint64_t owner, uint64_t generation, const VScrollEvent *event, void *user) {
    const struct { uint32_t kind; VScrollEvent event; } head = {PROC_ON_SCROLL, *event};
    return ask(file(owner, generation, V_OP_CONTROL, user, &head, sizeof head, NULL, NULL), 1);
}

static Page *dragged(uint64_t owner, uint64_t generation, const VDragEvent *event, void *user, uint32_t dropped) {
    const uint32_t head[] = {dropped, event->source};
    return file(owner, generation, V_OP_DROP_TARGET, user, head, sizeof head, &event->data, NULL);
}

static int32_t on_accept(uint64_t owner, uint64_t generation, const VDragEvent *event, void *user) {
    return ask(dragged(owner, generation, event, user, 0), 0);
}

static void on_drop(uint64_t owner, uint64_t generation, const VDragEvent *event, void *user) { (void)dragged(owner, generation, event, user, 1); }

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

typedef struct { Walk rows; bool asked; } Items;

/* The rows of a menu. The library declares those of some menus only once Viva asks. */
static int32_t on_items(uint64_t ctx, void *user) {
    Items *items = user;
    items->asked = true;
    return declare(ctx, &items->rows);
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
    if (!node->id) return;
    Walk orders = {page, page->orders.p, page->orders.n}, inner;
    ProcNode order;
    while (take_node(&orders, &order, &inner)) {
        if (order.id != node->id) continue;
        if (order.op == V_OP_FOCUS && node->op == V_OP_FOCUS) {
            ((VFocus *)args)->mask |= V_FOCUS_REQUEST;
        } else if (order.op == V_OP_FOCUS) {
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

/* Scrolls the area that was just declared to something in it. */
static void reveal(Page *page, uint64_t ctx, const ProcNode *node, const VScroll *scroll) {
    Walk orders = {page, page->orders.p, page->orders.n}, inner;
    ProcNode order;
    while (take_node(&orders, &order, &inner)) {
        if (order.id != node->id || order.op != V_OP_SCROLL_TO_KEY) continue;
        const VStr target = {(const char *)inner.p, (uint32_t)inner.n, 0};
        const VScrollToKey args = {.size = sizeof args, .key = scroll->key, .target = &target};
        uint32_t accepted = 0;
        (void)page->call(ctx, order.op, &args, &accepted);
    }
}

/* Remembers the keys of the rows of a table, whose out struct only counts the chosen ones. */
static void note_table(Page *page, uint32_t op, const void *args) {
    if (op == V_OP_TABLE_BEGIN) {
        memcpy(&page->table, args, sizeof page->table);
        page->rows.n = 0;
    } else if (op == V_OP_TABLE_ROW) {
        put(&page->rows, &((const VTableRow *)args)->key, sizeof(uint64_t));
    }
}

/* Leaves the keys of the chosen rows in place of all. */
static VStr chosen_rows(Page *page, uint64_t ctx, const VTableOut *out) {
    uint64_t *keys = (uint64_t *)page->rows.p;
    uint32_t n = 0, chosen;
    if (page->table.flags & (V_TABLE_MULTI_SELECT | V_TABLE_CHECKBOXES)) {
        for (uint32_t i = 0; i < page->rows.n / sizeof *keys && n < out->selected_count; i++) {
            const VTableAct args = {.size = sizeof args, .key = page->table.key, .index = (int32_t)i};
            chosen = 0;
            if (page->call(ctx, V_OP_TABLE_CHOSEN, &args, &chosen) == V_OK && chosen) keys[n++] = keys[i];
        }
    }
    return (VStr){(const char *)keys, n * (uint32_t)sizeof *keys, 0};
}

static void report(Page *page, const ProcOp *o, uint64_t id, int32_t status, uint8_t *out, VStr text) {
    ProcWidget w = {.id = id, .size = o->out, .status = status};
    if (o->value) {
        VStr *value = (VStr *)(out + o->value);
        text = *value;
        *value = (VStr){0};
    }
    w.text = text.len;
    uint32_t *edge = (uint32_t *)(out + o->edge);
    w.edges = *edge & o->edges;
    if (w.edges && (proc_is_input(o->op) || proc_is_choice(o->op))) page->edited = true;
    *edge &= ~o->edges;
    put(&page->widgets, &w, sizeof w);
    put(&page->widgets, out, o->out);
    put(&page->widgets, text.data, text.len);
}

static void *callback_of(uint32_t op, int i) {
    switch (op) {
    case V_OP_FOCUS: return (void *)on_focus;
    case V_OP_ANIMATE: return (void *)on_animate;
    case V_OP_DROP_TARGET: return i ? (void *)on_drop : (void *)on_accept;
    case V_OP_CONTROL: return i == PROC_ON_KEY ? (void *)on_key : i == PROC_ON_POINTER ? (void *)on_pointer : (void *)on_scroll;
    }
    return (void *)on_edit;
}

/* Fills in what means something in this process only. */
static void localize(Page *page, const ProcOp *o, const ProcNode *node, uint8_t *args, const uint8_t *marks) {
    if (o->owner) memcpy(args + o->owner, &page->owner, 2 * sizeof(uint64_t));
    void *id = (void *)(uintptr_t)node->id;
    if (node->op == V_OP_DRAW) {
        ((VDraw *)args)->paint = on_paint;
        ((VDraw *)args)->user = id;
    }
    for (int i = 0; i < 3 && o->calls[i]; i++) {
        void *asked, *callback = callback_of(node->op, i);
        memcpy(&asked, marks + o->calls[i], sizeof asked);
        if (!asked) continue;
        memcpy(args + o->calls[i], &callback, sizeof callback);
        memcpy(args + o->users[i], &id, sizeof id);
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
        Items items = {inner};
        bool menu = node.op == V_OP_MENU || node.op == V_OP_CONTEXT_MENU || (node.op == V_OP_MENU_ROW && ((VMenuRow *)marks)->submenu);
        if (node.op == V_OP_LIST) {
            ((VList *)args)->row = on_row;
            ((VList *)args)->user = &rows;
        } else if (menu) {
            const struct { VChildren children; void *user; } body = {on_items, &items};
            memcpy(args + o->children, &body, sizeof body);
        } else if (inner.n) {
            const struct { VChildren children; void *user; } body = {declare, &inner};
            memcpy(args + o->children, &body, sizeof body);
        }
        if (footer.n) {
            ((VDialog *)args)->footer = declare;
            ((VDialog *)args)->footer_user = &footer;
        }
        localize(w.page, o, &node, args, marks);
        if (o->handle) {
            uint64_t *number = (uint64_t *)(args + o->handle);
            *number = proc_handle(w.page, *number, node.op == V_OP_TREE_DECLARE);
            if (!*number) { /* Viva could not read the image, and leaves its place empty */
                const VLeaf none = {sizeof none, 0};
                int32_t rc = w.paint ? V_OK : w.page->call(ctx, V_OP_SLOT, &none, NULL);
                if (rc != V_OK) return rc;
                continue;
            }
        }
        if (w.page->orders.n && !w.paint) obey(w.page, ctx, &node, args);
        if (o->value || o->edge || node.op == V_OP_SCROLL) *(uint32_t *)out = o->out;
        int32_t rc = w.page->call(ctx, node.op, args, o->out && node.op != V_OP_CONTEXT_MENU ? out : NULL);
        if (node.op == V_OP_LIST) memcpy(out, &rows.asked, sizeof rows.asked);
        if (menu && node.op != V_OP_MENU && items.asked) *(uint32_t *)out |= PROC_MENU_OPENED;
        /* Another page has the shortcut, which is for the library to know and no error of this page. */
        bool taken = node.op == V_OP_SHORTCUT && rc == V_LIMIT;
        if (rc != V_OK && !taken && !proc_may_fail(node.op)) return rc;
        note_table(w.page, node.op, args);
        if (node.op == V_OP_SCROLL && w.page->orders.n) reveal(w.page, ctx, &node, (const VScroll *)args);
        if (o->out) report(w.page, o, node.id, rc, out, node.op == V_OP_TABLE_END ? chosen_rows(w.page, ctx, (const VTableOut *)out) : (VStr){0});
    }
    return V_OK;
}

bool proc_page_valid(const uint8_t *orders, size_t on, const uint8_t *calls, size_t cn, const uint8_t *drawings, size_t dn) {
    Walk page = {.p = calls, .n = cn}, all = {.p = drawings, .n = dn, .paint = true};
    if (cn > PROC_MAX_PAGE || dn > PROC_MAX_PAGE || !proc_orders_valid(orders, on) || declare(0, &page) != V_OK) return false;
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
    Walk all = {page, page->calls.p, page->calls.n};
    page->widgets.n = 0;
    page->edited = false;
    page->drawn = true;
    page->frame = -1;
    proc_orders_begin(page, ctx);
    int32_t rc = declare(ctx, &all);
    proc_orders_end(page, ctx);
    return rc;
}

static int32_t stop_page(void *instance) { return V_OK; }

static int32_t destroy_page(void *instance) {
    Page *page = instance, **at = &pages;
    acquire();
    while (*at && *at != page) at = &(*at)->next;
    if (*at) *at = page->next;
    unlock();
    proc_orders_free(page);
    Buf *all[] = {&page->calls, &page->drawings, &page->orders, &page->held, &page->widgets, &page->painted, &page->events, &page->news,
        &page->images, &page->handles, &page->rows};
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

void proc_page_set(uintptr_t instance, const uint8_t *calls, size_t n) {
    Page *page = (Page *)instance;
    set(&page->calls, calls, n);
    page->shown = page->process;
}

void proc_page_asks(uintptr_t page, uintptr_t handle) { ((Page *)page)->asks = handle; }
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
    proc_orders_free(page);
    page->process++;
    page->theme = (VTheme){0};
    page->other = page->other_theme = page->submitted = false;
}

const uint8_t *proc_page_widgets(uintptr_t instance, size_t *n, bool *edited) {
    Page *page = (Page *)instance;
    if (!page->drawn) return NULL;
    page->drawn = false;
    *edited = page->edited;
    *n = page->widgets.n;
    return page->widgets.n ? page->widgets.p : (const uint8_t *)"";
}

bool proc_page_moved(uintptr_t instance) {
    Page *page = (Page *)instance;
    bool moved = page->moved;
    page->moved = false;
    return moved;
}

bool proc_page_has_submit(uintptr_t instance) {
    const Page *page = (const Page *)instance;
    return page && page->submitted;
}

const uint8_t *proc_page_news(uintptr_t instance, uint32_t sizes[4], size_t *n, bool *submitted) {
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
    *submitted = page->submitted;
    page->submitted = false;
    put(&page->news, page->events.p, page->events.n);
    page->events.n = 0;
    page->other = page->other_theme = false;
    *n = page->news.n;
    return page->news.p;
}
