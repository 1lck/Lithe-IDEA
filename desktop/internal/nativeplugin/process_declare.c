//go:build cgo

/* The process's side of a page. The library declares and paints here as it would in the
 * desktop, but the calls are only written down and answered from what the desktop last
 * reported. The desktop makes them for real in process_page.c. */
#include "process_page.h"

enum { MAX_PASSES = 6, FRAME = 16000000 /* nanoseconds */ };
#define WAITING UINT32_MAX

/* What Viva would remember about a control. */
typedef struct {
    uint64_t id;
    uint32_t op, key;
    uint32_t edges; /* what the user did and the library was not told yet */
    uint32_t given; /* the page that has the value the library gave last, WAITING until it is sent, 0 once the user saw it */
    int32_t value, status;
    bool declared;
    union { VChoiceState choice; VInputState input; VScrollState scroll; VMarkdownState markdown; ProcRows rows; uint8_t bytes[PROC_MAX_OUT]; } state;
    Buf text;
    void *on_submit, *submit_user, *on_cancel, *cancel_user;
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
typedef struct {
    uint64_t id, kind; /* the kind is the same for the same place in every row of a list */
    uint32_t canvases;
    bool row;
} Scope;
static Scope scope;
static struct { uint64_t key; bool focus; VDraw draw; size_t at; float width, height; } next; /* what is for the next element */
static VTheme theme;
static int64_t clock_ahead, now, due; /* the page's clock; when what is painted wants to be painted again */
static bool dirty, broken, taken, clocked;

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
    return w;
}

static bool changed(const Widget *w) { return w->edges & (proc_is_input(w->op) ? V_INPUT_CHANGED : V_CHOICE_CHANGED); }

static void set_text(Widget *w, const void *data, size_t n) {
    w->text.n = 0;
    put(&w->text, data, n);
}

/* What the desktop has to do once. The last such order for an element counts. */
static void order(uint32_t op, uint64_t id, const void *data, size_t n) {
    for (size_t at = 0; at < orders.n;) {
        ProcNode old;
        memcpy(&old, orders.p + at, sizeof old);
        size_t size = sizeof old + old.size;
        if (old.op == op && old.id == id) {
            orders.n -= size;
            memmove(orders.p + at, orders.p + at + size, orders.n - at);
        } else {
            at += size;
        }
    }
    const ProcNode node = {op, (uint32_t)n, id};
    put(&orders, &node, sizeof node);
    put(&orders, data, n);
}

/* As in Viva, a value from the library counts unless the user just changed it. A
 * library may give a value only once, so it stays on the page until the desktop had it. */
static int32_t answer_choice(Widget *w, VChoice *c, VChoiceState *out) {
    if (out->size < sizeof *out) return V_INVALID;
    if (c->flags & V_CHOICE_SET_VALUE && !changed(w)) {
        w->value = c->value;
        w->given = WAITING;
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
        w->given = WAITING;
    }
    if (in->flags & V_INPUT_SET_SELECTION) {
        in->flags &= ~V_INPUT_SET_SELECTION;
        s->selection_start = in->selection_start;
        s->selection_end = s->caret = in->selection_end;
        order(V_OP_TEXT_FIELD, w->id, &in->selection_start, 2 * sizeof(uint32_t));
    }
    w->on_submit = in->on_submit;
    w->submit_user = in->submit_user;
    w->on_cancel = in->on_cancel;
    w->cancel_user = in->cancel_user;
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
    case V_OP_POPOVER: *(uint32_t *)out = w->edges ? w->edges : ((const VPopover *)args)->open ? V_OVERLAY_OPEN : 0; break;
    case V_OP_DIALOG: *(uint32_t *)out = w->edges ? w->edges : ((const VDialog *)args)->open ? V_OVERLAY_OPEN : 0; break;
    default: *(uint32_t *)out = w->edges;
    }
    return w->status;
}

static bool put_text(const VStr *s, uint32_t limit) {
    if (!s) {
        put32(&page, PROC_NO_TEXT);
        return true;
    }
    if (s->len > limit || (s->len && !s->data)) return false;
    put32(&page, s->len);
    put(&page, s->data, s->len);
    return true;
}

static int32_t refuse(uint32_t op) {
    if (!unsupported) unsupported = op;
    return V_INVALID;
}

/* Gives the element what was asked for the next one. */
static void attach(uint64_t id, uint64_t kind) {
    if (next.focus) order(V_OP_FOCUS, id, NULL, 0);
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
    uint64_t name = o->kind == PROC_ELEMENT ? next.key : 0;
    uint64_t id = mix(mix(mix(scope.id, op), key), name), kind = mix(mix(scope.kind, op), scope.row ? 0 : mix(key, name));
    if (op == V_OP_FOCUS) {
        VFocus *focus = (VFocus *)copy;
        if (focus->on_focus) return refuse(op);
        next.focus = next.focus || focus->mask & V_FOCUS_REQUEST;
        if (!(focus->mask &= ~V_FOCUS_REQUEST)) return V_OK;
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
    } else if (op == V_OP_POPOVER && !((VPopover *)copy)->open) {
        body.children = NULL;
    } else if (op == V_OP_DIALOG && !((VDialog *)copy)->open) {
        body.children = footer.children = NULL;
    }
    if (o->kind == PROC_ELEMENT) attach(id, kind);
    VStr given;
    ProcRows asked = {0};
    int32_t answered = V_OK;
    if (!out && (proc_is_choice(op) || proc_is_input(op) || op == V_OP_POPOVER || op == V_OP_DIALOG || op == V_OP_SHORTCUT)) return V_INVALID;
    if (op == V_OP_LIST) {
        asked = widget(id, op, key)->state.rows;
    } else if (o->out && (out || op == V_OP_SCROLL)) {
        Widget *w = widget(id, op, key);
        VScroll *scroll = (VScroll *)copy;
        if (op == V_OP_SCROLL && scroll->flags & (V_SCROLL_SET_OFFSET | V_SCROLL_SET_OFFSET_X)) {
            if (scroll->flags & V_SCROLL_SET_OFFSET) w->state.scroll.offset = scroll->offset;
            if (scroll->flags & V_SCROLL_SET_OFFSET_X) w->state.scroll.offset_x = scroll->offset_x;
            struct { uint32_t flags; float offset, offset_x; } to = {scroll->flags, scroll->offset, scroll->offset_x};
            order(op, id, &to, sizeof to);
            scroll->flags &= ~(V_SCROLL_SET_OFFSET | V_SCROLL_SET_OFFSET_X);
            scroll->offset = scroll->offset_x = 0;
        }
        if ((op == V_OP_POPOVER || op == V_OP_DIALOG) && w->edges) body.children = footer.children = NULL;
        if (out) {
            answered = answer(w, copy, &text[2], &given, out);
            if (answered != V_OK && op != V_OP_SHORTCUT) return answered;
        }
    }
    if (o->local) {
        const VInput *in = (const VInput *)copy;
        bool submits = proc_is_input(op) && in->on_submit, cancels = proc_is_input(op) && in->on_cancel;
        memset(copy + o->local, 0, o->args - o->local);
        if (submits) ((VInput *)copy)->on_submit = (void *)1;
        if (cancels) ((VInput *)copy)->on_cancel = (void *)1;
    }
    size_t at = begin(op, o->kind == PROC_ELEMENT || o->out ? id : 0, copy, o->args);
    bool good = true;
    for (int i = 0; i < 3 && o->text[i]; i++) good = good && put_text(text[i], proc_text_limit(op));
    for (uint32_t i = 0; options && i < count; i++) good = good && put_text(&options[i], PROC_MAX_TEXT);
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

int32_t proc_page_call(uint64_t ctx, uint32_t op, const void *args, void *out) {
    if (op == V_OP_THEME || op == V_OP_REQUEST_FRAME_IN) return ctx == PROC_PAINT ? paint(op, args, out) : V_WRONG_PHASE;
    if (op == V_OP_CLIPBOARD_SET) {
        const VKey *copy = args;
        if (ctx != PROC_DECLARE) return V_WRONG_PHASE;
        if (copy->size < sizeof *copy || (copy->text && copy->text->len && !copy->text->data)) return V_INVALID;
        if (copy->text && copy->text->len > PROC_MAX_TEXT) return V_LIMIT;
        order(op, 0, copy->text ? copy->text->data : NULL, copy->text ? copy->text->len : 0);
        return V_OK;
    }
    const ProcOp *o = proc_op(op);
    if (!o || o->kind == PROC_PART) return refuse(op);
    if ((o->kind == PROC_PAINTS) != (ctx == PROC_PAINT)) return V_WRONG_PHASE;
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
    bool same_page = page_id && same(&page, &sent), same_picture = picture_id && same(&drawings, &shown);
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
        if (w[i].given == WAITING) w[i].given = page_id;
    const ProcPage head = {page_id, picture_id, seen_sent = seen, (uint32_t)orders.n, same_page ? 0 : (uint32_t)page.n};
    put(&orders, page.p, head.calls);
    if (!same_picture) put(&orders, drawings.p, drawings.n);
    proc_message(PROC_PAGE, 0, &head, sizeof head, orders.p, orders.n);
    taken = false;
    orders.n = 0;
    trim(&orders);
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

static void take_event(const ProcNode *node, const uint8_t *p) {
    Widget *w = find(node->id);
    uint32_t action;
    if (!w || !proc_is_input(w->op) || node->size < sizeof action) return;
    memcpy(&action, p, sizeof action);
    VOnEdit edit = NULL;
    void *user = action == V_EDIT_SUBMIT ? w->submit_user : w->cancel_user;
    memcpy(&edit, action == V_EDIT_SUBMIT ? &w->on_submit : &w->on_cancel, sizeof edit);
    if (!edit) return;
    const VEditEvent event = {sizeof event, w->key, action, 0, {(const char *)p + sizeof action, node->size - (uint32_t)sizeof action, 0}};
    edit(OWNER, GENERATION, &event, user);
}

void proc_page_seen(const ProcHeader *h, const uint8_t *p) {
    ProcSeen head;
    uint32_t at = sizeof head, n = h->size;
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
        take_event(&node, p + at);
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
    proc_reply(h->id, 0, NULL, 0, NULL, 0);
}
