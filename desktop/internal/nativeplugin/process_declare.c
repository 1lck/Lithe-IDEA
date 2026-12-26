//go:build cgo

/* The process's side of a page. The library declares and paints here as it would in the
 * desktop, but the calls are only written down and answered from what the desktop last
 * reported. The desktop makes them for real in process_page.c. */
#include "process_model.h"

enum { MAX_PASSES = 6, FRAME = 16000000 /* nanoseconds */ };

/* What Viva would remember about a control. */
typedef struct {
    uint64_t id, scope;
    uint32_t op, key;
    uint32_t edges; /* what the user did and the library was not told yet */
    uint32_t given; /* the page that has the value the library gave last, PROC_WAITING until it is sent, 0 once the user saw it */
    int32_t value, status; /* value: of a choice; the direction of a scroll area */
    bool declared;
    union { VChoiceState choice; VInputState input; VScrollState scroll; VMarkdownState markdown; ProcRows rows; VTreeState tree; VTableOut table;
        uint32_t flags; uint8_t bytes[PROC_MAX_OUT]; } state;
    uint64_t number; /* of a tree */
    Buf text;
    struct { void *call, *user; } on[3]; /* as in ProcOp */
} Widget;

/* An element with a paint callback. */
typedef struct {
    uint64_t id, kind;
    VDraw draw;
    VPaintInfo info; /* what the desktop paints it with */
    bool declared, known; /* known: the desktop said so, for this element and not for one like it */
} Canvas;

static Buf page, before, sent, drawings, shown, orders, widgets, canvases;
static uint32_t page_id, picture_id, seen, seen_sent, calls, depth, unsupported;
static size_t table_at; /* where the page goes on without the table that is open */
typedef struct {
    uint64_t id, kind; /* the kind is the same for the same place in every row of a list */
    uint32_t canvases;
    bool row;
} Scope;
static Scope scope;
static struct {
    uint64_t key;
    bool focus, tip;
    size_t from, focus_at; /* where it starts on the page, and where the V_OP_FOCUS is; 1 more, so 0 is nowhere */
    uint32_t focus_mask;
    void *on_focus, *focus_user;
    VDraw draw;
    size_t at;
    float width, height;
} next; /* what is for the next element */
static VTheme theme;
static int64_t clock_ahead, now, due; /* the page's clock; when what is painted wants to be painted again */
static bool dirty, broken, taken, clocked;
static bool moved; /* an order changed what Viva keeps for the library */

static uint64_t mix(uint64_t h, uint64_t v) {
    h = (h ^ v) * 0x9e3779b97f4a7c15u;
    return h ^ h >> 32;
}

static size_t widget_count(void) { return widgets.n / sizeof(Widget); }
static size_t canvas_count(void) { return canvases.n / sizeof(Canvas); }

static Widget *find(uint64_t id) {
    Widget *w = (Widget *)widgets.p;
    for (size_t i = 0; i < widget_count(); i++)
        if (w[i].id == id) return &w[i];
    return NULL;
}

static Widget *widget(uint64_t id, uint32_t op, uint32_t key) {
    Widget *w = find(id);
    if (!w) {
        const Widget fresh = {.id = id, .op = op, .key = key, .value = op == V_OP_SELECT || op == V_OP_COMBOBOX ? -1 : 0};
        put(&widgets, &fresh, sizeof fresh);
        w = find(id);
    }
    w->declared = true;
    w->scope = scope.id;
    return w;
}

static bool changed(const Widget *w) { return w->edges & (proc_is_input(w->op) ? V_INPUT_CHANGED : V_CHOICE_CHANGED); }

static void set_text(Widget *w, const void *data, size_t n) {
    w->text.n = 0;
    put(&w->text, data, n);
}

static uint8_t *ordered(uint32_t op, uint64_t id, ProcNode *node) {
    for (size_t at = 0; at < orders.n; at += sizeof *node + node->size) {
        memcpy(node, orders.p + at, sizeof *node);
        if (node->op == op && node->id == id) return orders.p + at + sizeof *node;
    }
    return NULL;
}

bool proc_order(uint32_t op, uint64_t id, const void *head, size_t hn, const void *data, size_t n) {
    const ProcNode node = {op, (uint32_t)(hn + n), id};
    if (orders.n + sizeof node + hn + n > PROC_MAX_ORDERS) return false;
    put(&orders, &node, sizeof node);
    put(&orders, head, hn);
    put(&orders, data, n);
    moved = moved || op >= V_OP_TREE_CREATE;
    return true;
}

/* What the desktop has to do once. The last such order for an element counts. */
static void order(uint32_t op, uint64_t id, const void *data, size_t n) {
    ProcNode old;
    uint8_t *last = ordered(op, id, &old);
    if (last) {
        orders.n -= sizeof old + old.size;
        memmove(last - sizeof old, last + old.size, orders.n - (size_t)(last - sizeof old - orders.p));
    }
    (void)proc_order(op, id, NULL, 0, data, n);
}

static void scroll_to(Widget *w, uint32_t flags, float offset, float offset_x) {
    struct { uint32_t flags; float offset, offset_x; } to = {0};
    ProcNode old;
    const uint8_t *last = ordered(V_OP_SCROLL, w->id, &old);
    if (last) memcpy(&to, last, sizeof to);
    to.flags |= flags;
    if (flags & V_SCROLL_SET_OFFSET) w->state.scroll.offset = to.offset = offset;
    if (flags & V_SCROLL_SET_OFFSET_X) w->state.scroll.offset_x = to.offset_x = offset_x;
    order(V_OP_SCROLL, w->id, &to, sizeof to);
}

/* The bytes of text in Viva are UTF-8. */
bool proc_utf8(const void *text, size_t n) {
    const uint8_t *p = text, *end = p + n;
    while (p < end) {
        uint32_t c = *p++;
        if (c < 0x80) continue;
        int more = c >= 0xf0 ? 3 : c >= 0xe0 ? 2 : 1;
        if (c < 0xc2 || c > 0xf4 || end - p < more) return false;
        c &= 0x3fu >> more;
        for (int i = 0; i < more; i++, p++) {
            if ((*p & 0xc0) != 0x80) return false;
            c = c << 6 | (*p & 0x3f);
        }
        if ((more == 2 && c < 0x800) || (more == 3 && c < 0x10000) || c > 0x10ffff || (c >= 0xd800 && c < 0xe000)) return false;
    }
    return true;
}

/* As in Viva, a value from the library counts unless the user just changed it. A
 * library may give a value only once, so it stays on the page until the desktop had it. */
static int32_t answer_choice(Widget *w, VChoice *c, VChoiceState *out) {
    if (out->size < sizeof *out) return V_INVALID;
    if (c->flags & V_CHOICE_SET_VALUE && !changed(w)) {
        w->value = c->value;
        w->given = PROC_WAITING;
    } else if (w->given) {
        c->flags |= V_CHOICE_SET_VALUE;
        c->value = w->value;
    }
    bool toggle = w->op == V_OP_CHECKBOX || w->op == V_OP_SWITCH;
    out->flags = w->state.choice.flags | w->edges | (toggle && w->value ? V_CHOICE_CHECKED : 0);
    out->value = w->value;
    out->reserved = 0;
    return V_OK;
}

static int32_t answer_input(Widget *w, VInput *in, const VStr **value, VStr *given, VInputState *out) {
    if (out->size < sizeof *out) return V_INVALID;
    const VStr *text = *value;
    if (text && text->len > PROC_MAX_TEXT) return V_LIMIT;
    if (text && text->len && !text->data) return V_INVALID;
    VInputState *s = &w->state.input;
    if (text && !changed(w)) {
        if (w->text.n != text->len || (text->len && memcmp(w->text.p, text->data, text->len))) {
            set_text(w, text->data, text->len);
            s->selection_start = s->selection_end = s->caret = text->len;
        }
        w->given = PROC_WAITING;
    }
    if (in->flags & V_INPUT_SET_SELECTION) {
        in->flags &= ~V_INPUT_SET_SELECTION;
        s->selection_start = in->selection_start;
        s->selection_end = s->caret = in->selection_end;
        order(V_OP_TEXT_FIELD, w->id, &in->selection_start, 2 * sizeof(uint32_t));
    }
    *given = (VStr){w->text.n ? (const char *)w->text.p : NULL, (uint32_t)w->text.n, 0};
    if (!text && w->given) *value = given;
    uint32_t size = out->size;
    *out = *s;
    out->size = size;
    out->flags |= w->edges;
    out->value = *given;
    return V_OK;
}

static int32_t answer(Widget *w, void *args, const VStr **value, VStr *given, void *out) {
    if (proc_is_choice(w->op)) return answer_choice(w, args, out);
    if (proc_is_input(w->op)) return answer_input(w, args, value, given, out);
    switch (w->op) {
    case V_OP_SCROLL: {
        VScrollState *s = out;
        if (s->size < sizeof *s) return V_INVALID;
        memcpy(&s->flags, &w->state.scroll.flags, sizeof *s - offsetof(VScrollState, flags));
        break;
    }
    case V_OP_MARKDOWN: {
        VMarkdownState *s = out;
        if (s->size < sizeof *s) return V_INVALID;
        s->flags = w->state.markdown.flags | w->edges;
        s->clicked_link = w->edges ? (VStr){(const char *)w->text.p, (uint32_t)w->text.n, 0} : (VStr){0};
        break;
    }
    case V_OP_MENU: *(uint32_t *)out = w->edges ? w->edges : ((const VMenu *)args)->open ? V_OVERLAY_OPEN : 0; break;
    case V_OP_CONTROL: *(uint32_t *)out = w->state.flags; break;
    case V_OP_CONTEXT_MENU: break;
    case V_OP_TREE_DECLARE: proc_tree_answer(w->number, w->edges, &w->state.tree, out); break;
    case V_OP_TABLE_END: proc_table_answer(w->edges, out); break;
    case V_OP_POPOVER: *(uint32_t *)out = w->edges ? w->edges : ((const VPopover *)args)->open ? V_OVERLAY_OPEN : 0; break;
    case V_OP_DIALOG: *(uint32_t *)out = w->edges ? w->edges : ((const VDialog *)args)->open ? V_OVERLAY_OPEN : 0; break;
    default: *(uint32_t *)out = w->edges;
    }
    return w->status;
}

static bool put_text(uint32_t op, const VStr *s, uint32_t limit) {
    if (!s) {
        put32(&page, PROC_NO_TEXT);
        return true;
    }
    if (s->len > limit || (s->len && !s->data) || (op != V_OP_DRAG_SOURCE && !proc_utf8(s->data, s->len))) return false;
    put32(&page, s->len);
    put(&page, s->data, s->len);
    return true;
}

static int32_t refuse(uint32_t op) {
    if (!unsupported) unsupported = op;
    return V_INVALID;
}

/* Gives the element what was asked for the next one. */
static void attach(uint64_t id, uint64_t kind, uint32_t key) {
    uint64_t focus = id;
    if (next.focus_at) {
        focus = mix(id, V_OP_FOCUS);
        memcpy(page.p + next.focus_at - 1 + offsetof(ProcNode, id), &focus, sizeof focus);
        if (next.on_focus) {
            Widget *w = widget(focus, V_OP_FOCUS, key);
            w->on[0].call = next.on_focus;
            w->on[0].user = next.focus_user;
        }
    }
    if (next.focus) order(V_OP_FOCUS, focus, NULL, 0);
    if (next.draw.paint) {
        /* Elements without a key of their own have the same ID. */
        uint64_t own = mix(mix(id, V_OP_DRAW), ++scope.canvases);
        kind = mix(kind, scope.canvases);
        memcpy(page.p + next.at + offsetof(ProcNode, id), &own, sizeof own);
        Canvas *c = (Canvas *)canvases.p, *end = c + canvas_count(), *like = NULL;
        for (; c < end && c->id != own; c++)
            if (c->known && c->kind == kind) like = c;
        if (c == end) {
            Canvas fresh = {.id = own, .kind = kind};
            if (like) fresh.info = like->info;
            else fresh.info = (VPaintInfo){.size = sizeof fresh.info, .width = next.width, .height = next.height, .opacity = 1};
            fresh.info.state = 0;
            put(&canvases, &fresh, sizeof fresh);
            c = (Canvas *)canvases.p + canvas_count() - 1;
        } else if (!c->known && like) {
            c->info = like->info;
            c->info.state = 0;
        }
        c->draw = next.draw;
        c->declared = true;
    }
    memset(&next, 0, sizeof next);
}

static Scope enter(uint64_t id, uint64_t kind, bool row) {
    Scope outer = scope;
    scope = (Scope){id, kind, 0, row};
    depth++;
    return outer;
}

static void leave(Scope outer) {
    depth--;
    scope = outer;
}

static size_t begin(uint32_t op, uint64_t id, const void *args, size_t n) {
    const ProcNode node = {op, 0, id};
    size_t at = page.n;
    put(&page, &node, sizeof node);
    put(&page, args, n);
    return at;
}

static void end(size_t at) {
    uint32_t size = (uint32_t)(page.n - at - sizeof(ProcNode));
    memcpy(page.p + at + offsetof(ProcNode, size), &size, sizeof size);
}

/* Declares the rows Viva asked for and enough around them that the next few frames of
 * scrolling have theirs. The rows come in steps of eight, so that scrolling by one is
 * no other page. */
static int32_t rows(uint64_t ctx, const VList *list, const ProcRows *asked, uint64_t id, uint64_t kind) {
    uint32_t first = asked->first, last = asked->last;
    if (first >= last) first = 0, last = 32;
    uint32_t margin = (last - first) / 2 + 8, count = list->count;
    if (last > count) first -= first < last - count ? first : last - count, last = count;
    first = first > margin ? (first - margin) & ~7u : 0;
    last = last + margin < count ? (last + margin + 7) & ~7u : count;
    if (last > count) last = count;
    int32_t rc = V_OK;
    for (uint32_t row = first; row < last && rc == V_OK && !unsupported; row++) {
        uint64_t own = mix(id, row);
        size_t at = begin(PROC_ROW, own, &row, sizeof row);
        Scope outer = enter(own, mix(kind, PROC_ROW), true);
        rc = list->row(ctx, list->user, row, row);
        leave(outer);
        end(at);
        if (page.n > PROC_MAX_PAGE) return V_LIMIT;
    }
    return rc;
}

/* A row of a menu is the same one as long as it says the same. */
static uint64_t row_id(const VStr *label) {
    uint64_t id = mix(mix(scope.id, V_OP_MENU_ROW), 0);
    for (uint32_t i = 0; label && i < label->len; i++) id = mix(id, (uint8_t)label->data[i]);
    for (const Widget *w; (w = find(id)) && w->declared;) id = mix(id, 1);
    return id;
}

/* What Viva refuses of the calls that the desktop makes later, for the library to know now. */
static int32_t check(uint32_t op, void *args) {
    switch (op) {
    case V_OP_FOCUS: {
        const VFocus *a = args;
        return a->mask & ~V_FOCUS_ALL || (!a->mask && !a->on_focus) || next.focus || next.focus_at ? V_INVALID : V_OK;
    }
    case V_OP_IMAGE: case V_OP_PAINT_IMAGE: {
        uint64_t number = op == V_OP_IMAGE ? ((VImageRelease *)args)->handle : ((VImage *)args)->handle;
        return !number ? V_INVALID : proc_image_known(number) ? V_OK : V_STALE;
    }
    case V_OP_TREE_DECLARE:
        if (next.focus || next.focus_at || next.tip || !((VTreeDeclare *)args)->handle) return V_INVALID;
        return proc_tree_known(((VTreeDeclare *)args)->handle) ? V_OK : V_STALE;
    case V_OP_TABLE_BEGIN: return next.focus || next.focus_at || next.tip ? V_INVALID : V_OK;
    case V_OP_CONTEXT_MENU: return ((VContextMenu *)args)->items ? V_OK : V_INVALID;
    case V_OP_MENU_ROW: {
        const VMenuRow *a = args;
        return a->reserved || a->kind > V_MENU_ROW_SEPARATOR || (a->kind == V_MENU_ROW_ITEM ? !a->label : a->flags || a->submenu) ||
            (a->kind != V_MENU_ROW_SEPARATOR && !proc_text_good(a->label, PROC_MAX_TEXT)) ? V_INVALID : V_OK;
    }
    case V_OP_ANIMATE: {
        const VAnimate *a = args;
        return a->reserved || !a->callback || a->mode > V_ANIMATE_DURATION || (a->mode && (!a->duration || a->duration > INT64_MAX)) ? V_INVALID : V_OK;
    }
    case V_OP_DRAG_SOURCE: return ((VDragSource *)args)->id && !((VDragSource *)args)->flags ? V_OK : V_INVALID;
    case V_OP_DROP_TARGET: return ((VDropTarget *)args)->id && !((VDropTarget *)args)->flags && ((VDropTarget *)args)->on_drop ? V_OK : V_INVALID;
    case V_OP_CONTROL: {
        VControl *a = args;
        if (a->text_flags || a->on_text || a->on_paste) return refuse(op); /* the text service of the system asks and cannot wait */
        if (a->flags & V_CONTROL_REQUEST_FOCUS) next.focus = true;
        a->flags &= ~V_CONTROL_REQUEST_FOCUS;
    }
    }
    return V_OK;
}

static bool needs_out(uint32_t op, const void *args) {
    return proc_is_choice(op) || proc_is_input(op) || op == V_OP_POPOVER || op == V_OP_DIALOG || op == V_OP_SHORTCUT || op == V_OP_MENU || op == V_OP_CONTROL ||
        op == V_OP_TREE_DECLARE || op == V_OP_TABLE_END || (op == V_OP_MENU_ROW && ((const VMenuRow *)args)->kind == V_MENU_ROW_ITEM);
}

static int32_t declare(uint64_t ctx, const ProcOp *o, const void *args, void *out) {
    uint32_t op = o->op;
    if (*(const uint32_t *)args < o->args) return V_INVALID;
    if (calls == PROC_MAX_NODES || depth == PROC_MAX_DEPTH) return V_LIMIT;
    calls++;
    _Alignas(8) uint8_t copy[PROC_MAX_ARGS] = {0};
    memcpy(copy, args, o->args);
    *(uint32_t *)copy = o->args;
    if (op == V_OP_BUTTON_VARIANT) ((VButton *)copy)->padding = 0;

    uint64_t owner[2] = {OWNER, GENERATION};
    struct { VChildren children; void *user; } body = {0}, footer = {0};
    const VStr *text[3] = {0}, *options = NULL;
    const VPathCommand *path = NULL;
    if (o->owner) memcpy(owner, copy + o->owner, sizeof owner);
    if (owner[0] != OWNER || owner[1] != GENERATION) return V_STALE;
    if (op == V_OP_LIST && !((VList *)copy)->row) return V_INVALID;
    if (!out && needs_out(op, copy)) return V_INVALID;
    int32_t good_args = check(op, copy);
    if (good_args != V_OK) return good_args;
    if (op == V_OP_MENU_ROW && ((VMenuRow *)copy)->kind == V_MENU_ROW_SEPARATOR) ((VMenuRow *)copy)->label = NULL;
    if (o->children && op != V_OP_LIST) memcpy(&body, copy + o->children, sizeof body);
    if (op == V_OP_DIALOG) memcpy(&footer, copy + offsetof(VDialog, footer), sizeof footer);
    for (int i = 0; i < 3 && o->text[i]; i++) {
        memcpy(&text[i], copy + o->text[i], sizeof *text);
        memset(copy + o->text[i], 0, sizeof *text);
    }
    uint32_t count = o->count ? *(uint32_t *)(copy + o->count) : 0;
    if (o->options) {
        memcpy(&options, copy + o->options, sizeof options);
        memset(copy + o->options, 0, sizeof options);
    }
    if (o->path) {
        memcpy(&path, copy + o->path, sizeof path);
        memset(copy + o->path, 0, sizeof path);
    }
    if (count > (o->path ? V_PATH_MAX_COMMANDS : PROC_MAX_OPTIONS)) return V_LIMIT;
    if (count && !options && !path) return V_INVALID;

    uint32_t key = *(uint32_t *)(copy + (o->key ? o->key : 4));
    if (op == V_OP_TABLE_END) key = proc_table_key();
    uint64_t name = o->kind == PROC_ELEMENT ? next.key : op == V_OP_DROP_TARGET ? ((VDropTarget *)copy)->anchor_key : 0;
    uint64_t place = op == V_OP_TABLE_END || op == V_OP_ANIMATE ? 0 : scope.id; /* a page has one with that key */
    uint64_t id = op == V_OP_MENU_ROW ? row_id(text[0]) : mix(mix(mix(place, op), key), name), kind = mix(mix(scope.kind, op), scope.row ? 0 : mix(key, name));
    if (o->kind == PROC_ASIDE && !next.from && (op == V_OP_FOCUS || op == V_OP_DRAW || op == V_OP_LAYOUT || op == V_OP_STYLE || op == V_OP_KEY)) next.from = page.n + 1;
    if (op == V_OP_FOCUS) {
        VFocus *focus = (VFocus *)copy;
        next.focus = focus->mask & V_FOCUS_REQUEST;
        if (!(focus->mask &= ~V_FOCUS_REQUEST) && !focus->on_focus) return V_OK;
        next.focus_at = page.n + 1;
        next.on_focus = focus->on_focus;
        next.focus_user = focus->user;
    } else if (op == V_OP_TOOLTIP) {
        next.tip = true;
    } else if (op == V_OP_DRAW) {
        if (!((VDraw *)copy)->paint) return V_INVALID;
        memcpy(&next.draw, copy, sizeof next.draw);
        next.at = page.n;
    } else if (op == V_OP_LAYOUT) {
        const VLayout *layout = (const VLayout *)copy;
        if ((layout->mask & (V_LAYOUT_WIDTH | V_LAYOUT_HEIGHT)) == (V_LAYOUT_WIDTH | V_LAYOUT_HEIGHT)) next.width = layout->width, next.height = layout->height;
    } else if (op == V_OP_KEY && text[0] && text[0]->data) {
        next.key = 1;
        for (uint32_t i = 0; i < text[0]->len; i++) next.key = mix(next.key, (uint8_t)text[0]->data[i]);
    } else if ((op == V_OP_POPOVER && !((VPopover *)copy)->open) || (op == V_OP_MENU && !((VMenu *)copy)->open)) {
        body.children = NULL;
    } else if (op == V_OP_DIALOG && !((VDialog *)copy)->open) {
        body.children = footer.children = NULL;
    }
    if (o->kind == PROC_ELEMENT) attach(id, kind, key);
    VStr given;
    ProcRows asked = {0};
    int32_t answered = V_OK;
    bool submenu = op == V_OP_MENU_ROW && body.children;
    if (o->calls[0] && op != V_OP_FOCUS) {
        Widget *w = widget(id, op, key);
        for (int i = 0; i < 3 && o->calls[i]; i++) {
            memcpy(&w->on[i].call, copy + o->calls[i], sizeof(void *));
            memcpy(&w->on[i].user, copy + o->users[i], sizeof(void *));
        }
    }
    if (op == V_OP_LIST) {
        asked = widget(id, op, key)->state.rows;
    } else if (o->out && (out || op == V_OP_SCROLL || op == V_OP_CONTEXT_MENU)) {
        Widget *w = widget(id, op, key);
        VScroll *scroll = (VScroll *)copy;
        if (op == V_OP_SCROLL && scroll->flags & (V_SCROLL_SET_OFFSET | V_SCROLL_SET_OFFSET_X)) {
            scroll_to(w, scroll->flags & (V_SCROLL_SET_OFFSET | V_SCROLL_SET_OFFSET_X), scroll->offset, scroll->offset_x);
            scroll->flags &= ~(V_SCROLL_SET_OFFSET | V_SCROLL_SET_OFFSET_X);
            scroll->offset = scroll->offset_x = 0;
        }
        if (op == V_OP_SCROLL) w->value = (int32_t)scroll->direction;
        if (op == V_OP_TREE_DECLARE) w->number = ((VTreeDeclare *)copy)->handle;
        /* A menu's rows are asked once more, as the choice that closed it is theirs. */
        if ((op == V_OP_POPOVER || op == V_OP_DIALOG) && w->edges) body.children = footer.children = NULL;
        if ((op == V_OP_CONTEXT_MENU || op == V_OP_MENU_ROW) && !(w->state.flags & PROC_MENU_OPENED)) body.children = NULL;
        if (out) {
            answered = answer(w, copy, &text[2], &given, out);
            if (answered != V_OK && op != V_OP_SHORTCUT && !proc_may_fail(op)) return answered;
        }
    }
    if (o->local) {
        bool there[3] = {0};
        for (int i = 0; i < 3 && o->calls[i]; i++) {
            void *call;
            memcpy(&call, copy + o->calls[i], sizeof call);
            there[i] = call;
        }
        memset(copy + o->local, 0, o->args - o->local);
        for (int i = 0; i < 3; i++)
            if (there[i]) copy[o->calls[i]] = 1;
        if (submenu) copy[offsetof(VMenuRow, submenu)] = 1;
    }
    size_t at = begin(op, o->kind == PROC_ELEMENT || o->out || o->calls[0] ? id : 0, copy, o->args);
    bool good = true;
    for (int i = 0; i < 3 && o->text[i]; i++) good = good && put_text(op, text[i], proc_text_limit(op));
    for (uint32_t i = 0; options && i < count; i++) good = good && put_text(op, &options[i], PROC_MAX_TEXT);
    if (path) put(&page, path, count * sizeof *path);
    if (!good || page.n > PROC_MAX_PAGE) {
        page.n = at;
        return good ? V_LIMIT : V_INVALID;
    }
    int32_t rc = V_OK;
    if (footer.children) {
        const VLeaf none = {sizeof none, 0};
        size_t inner = begin(PROC_FOOTER, 0, &none, sizeof none);
        Scope around = enter(mix(id, PROC_FOOTER), mix(kind, PROC_FOOTER), false);
        rc = footer.children(ctx, footer.user);
        leave(around);
        end(inner);
    }
    if (op == V_OP_LIST) {
        const VList *list = args;
        rc = rows(ctx, list, &asked, id, kind);
    } else if (body.children && rc == V_OK) {
        Scope around = enter(id, kind, false);
        rc = body.children(ctx, body.user);
        leave(around);
    }
    end(at);
    return rc != V_OK ? rc : answered;
}

/* What the library paints is written to drawings with the same code. */
static int32_t paint(uint32_t op, const void *args, void *out) {
    if (op == V_OP_THEME) {
        VTheme *to = out;
        if (*(const uint32_t *)args < sizeof(VLeaf) || !to || to->size < sizeof *to) return V_INVALID;
        if (!theme.size) return V_NOT_ACTIVE; /* before the desktop painted anything */
        memcpy(&to->flags, &theme.flags, sizeof theme - offsetof(VTheme, flags));
        return V_OK;
    }
    const VFrameIn *in = args;
    if (in->size < sizeof *in || in->reserved || in->delay < 0) return V_INVALID;
    if (in->delay < due - now) due = now + in->delay;
    return V_OK;
}

static int32_t scroll_area(uint32_t op, const void *args, void *out) {
    const VScrollTo *a = args;
    const VScrollToKey *k = args;
    if (a->size < (op == V_OP_SCROLL_TO ? sizeof *a : sizeof *k) || a->reserved) return V_INVALID;
    Widget *w = (Widget *)widgets.p, *end = w + widget_count();
    while (w < end && !(w->op == V_OP_SCROLL && w->key == a->key && w->scope == scope.id && w->declared)) w++;
    if (w == end) return V_INVALID;
    if (op == V_OP_SCROLL_TO_KEY) {
        if (a->flags || !out || !proc_text_good(k->target, PROC_MAX_TEXT) || !k->target->len || !proc_utf8(k->target->data, k->target->len)) return V_INVALID;
        order(op, w->id, k->target->data, k->target->len);
        *(uint32_t *)out = 1;
        return V_OK;
    }
    bool y = a->flags & V_SCROLL_TO_Y, x = a->flags & V_SCROLL_TO_X;
    if (!a->flags || a->flags & ~(V_SCROLL_TO_X | V_SCROLL_TO_Y) || (y && !(a->offset >= 0)) || (x && (!(a->offset_x >= 0) || w->value != V_SCROLL_SIDEWAYS))) return V_INVALID;
    scroll_to(w, (y ? V_SCROLL_SET_OFFSET : 0) | (x ? V_SCROLL_SET_OFFSET_X : 0), a->offset, a->offset_x);
    return V_OK;
}

static int32_t set_clipboard(const VKey *copy) {
    if (copy->size < sizeof *copy || (copy->text && copy->text->len && !copy->text->data)) return V_INVALID;
    if (copy->text && copy->text->len > PROC_MAX_TEXT) return V_LIMIT;
    order(V_OP_CLIPBOARD_SET, 0, copy->text ? copy->text->data : NULL, copy->text ? copy->text->len : 0);
    return V_OK;
}

/* A table that is not whole is none, and what was for it is gone too. */
static int32_t part_of_table(uint64_t ctx, const ProcOp *o, const void *args, void *out) {
    bool open = proc_table_open();
    if (!open) table_at = next.from ? next.from - 1 : page.n;
    int32_t rc = proc_table_part(o->op, args);
    if (rc == V_OK) rc = declare(ctx, o, args, out);
    if (rc != V_OK && (open || o->op == V_OP_TABLE_BEGIN)) {
        page.n = table_at;
        memset(&next, 0, sizeof next);
    }
    if (rc != V_OK || o->op == V_OP_TABLE_END) proc_table_close();
    return rc;
}

/* What is no part of the declaration. */
static bool is_request(uint32_t op) {
    return op == V_OP_CLIPBOARD_SET || op == V_OP_SCROLL_TO || op == V_OP_SCROLL_TO_KEY || op == V_OP_IMAGE_REGISTER || op == V_OP_IMAGE_RELEASE ||
        (op >= V_OP_TREE_CREATE && op <= V_OP_TREE_STATE && op != V_OP_TREE_DECLARE) || (op >= V_OP_TABLE_SELECT && op <= V_OP_TABLE_CHOSEN);
}

static int32_t request(uint32_t op, const void *args, void *out) {
    if (op == V_OP_CLIPBOARD_SET) return set_clipboard(args);
    if (op == V_OP_SCROLL_TO || op == V_OP_SCROLL_TO_KEY) return scroll_area(op, args, out);
    if (op >= V_OP_TABLE_SELECT) return proc_table_call(op, args, out);
    return op >= V_OP_TREE_CREATE ? proc_tree_call(op, args, out) : proc_image_call(op, args, out);
}

int32_t proc_page_call(uint64_t ctx, uint32_t op, const void *args, void *out) {
    if (op == V_OP_THEME || op == V_OP_REQUEST_FRAME_IN) return ctx == PROC_PAINT ? paint(op, args, out) : V_WRONG_PHASE;
    if (op == V_OP_CLIPBOARD_GET || op == V_OP_CLIPBOARD_IMAGE) return V_NOT_ACTIVE; /* there is none here */
    if (is_request(op)) return ctx == PROC_DECLARE ? request(op, args, out) : V_WRONG_PHASE;
    VBox box;
    if (op == V_OP_MEMO) { /* what has not changed is not sent again anyway */
        const VMemo *memo = args;
        if (memo->size < sizeof *memo || next.tip) return V_INVALID;
        box = (VBox){sizeof box, memo->key, memo->grow, memo->gap, memo->children, memo->user};
        args = &box;
        op = V_OP_COLUMN;
    }
    const ProcOp *o = proc_op(op);
    if (!o || o->kind == PROC_PART) return refuse(op);
    if ((o->kind == PROC_PAINTS) != (ctx == PROC_PAINT)) return V_WRONG_PHASE;
    if (ctx == PROC_DECLARE && (proc_table_open() || (op >= V_OP_TABLE_BEGIN && op <= V_OP_TABLE_END))) return part_of_table(ctx, o, args, out);
    return declare(ctx, o, args, out);
}

static void swap(Buf *a, Buf *b) {
    Buf c = *a;
    *a = *b;
    *b = c;
}

static bool same(const Buf *a, const Buf *b) { return a->n == b->n && (!a->n || !memcmp(a->p, b->p, a->n)); }

/* Lets the library paint every element whose size is known. The calls go where those of
 * a declaration do, so page is drawings meanwhile. */
static void paint_all(void) {
    int64_t at_clock = proc_clock() + clock_ahead;
    if (clocked && at_clock > now) now = at_clock; /* it was told a little later than it was */
    calls = 0;
    swap(&page, &drawings);
    page.n = 0;
    for (size_t i = 0; i < canvas_count() && page.n <= PROC_MAX_PAGE; i++) {
        const Canvas c = ((Canvas *)canvases.p)[i];
        if (!c.declared || (!c.known && (c.info.width <= 0 || c.info.height <= 0))) continue;
        VPaintInfo info = c.info;
        info.now = now;
        if (clocked) info.flags |= V_PAINT_HAS_CLOCK;
        ProcDrawing d = {c.id, info.width, info.height, info.opacity, c.info.state, c.info.flags, 0, 0};
        due = PROC_NEVER;
        size_t at = page.n;
        put(&page, &d, sizeof d);
        proc_phase = PROC_PAINT;
        (void)c.draw.paint(PROC_PAINT, OWNER, GENERATION, &info, c.draw.user); /* Viva ignores this too */
        proc_phase = 0;
        d.size = (uint32_t)(page.n - at - sizeof d);
        d.due = due;
        memcpy(page.p + at, &d, sizeof d);
    }
    swap(&page, &drawings);
}

/* Forgets what the library did not declare any more. */
static void prune(void) {
    Widget *w = (Widget *)widgets.p;
    size_t kept = 0;
    for (size_t i = 0; i < widget_count(); i++) {
        if (!w[i].declared) {
            release(&w[i].text);
            continue;
        }
        w[i].declared = false;
        w[i].edges = 0;
        if (kept != i) w[kept] = w[i];
        kept++;
    }
    widgets.n = kept * sizeof *w;
    proc_tables_prune();
    Canvas *c = (Canvas *)canvases.p;
    kept = 0;
    for (size_t i = 0; i < canvas_count(); i++) {
        if (!c[i].declared) continue;
        c[i].declared = false;
        if (kept != i) c[kept] = c[i];
        kept++;
    }
    canvases.n = kept * sizeof *c;
}

/* Tells the library what happened. Whatever it changes because of that shows in the
 * pass after, as it would in the desktop's next frame. */
static void run(void) {
    dirty = false;
    for (int pass = 0; pass < MAX_PASSES && !broken; pass++) {
        swap(&page, &before);
        page.n = 0;
        calls = unsupported = 0;
        memset(&next, 0, sizeof next);
        scope = (Scope){0};
        atomic_store(&proc_woken, false);
        int32_t rc = proc_draw();
        if (proc_table_open()) page.n = table_at, proc_table_close();
        if (!unsupported && rc == V_OK) paint_all();
        if (unsupported) proc_message(PROC_UNSUPPORTED, 0, &unsupported, sizeof unsupported, NULL, 0);
        else if (rc != V_OK) proc_fail("could not draw", rc);
        broken = unsupported || rc != V_OK;
        prune();
        if (pass && same(&page, &before)) break;
    }
}

static void show(void) {
    if ((!dirty && !(taken && atomic_load(&proc_woken))) || broken) return;
    run();
    if (broken) return;
    bool same_page = page_id && !moved && same(&page, &sent), same_picture = picture_id && same(&drawings, &shown);
    if (same_page && same_picture && seen == seen_sent && !orders.n) return;
    if (!same_page) {
        page_id++;
        sent.n = 0;
        put(&sent, page.p, page.n);
    }
    if (!same_picture) {
        picture_id++;
        shown.n = 0;
        put(&shown, drawings.p, drawings.n);
    }
    Widget *w = (Widget *)widgets.p;
    for (size_t i = 0; i < widget_count(); i++)
        if (w[i].given == PROC_WAITING) w[i].given = page_id;
    const ProcPage head = {page_id, picture_id, seen_sent = seen, (uint32_t)orders.n, same_page ? 0 : (uint32_t)page.n};
    put(&orders, page.p, head.calls);
    if (!same_picture) put(&orders, drawings.p, drawings.n);
    proc_message(PROC_PAGE, 0, &head, sizeof head, orders.p, orders.n);
    taken = false;
    orders.n = 0;
    trim(&orders);
    moved = false;
    proc_trees_sent(page_id);
    proc_tables_sent(page_id);
    proc_images_sent();
}

int64_t proc_page_turn(void) {
    show();
    /* A page that asks for another drawing in every drawing and looks the same gets them
     * at a frame's pace. */
    return !broken && taken && atomic_load(&proc_woken) ? FRAME : -1;
}

bool proc_page_taken(void) { return taken; }

void proc_page_settle(void) {
    if (dirty && !broken) run();
}

void proc_page_again(uint32_t number) {
    if (number) seen = number;
    dirty = true;
}

static void take_widget(const ProcWidget *r, const uint8_t *out, uint32_t on_page) {
    Widget *w = find(r->id);
    const ProcOp *o = w ? proc_op(w->op) : NULL;
    if (!o || r->size != o->out || r->size > sizeof w->state) return; /* it is gone from the page */
    w->status = r->status;
    w->edges |= r->edges & o->edges;
    /* This was seen before the value that is on its way, which the user did not change. */
    bool old = on_page < w->given && !changed(w);
    VInputState last = w->state.input;
    memcpy(w->state.bytes, out, r->size);
    if (old) {
        if (proc_is_input(w->op)) {
            last.flags = w->state.input.flags;
            w->state.input = last;
        }
    } else {
        w->given = 0;
        if (proc_is_choice(w->op)) w->value = w->state.choice.value;
        if (o->value) set_text(w, out + r->size, r->text);
    }
    if (proc_is_choice(w->op)) w->state.choice.flags &= ~V_CHOICE_CHECKED;
    if (w->op == V_OP_TREE_DECLARE) proc_tree_saw(w->number, r->edges & o->edges, &w->state.tree, on_page);
    if (w->op == V_OP_TABLE_END) proc_table_saw(w->key, r->edges & o->edges, &w->state.table, out + r->size, r->text, on_page);
}

static void take_drawing(const ProcDrawing *d) {
    Canvas *c = (Canvas *)canvases.p;
    for (size_t i = 0; i < canvas_count(); i++) {
        if (c[i].id != d->id) continue;
        c[i].info = (VPaintInfo){sizeof c->info, d->state, d->width, d->height, d->opacity, d->flags, 0};
        c[i].known = true;
        return;
    }
}

/* Returns what the library's callback did, which is whether it handled the event. */
static int32_t take_control(const Widget *w, const uint8_t *p, uint32_t n) {
    uint32_t kind;
    union { VKeyEvent key; VPointerEvent pointer; VScrollEvent scroll; } e;
    static const uint32_t sizes[] = {sizeof e.key, sizeof e.pointer, sizeof e.scroll};
    if (n < sizeof kind) return 0;
    memcpy(&kind, p, sizeof kind);
    /* The struct follows where it is in one with the kind before it. */
    size_t at = kind == PROC_ON_KEY ? _Alignof(VKeyEvent) : sizeof kind;
    if (kind > PROC_ON_SCROLL || n < at + sizes[kind] || !w->on[kind].call) return 0;
    memcpy(&e, p + at, sizes[kind]);
    p += at + sizes[kind];
    n -= (uint32_t)at + sizes[kind];
    int32_t (*call)(uint64_t, uint64_t, const void *, void *);
    memcpy(&call, &w->on[kind].call, sizeof call);
    if (kind == PROC_ON_KEY) {
        if (e.key.text.len > n || e.key.typed.len != n - e.key.text.len) return 0;
        e.key.text.data = (const char *)p;
        e.key.typed.data = (const char *)p + e.key.text.len;
    }
    return call(OWNER, GENERATION, &e, w->on[kind].user);
}

static int32_t take_drag(const Widget *w, const uint8_t *p, uint32_t n) {
    uint32_t head[2]; /* whether it was dropped; the source */
    if (n < sizeof head) return 0;
    memcpy(head, p, sizeof head);
    const VDragEvent event = {sizeof event, head[1], w->key, 0, {(const char *)p + sizeof head, n - (uint32_t)sizeof head, 0}};
    VOnAccept accept;
    VOnDrop drop;
    memcpy(&accept, &w->on[0].call, sizeof accept);
    memcpy(&drop, &w->on[1].call, sizeof drop);
    if (!head[0]) return accept ? accept(OWNER, GENERATION, &event, w->on[0].user) : 1;
    drop(OWNER, GENERATION, &event, w->on[1].user);
    return 1;
}

static void take_edit(const Widget *w, const uint8_t *p, uint32_t n) {
    uint32_t action;
    if (n < sizeof action) return;
    memcpy(&action, p, sizeof action);
    VOnEdit edit;
    int i = action != V_EDIT_SUBMIT;
    memcpy(&edit, &w->on[i].call, sizeof edit);
    const VEditEvent event = {sizeof event, w->key, action, 0, {(const char *)p + sizeof action, n - (uint32_t)sizeof action, 0}};
    if (edit) edit(OWNER, GENERATION, &event, w->on[i].user);
}

static int32_t take_event(const ProcNode *node, const uint8_t *p) {
    const Widget *found = find(node->id);
    if (!found || (node->op == V_OP_TEXT_FIELD ? !proc_is_input(found->op) : node->op != found->op)) return 0;
    const Widget w = *found;
    switch (node->op) {
    case V_OP_TEXT_FIELD: take_edit(&w, p, node->size); break;
    case V_OP_CONTROL: return take_control(&w, p, node->size);
    case V_OP_DROP_TARGET: return take_drag(&w, p, node->size);
    case V_OP_FOCUS: {
        VFocusEvent event = {.size = sizeof event, .key = w.key};
        VOnFocus call;
        if (node->size != sizeof event.focused) return 0;
        memcpy(&event.focused, p, sizeof event.focused);
        memcpy(&call, &w.on[0].call, sizeof call);
        call(OWNER, GENERATION, &event, w.on[0].user);
        break;
    }
    case V_OP_ANIMATE: {
        uint64_t times[2];
        VOnAnimate call;
        if (node->size != sizeof times) return 0;
        memcpy(times, p, sizeof times);
        memcpy(&call, &w.on[0].call, sizeof call);
        call(OWNER, GENERATION, times[0], times[1], w.on[0].user);
    }
    }
    return 0;
}

void proc_page_seen(const ProcHeader *h, const uint8_t *p) {
    ProcSeen head;
    uint32_t at = sizeof head, n = h->size;
    int32_t handled = 0;
    if (n < at) proc_exit(64);
    memcpy(&head, p, at);
    if ((head.clock && head.clock != sizeof clock_ahead) || (head.theme && head.theme != sizeof theme) || head.drawings % sizeof(ProcDrawing) ||
        (uint64_t)head.clock + head.theme + head.drawings + head.events > n - at) proc_exit(64);
    if (!head.number) {
        taken = true;
        return;
    }
    proc_page_settle(); /* one thing after the other */
    if (head.clock) memcpy(&clock_ahead, p + at, sizeof clock_ahead), clocked = true;
    at += head.clock;
    if (head.theme) memcpy(&theme, p + at, sizeof theme);
    at += head.theme;
    for (uint32_t end = at + head.drawings; at < end; at += sizeof(ProcDrawing)) {
        ProcDrawing d;
        memcpy(&d, p + at, sizeof d);
        take_drawing(&d);
    }
    for (uint32_t end = at + head.events; at < end;) {
        ProcNode node;
        if (end - at < sizeof node) proc_exit(64);
        memcpy(&node, p + at, sizeof node);
        at += sizeof node;
        if (node.size > end - at) proc_exit(64);
        handled = take_event(&node, p + at);
        at += node.size;
    }
    while (at < n) {
        ProcWidget r;
        if (n - at < sizeof r) proc_exit(64);
        memcpy(&r, p + at, sizeof r);
        at += sizeof r;
        if (r.size > n - at || r.text > n - at - r.size) proc_exit(64);
        take_widget(&r, p + at, head.page);
        at += r.size + r.text;
    }
    proc_page_again(head.number);
    proc_reply(h->id, handled, NULL, 0, NULL, 0);
}
