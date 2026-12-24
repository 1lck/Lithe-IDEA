//go:build darwin && cgo

/* The desktop's side of a settings page that is drawn in another process: a Viva
 * plugin whose draw makes the calls that process wrote down, so that Viva lays out,
 * paints and operates the real controls, and collects what Viva reports about them. */
#include "terminal_process_local.h"

#define BOX(op) {op, sizeof(VBox), .local = offsetof(VBox, children), .children = offsetof(VBox, children)}
#define TEXT(op, ...) {op, sizeof(VText), .text = {offsetof(VText, text)}, __VA_ARGS__}
#define CHOICE(op) {op, sizeof(VChoice), sizeof(VChoiceState), .local = offsetof(VChoice, owner), \
    .text = {offsetof(VChoice, label), offsetof(VChoice, placeholder)}, .options = offsetof(VChoice, options), \
    .count = offsetof(VChoice, count), .owner = offsetof(VChoice, owner), .edge = offsetof(VChoiceState, flags), .edges = V_CHOICE_CHANGED}
#define INPUT(op) {op, sizeof(VInput), sizeof(VInputState), .local = offsetof(VInput, on_submit), \
    .text = {offsetof(VInput, label), offsetof(VInput, placeholder), offsetof(VInput, value)}, .owner = offsetof(VInput, owner), \
    .edge = offsetof(VInputState, flags), .edges = V_INPUT_CHANGED | V_INPUT_SUBMITTED, .refused = V_INPUT_SET_SELECTION}

static const ProcOp operations[] = {
    BOX(V_OP_COLUMN), BOX(V_OP_ROW), BOX(V_OP_FLOW), BOX(V_OP_STACK),
    {V_OP_LAYOUT, sizeof(VLayout)}, {V_OP_STYLE, sizeof(VStyle)}, {V_OP_SPACER, sizeof(VLeaf)}, {V_OP_DIVIDER, sizeof(VLeaf)},
    TEXT(V_OP_TEXT), TEXT(V_OP_TOOLTIP), TEXT(V_OP_BUTTON, .out = sizeof(uint32_t), .edges = 1),
    {V_OP_PARAGRAPH, sizeof(VParagraph), .text = {offsetof(VParagraph, text)}},
    {V_OP_BUTTON_VARIANT, sizeof(VButton), sizeof(uint32_t), .text = {offsetof(VButton, label)}, .edges = 1},
    {V_OP_SCROLL, sizeof(VScroll), sizeof(VScrollState), .local = offsetof(VScroll, children), .children = offsetof(VScroll, children),
        .refused = V_SCROLL_SET_OFFSET | V_SCROLL_SET_OFFSET_X},
    {V_OP_POPOVER, sizeof(VPopover), sizeof(uint32_t), .local = offsetof(VPopover, body),
        .text = {offsetof(VPopover, title), offsetof(VPopover, description)}, .children = offsetof(VPopover, body), .edges = V_OVERLAY_DISMISSED},
    CHOICE(V_OP_CHECKBOX), CHOICE(V_OP_SWITCH), CHOICE(V_OP_RADIO_GROUP), CHOICE(V_OP_SELECT), CHOICE(V_OP_COMBOBOX),
    INPUT(V_OP_TEXT_FIELD), INPUT(V_OP_TEXT_AREA),
};
_Static_assert(sizeof(VInput) <= PROC_MAX_ARGS && sizeof(VInputState) <= PROC_MAX_OUT, "room for the largest structs");

const ProcOp *proc_op(uint32_t op) {
    for (size_t i = 0; i < sizeof operations / sizeof *operations; i++)
        if (operations[i].op == op) return &operations[i];
    return NULL;
}

typedef struct {
    VCall call;
    uint64_t owner, generation;
    Buf nodes, widgets, held;
    bool drawn;
} Page;

/* The nodes come from a process in which anything may have gone wrong. */
typedef struct {
    Page *page; /* NULL only checks the nodes */
    const uint8_t *p;
    size_t n;
    uint32_t depth;
} Walk;

static bool take(Walk *w, void *to, size_t n) {
    if (w->n < n) return false;
    memcpy(to, w->p, n);
    w->p += n;
    w->n -= n;
    return true;
}

static bool take_text(Walk *w, VStr *text, void *at) {
    uint32_t len;
    const VStr *value = NULL;
    if (!take(w, &len, sizeof len)) return false;
    if (len != PROC_NO_TEXT) {
        if (len > PROC_MAX_TEXT || len > w->n) return false;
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
    else if (op == V_OP_TEXT_FIELD || op == V_OP_TEXT_AREA) ((VInput *)args)->value = NULL;
    else if (op >= V_OP_CHECKBOX && op <= V_OP_COMBOBOX) ((VChoice *)args)->flags &= ~V_CHOICE_SET_VALUE;
}

static void report(Page *page, const ProcOp *o, uint64_t id, uint8_t *out) {
    ProcWidget w = {.id = id, .size = o->out};
    VStr text = {0};
    if (o->op == V_OP_TEXT_FIELD || o->op == V_OP_TEXT_AREA) {
        VInputState *s = (VInputState *)out;
        text = s->value;
        s->value = (VStr){0};
    }
    w.text = text.len;
    uint32_t *edge = (uint32_t *)(out + o->edge);
    w.edges = *edge & o->edges;
    *edge &= ~o->edges;
    put(&page->widgets, &w, sizeof w);
    put(&page->widgets, out, o->out);
    put(&page->widgets, text.data, text.len);
}

/* Also the children callback of every call it makes. */
static int32_t declare(uint64_t ctx, void *user) {
    Walk w = *(const Walk *)user;
    if (w.depth > PROC_MAX_DEPTH) return V_LIMIT;
    while (w.n) {
        ProcNode node;
        if (!take(&w, &node, sizeof node) || node.size > w.n) return V_INVALID;
        Walk inner = {w.page, w.p, node.size, w.depth + 1};
        w.p += node.size;
        w.n -= node.size;
        const ProcOp *o = proc_op(node.op);
        _Alignas(8) uint8_t args[PROC_MAX_ARGS], out[PROC_MAX_OUT] = {0};
        if (!o || !take(&inner, args, o->args)) return V_INVALID;
        *(uint32_t *)args = o->args;
        if (o->local) memset(args + o->local, 0, o->args - o->local);
        VStr text[3];
        for (int i = 0; i < 3 && o->text[i]; i++)
            if (!take_text(&inner, &text[i], args + o->text[i])) return V_INVALID;
        uint32_t count = o->options ? *(uint32_t *)(args + o->count) : 0;
        if (count > PROC_MAX_OPTIONS) return V_INVALID;
        VStr options[count + 1];
        const VStr *list = count ? options : NULL, *each;
        for (uint32_t i = 0; i < count; i++)
            if (!take_text(&inner, &options[i], &each) || !each) return V_INVALID;
        if (o->options) memcpy(args + o->options, &list, sizeof list);
        if (inner.n && !o->children) return V_INVALID;
        int32_t rc;
        if (!w.page) {
            rc = declare(ctx, &inner);
        } else {
            if (inner.n) {
                const struct { VChildren children; void *user; } body = {declare, &inner};
                memcpy(args + o->children, &body, sizeof body);
            }
            if (o->owner) memcpy(args + o->owner, &w.page->owner, 2 * sizeof(uint64_t));
            if (held(w.page, node.id)) hold(node.op, args);
            if (o->out > sizeof(uint32_t)) *(uint32_t *)out = o->out;
            rc = w.page->call(ctx, node.op, args, o->out ? out : NULL);
            if (rc == V_OK && o->out) report(w.page, o, node.id, out);
        }
        if (rc != V_OK) return rc;
    }
    return V_OK;
}

bool proc_page_valid(const uint8_t *nodes, size_t n) {
    Walk all = {.p = nodes, .n = n};
    return n <= PROC_MAX_PAGE && declare(0, &all) == V_OK;
}

static int32_t draw_page(uint64_t ctx, void *instance) {
    Page *page = instance;
    Walk all = {page, page->nodes.p, page->nodes.n, 0};
    page->widgets.n = 0;
    page->drawn = true;
    return declare(ctx, &all);
}

static int32_t stop_page(void *instance) { return V_OK; }

static int32_t destroy_page(void *instance) {
    Page *page = instance;
    release(&page->nodes);
    release(&page->widgets);
    release(&page->held);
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
    *out = &plugin;
    *instance = page;
    return V_OK;
}

static void set(Buf *b, const void *data, size_t n) {
    b->n = 0;
    trim(b);
    put(b, data, n);
}

void proc_page_set(uintptr_t page, const uint8_t *nodes, size_t n) { set(&((Page *)page)->nodes, nodes, n); }
void proc_page_hold(uintptr_t page, const uint64_t *widgets, size_t n) { set(&((Page *)page)->held, widgets, n * sizeof *widgets); }

/* What Viva reported while the page was declared. NULL if it was not since the last call. */
const uint8_t *proc_page_widgets(uintptr_t instance, size_t *n) {
    Page *page = (Page *)instance;
    if (!page->drawn) return NULL;
    page->drawn = false;
    *n = page->widgets.n;
    return page->widgets.n ? page->widgets.p : (const uint8_t *)"";
}
