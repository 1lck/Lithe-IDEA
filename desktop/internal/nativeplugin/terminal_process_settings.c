//go:build cgo

/* One settings page, drawn in the process. Its library declares controls here as it
 * would in the desktop, but the calls are only written down and answered from what the
 * desktop last reported. The desktop makes them for real in terminal_process_page.c. */
#include "terminal_process_local.h"
#include "lithe_native_terminal.h"

enum { MAX_PASSES = 6 };
#define WAITING UINT32_MAX

/* What Viva would remember about a control. */
typedef struct {
    uint64_t id;
    uint32_t op;
    uint32_t edges; /* what the user did and the library was not told yet */
    uint32_t given; /* the page that has the value the library gave last, WAITING until it is sent, 0 once the user saw it */
    int32_t value;
    bool declared;
    union { VChoiceState choice; VInputState input; VScrollState scroll; uint8_t bytes[PROC_MAX_OUT]; } state;
    Buf text;
} Widget;

static LitheTerminalSettingsPluginV1 settings;
static void *instance;
static Buf page, before, sent, widgets;
static uint32_t page_id, seen, sent_seen, nodes, depth, unsupported;
static uint64_t parent;
static bool dirty, broken;

static uint64_t mix(uint64_t h, uint64_t v) {
    h = (h ^ v) * 0x9e3779b97f4a7c15u;
    return h ^ h >> 32;
}

static size_t widget_count(void) { return widgets.n / sizeof(Widget); }

static Widget *find(uint64_t id) {
    Widget *w = (Widget *)widgets.p;
    for (size_t i = 0; i < widget_count(); i++)
        if (w[i].id == id) return &w[i];
    return NULL;
}

static Widget *widget(uint64_t id, uint32_t op) {
    Widget *w = find(id);
    if (!w) {
        const Widget fresh = {.id = id, .op = op, .value = op == V_OP_SELECT || op == V_OP_COMBOBOX ? -1 : 0};
        put(&widgets, &fresh, sizeof fresh);
        w = find(id);
    }
    w->declared = true;
    return w;
}

static bool is_input(uint32_t op) { return op == V_OP_TEXT_FIELD || op == V_OP_TEXT_AREA; }
static bool is_choice(uint32_t op) { return op >= V_OP_CHECKBOX && op <= V_OP_COMBOBOX; }
static bool changed(const Widget *w) { return w->edges & (is_input(w->op) ? V_INPUT_CHANGED : V_CHOICE_CHANGED); }

static void set_text(Widget *w, const void *data, size_t n) {
    w->text.n = 0;
    put(&w->text, data, n);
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

static int32_t answer_input(Widget *w, const VStr **value, VStr *given, VInputState *out) {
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
    if (is_choice(w->op)) return answer_choice(w, args, out);
    if (is_input(w->op)) return answer_input(w, value, given, out);
    if (w->op == V_OP_SCROLL) {
        VScrollState *s = out;
        if (s->size < sizeof *s) return V_INVALID;
        memcpy(&s->flags, &w->state.scroll.flags, sizeof *s - offsetof(VScrollState, flags));
    } else if (w->op == V_OP_POPOVER) {
        *(uint32_t *)out = w->edges ? w->edges : ((const VPopover *)args)->open ? V_OVERLAY_OPEN : 0;
    } else {
        *(uint32_t *)out = w->edges;
    }
    return V_OK;
}

static bool put_text(const VStr *s) {
    if (!s) {
        put32(&page, PROC_NO_TEXT);
        return true;
    }
    if (s->len > PROC_MAX_TEXT || (s->len && !s->data)) return false;
    put32(&page, s->len);
    put(&page, s->data, s->len);
    return true;
}

static int32_t refuse(uint32_t op) {
    unsupported = op;
    return V_INVALID;
}

static int32_t call(uint64_t ctx, uint32_t op, const void *args, void *out) {
    const ProcOp *o = proc_op(op);
    if (!o) return refuse(op);
    if (*(const uint32_t *)args < o->args) return V_INVALID;
    if (nodes == PROC_MAX_NODES || depth == PROC_MAX_DEPTH) return V_LIMIT;
    nodes++;
    _Alignas(8) uint8_t copy[PROC_MAX_ARGS] = {0};
    uint32_t *word = (uint32_t *)copy; /* size, key, mostly flags */
    memcpy(copy, args, o->args);
    word[0] = o->args;
    if (word[2] & o->refused) return refuse(op);
    if (is_input(op) && (((VInput *)copy)->on_submit || ((VInput *)copy)->on_cancel)) return refuse(op);
    if (op == V_OP_BUTTON_VARIANT) ((VButton *)copy)->padding = 0;

    uint64_t owner[2] = {OWNER, GENERATION};
    struct { VChildren children; void *user; } body = {0};
    const VStr *text[3] = {0}, *options = NULL;
    if (o->owner) memcpy(owner, copy + o->owner, sizeof owner);
    if (owner[0] != OWNER || owner[1] != GENERATION) return V_STALE;
    if (o->children) memcpy(&body, copy + o->children, sizeof body);
    for (int i = 0; i < 3 && o->text[i]; i++) {
        memcpy(&text[i], copy + o->text[i], sizeof *text);
        memset(copy + o->text[i], 0, sizeof *text);
    }
    uint32_t count = o->options ? *(uint32_t *)(copy + o->count) : 0;
    if (o->options) {
        memcpy(&options, copy + o->options, sizeof options);
        memset(copy + o->options, 0, sizeof options);
    }
    if (count > PROC_MAX_OPTIONS) return V_LIMIT;
    if (count && !options) return V_INVALID;
    if (o->local) memset(copy + o->local, 0, o->args - o->local);

    uint64_t outer = parent, id = mix(mix(outer, op), word[1]);
    if (op == V_OP_POPOVER && !((VPopover *)copy)->open) body.children = NULL;
    VStr given;
    if (!out && (is_choice(op) || is_input(op) || op == V_OP_POPOVER)) return V_INVALID;
    if (o->out && out) {
        Widget *w = widget(id, op);
        if (op == V_OP_POPOVER && w->edges) body.children = NULL;
        int32_t rc = answer(w, copy, &text[2], &given, out);
        if (rc != V_OK) return rc;
    }
    size_t at = page.n;
    ProcNode node = {op, 0, id};
    put(&page, &node, sizeof node);
    put(&page, copy, o->args);
    bool good = true;
    for (int i = 0; i < 3 && o->text[i]; i++) good = good && put_text(text[i]);
    for (uint32_t i = 0; i < count; i++) good = good && put_text(&options[i]);
    if (!good || page.n > PROC_MAX_PAGE) {
        page.n = at;
        return good ? V_LIMIT : V_INVALID;
    }
    int32_t rc = V_OK;
    if (body.children) {
        parent = id;
        depth++;
        rc = body.children(ctx, body.user);
        depth--;
        parent = outer;
    }
    node.size = (uint32_t)(page.n - at - sizeof node);
    memcpy(page.p + at, &node, sizeof node);
    return rc;
}

static bool same(const Buf *a, const Buf *b) { return a->n == b->n && (!a->n || !memcmp(a->p, b->p, a->n)); }

/* Tells the library what happened. Whatever it changes because of that shows in the
 * pass after, as it would in the desktop's next frame. */
static void run(void) {
    dirty = false;
    for (int pass = 0; pass < MAX_PASSES && !broken; pass++) {
        Buf last = before;
        before = page;
        page = last;
        page.n = 0;
        nodes = unsupported = 0;
        int32_t rc = proc_draw();
        if (unsupported) proc_fail("used a Viva operation that is not available to a settings page in its own process", (int32_t)unsupported);
        else if (rc != V_OK) proc_fail("could not draw its settings", rc);
        broken = unsupported || rc != V_OK;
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
        if (pass && same(&page, &before)) break;
    }
}

static void show(void) {
    if ((!atomic_exchange(&proc_woken, false) && !dirty) || broken) return;
    run();
    if (broken) return;
    bool unchanged = page_id && same(&page, &sent);
    if (unchanged && seen == sent_seen) return;
    if (!unchanged) {
        page_id++;
        sent.n = 0;
        put(&sent, page.p, page.n);
    }
    Widget *w = (Widget *)widgets.p;
    for (size_t i = 0; i < widget_count(); i++)
        if (w[i].given == WAITING) w[i].given = page_id;
    uint32_t head[] = {page_id, sent_seen = seen};
    proc_message(PROC_PAGE, 0, head, sizeof head, page.p, unchanged ? 0 : page.n);
}

static int64_t turn(void) {
    show();
    /* A page that asks for another drawing in every drawing gets them at a frame's pace. */
    return atomic_load(&proc_woken) ? 16000000 : -1;
}

static void take_widget(const ProcWidget *r, const uint8_t *out, uint32_t on_page) {
    Widget *w = find(r->id);
    const ProcOp *o = w ? proc_op(w->op) : NULL;
    if (!o || r->size != o->out || r->size > sizeof w->state) return; /* it is gone from the page */
    w->edges |= r->edges & o->edges;
    /* This was seen before the value that is on its way, which the user did not change. */
    bool old = on_page < w->given && !changed(w);
    VInputState last = w->state.input;
    memcpy(w->state.bytes, out, r->size);
    if (old) {
        if (is_input(w->op)) {
            last.flags = w->state.input.flags;
            w->state.input = last;
        }
    } else {
        w->given = 0;
        if (is_choice(w->op)) w->value = w->state.choice.value;
        if (is_input(w->op)) set_text(w, out + r->size, r->text);
    }
    if (is_choice(w->op)) w->state.choice.flags &= ~V_CHOICE_CHECKED;
}

static void handle(const ProcHeader *h, const uint8_t *p) {
    uint32_t head[2], n = h->size, at = h->type == PROC_CONFIGURE ? 4 : 8;
    if ((h->type != PROC_CONFIGURE && h->type != PROC_WIDGETS) || n < at) proc_exit(64);
    memcpy(head, p, at);
    if (dirty && !broken) run(); /* one thing after the other */
    int32_t rc = 0;
    if (h->type == PROC_CONFIGURE) {
        rc = settings.configure(instance, p + at, n - at);
    } else while (at < n) {
        ProcWidget r;
        if (n - at < sizeof r) proc_exit(64);
        memcpy(&r, p + at, sizeof r);
        at += sizeof r;
        if (r.size > n - at || r.text > n - at - r.size) proc_exit(64);
        take_widget(&r, p + at, head[1]);
        at += r.size + r.text;
    }
    seen = head[0];
    dirty = true;
    proc_reply(h->id, rc, NULL, 0, NULL, 0);
}

static int32_t host_update(uint64_t binding, const uint8_t *patch, uint32_t len) {
    if (binding != OWNER || !instance) return LITHE_TERM_GONE;
    if (!patch || !len || len > LITHE_TERM_MAX_TEXT) return LITHE_TERM_INVALID;
    while (len && strchr(" \t\r\n", patch[len - 1])) len--;
    while (len && strchr(" \t\r\n", *patch)) patch++, len--;
    if (len < 2 || patch[0] != '{' || patch[len - 1] != '}') return LITHE_TERM_INVALID; /* the desktop checks the rest */
    proc_message(PROC_EVENT, 0, patch, len, NULL, 0);
    return LITHE_TERM_OK;
}

static int32_t open_settings(void *library, void *entry, void *plugin, const uint8_t *p, uint32_t n, uint64_t *features) {
    const LitheTerminalSettingsHostV1 host = {sizeof host, LITHE_TERM_ABI, OWNER, host_update};
    int32_t (*bind)(void *, const LitheTerminalSettingsHostV1 *, uint32_t, LitheTerminalSettingsPluginV1 *) = entry;
    LitheTerminalSettingsPluginV1 table = {0};
    if (bind(plugin, &host, sizeof table, &table) != LITHE_TERM_OK) return PROC_REFUSED;
    if (table.size != sizeof table || table.abi != LITHE_TERM_ABI || !table.configure) return PROC_BAD_TABLE;
    settings = table;
    instance = plugin;
    return 0;
}

const ProcSurface proc_terminal_settings = {"lithe_native_terminal_settings_bind_v1", open_settings, call, handle, turn, NULL};
