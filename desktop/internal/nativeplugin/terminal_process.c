//go:build darwin && cgo

/* One terminal's library, alone in a process. The constructor at the end takes this
 * process over before Go starts, so it costs neither a Go runtime nor a second
 * executable to sign and ship. Everything runs on the main thread, which is the UI
 * thread the library's contract asks for; the library may wake and emit from others. */
#include "terminal_process.h"
#include "lithe_native_terminal.h"
#include "terminal_process_viva.h"

#include <dlfcn.h>
#include <errno.h>
#include <math.h>
#include <poll.h>
#include <pthread.h>
#include <pthread/qos.h>
#include <signal.h>
#include <stdatomic.h>
#include <stdbool.h>
#include <stdlib.h>
#include <string.h>
#include <sys/event.h>
#include <sys/mman.h>
#include <sys/socket.h>
#include <sys/stat.h>
#include <sys/uio.h>
#include <time.h>
#include <unistd.h>

enum { OWNER = 1, GENERATION = 1, DECLARE = 1, PAINT = 2, BUDGET_US = 2000, CELLS = 8, MAX_CLIPS = 64, MAX_LAYERS = 4096 };

typedef struct { uint8_t *p; size_t n, cap; } Buf;

static pthread_mutex_t sending = PTHREAD_MUTEX_INITIALIZER;
static int wake_pipe[2] = {-1, -1};
static atomic_bool bound, woken;

static const VPlugin *viva;
static void *instance;
static LitheTerminalPluginV1 terminal;
static LitheTerminalExtrasV1 extras;

static Buf incoming, output, replies, frame, last_frame, layers, text_value;
static size_t output_at;
static uint32_t taken, room = PROC_WRITE_WINDOW, grid[4];
static bool started, closing, ended, end_seen, replaying, resized, stalled, blocked, progressed;
static bool dirty, unshown, waiting_for_cell, failed;
static LitheViewportV1 view;
static uint32_t look, ops, clips, unsupported;
static uint64_t phase, next_image;
static int64_t next_frame;
static bool has_draw, has_control;
static VDraw next_draw;
static VControl control;
static VTextState text_state = {.size = sizeof text_state};
static struct { uint32_t face; float size, width, height; bool known; } cells[CELLS];
static uint32_t cell_at;

static int64_t clock_ns(void) { return (int64_t)clock_gettime_nsec_np(CLOCK_UPTIME_RAW); }

/* A large buffer comes from the system and not from malloc, which would keep the
 * megabytes of every flood of output after it is freed. */
enum { SMALL = 64 << 10 };

static void release(Buf *b) {
    if (b->cap > SMALL) munmap(b->p, b->cap);
    else free(b->p);
}

static void reserve(Buf *b, size_t more) {
    if (b->cap - b->n >= more) return;
    Buf next = {.n = b->n, .cap = b->cap ? b->cap : 4096};
    while (next.cap - next.n < more) next.cap *= 2;
    if (next.cap > SMALL) next.p = mmap(NULL, next.cap, PROT_READ | PROT_WRITE, MAP_PRIVATE | MAP_ANON, -1, 0);
    else next.p = malloc(next.cap);
    if (!next.p || next.p == MAP_FAILED) _exit(70);
    if (b->n) memcpy(next.p, b->p, b->n);
    release(b);
    *b = next;
}

static void put(Buf *b, const void *data, size_t n) {
    if (!n) return;
    reserve(b, n);
    memcpy(b->p + b->n, data, n);
    b->n += n;
}

static void put32(Buf *b, uint32_t v) { put(b, &v, sizeof v); }

/* Keep what an ordinary turn needs and give the rest back. */
static void trim(Buf *b) {
    if (b->n || b->cap <= SMALL) return;
    release(b);
    *b = (Buf){0};
}

/* The desktop always reads, so a blocking send only waits for its reader to catch up.
 * Without a desktop there is nothing left to do. */
static void send_all(struct iovec *part, int parts) {
    pthread_mutex_lock(&sending);
    while (parts) {
        ssize_t n = writev(PROC_SOCKET, part, parts);
        if (n < 0 && errno == EINTR) continue;
        if (n <= 0) _exit(0);
        for (; parts && (size_t)n >= part->iov_len; part++, parts--) n -= (ssize_t)part->iov_len;
        if (parts) {
            part->iov_base = (char *)part->iov_base + n;
            part->iov_len -= (size_t)n;
        }
    }
    pthread_mutex_unlock(&sending);
}

static void message(uint32_t type, int32_t status, const void *a, size_t an, const void *b, size_t bn) {
    ProcHeader h = {type, (uint32_t)(an + bn), 0, status};
    struct iovec part[] = {{&h, sizeof h}, {(void *)a, an}, {(void *)b, bn}};
    send_all(part, bn ? 3 : an ? 2 : 1);
}

static void reply(uint32_t id, int32_t status, const void *a, size_t an, const void *b, size_t bn) {
    if (!id) return;
    ProcHeader h = {PROC_REPLY, (uint32_t)(an + bn), id, status};
    put(&replies, &h, sizeof h);
    put(&replies, a, an);
    put(&replies, b, bn);
}

static void fail(const char *what, int32_t status) {
    if (!failed) message(PROC_FAILED, status, what, strlen(what), NULL, 0);
    failed = true;
}

/* Host callbacks. Only wake and emit may come from a worker. */

static int32_t host_wake(uint64_t binding) {
    if (binding != OWNER || !atomic_load(&bound)) return LITHE_TERM_GONE;
    if (!atomic_exchange(&woken, true) && !pthread_main_np()) (void)!write(wake_pipe[1], "", 1);
    return LITHE_TERM_OK;
}

static int32_t host_emit(uint64_t binding, const uint8_t *event, uint32_t len) {
    if (binding != OWNER || !atomic_load(&bound)) return LITHE_TERM_GONE;
    if (!event || !len || len > LITHE_TERM_MAX_TEXT) return LITHE_TERM_INVALID;
    if (!replaying) message(PROC_EVENT, 0, event, len, NULL, 0);
    return LITHE_TERM_OK;
}

static int32_t host_read(uint64_t binding, uint8_t *dst, uint32_t cap, uint32_t *n) {
    if (!n) return LITHE_TERM_INVALID;
    *n = 0;
    if (binding != OWNER || !pthread_main_np() || !started) return LITHE_TERM_GONE;
    if (!dst || !cap || cap > LITHE_TERM_MAX_TEXT) return LITHE_TERM_INVALID;
    size_t have = output.n - output_at;
    if (!have) {
        if (!ended || replaying) return LITHE_TERM_LATER;
        end_seen = true;
        return LITHE_TERM_EOF;
    }
    if (have > cap) have = cap;
    memcpy(dst, output.p + output_at, have);
    output_at += have;
    if (!replaying) taken += (uint32_t)have;
    progressed = true;
    *n = (uint32_t)have;
    return LITHE_TERM_OK;
}

static int32_t host_write(uint64_t binding, const uint8_t *src, uint32_t len, uint32_t *n) {
    if (!n) return LITHE_TERM_INVALID;
    *n = 0;
    if (binding != OWNER || !pthread_main_np() || !started || closing) return LITHE_TERM_GONE;
    if (!src || !len || len > LITHE_TERM_MAX_TEXT) return LITHE_TERM_INVALID;
    if (replaying) { /* the program behind the shell got this answer long ago */
        *n = len;
        return LITHE_TERM_OK;
    }
    if (!room) {
        blocked = true;
        return LITHE_TERM_LATER;
    }
    if (len > room) len = room;
    room -= len;
    message(PROC_INPUT, 0, src, len, NULL, 0);
    *n = len;
    return LITHE_TERM_OK;
}

static int32_t host_resize(uint64_t binding, uint32_t cols, uint32_t rows, uint32_t width, uint32_t height) {
    if (binding != OWNER || !pthread_main_np() || closing || !atomic_load(&bound)) return LITHE_TERM_GONE;
    if (!cols || !rows || cols > 32767 || rows > 32767 || !width || !height) return LITHE_TERM_INVALID;
    uint32_t size[] = {cols, rows, width, height};
    memcpy(grid, size, sizeof grid);
    resized = replaying; /* the shell went through these sizes already and needs the last one only */
    if (!replaying) message(PROC_RESIZE, 0, grid, sizeof grid, NULL, 0);
    return LITHE_TERM_OK;
}

/* The canvas. Nothing is laid out here: a terminal is one control of the size the
 * desktop gave it, and all its layers start at the control's top left, so they
 * become one list of paint operations. */

static bool in_range(float v, float max) { return v >= 0 && v <= max; }
static bool bounds_valid(float x, float y, float w, float h) {
    return isfinite(x) && isfinite(y) && in_range(w, 1e6f) && in_range(h, 1e6f);
}

static bool add_layer(void) {
    if (!has_draw) return true;
    if (layers.n >= MAX_LAYERS * sizeof next_draw) return false;
    put(&layers, &next_draw, sizeof next_draw);
    has_draw = false;
    return true;
}

static int32_t declare(uint64_t ctx, uint32_t op, const void *args, void *out) {
    switch (op) {
    case V_OP_LAYOUT:
        return V_OK;
    case V_OP_DRAW: {
        const VDraw *d = args;
        if (d->size < sizeof *d || !d->paint || d->owner != OWNER || d->generation != GENERATION || has_draw) return V_INVALID;
        next_draw = *d;
        has_draw = true;
        return V_OK;
    }
    case V_OP_SLOT:
        return add_layer() ? V_OK : V_LIMIT;
    case V_OP_COLUMN:
    case V_OP_ROW:
    case V_OP_STACK: {
        const VBox *b = args;
        if (b->size < sizeof *b) return V_INVALID;
        if (!add_layer()) return V_LIMIT;
        return b->children ? b->children(ctx, b->user) : V_OK;
    }
    case V_OP_CONTROL: {
        const VControl *c = args;
        if (c->size < sizeof *c || !out || c->owner != OWNER || c->generation != GENERATION || c->flags || c->on_paste || has_control)
            return V_INVALID;
        control = *c;
        has_control = true;
        *(uint32_t *)out = view.focused ? V_STATE_FOCUSED : 0;
        return add_layer() ? V_OK : V_LIMIT;
    }
    case V_OP_IMAGE_REGISTER: {
        const VImageRegister *r = args;
        if (r->size < sizeof *r || r->kind != V_IMAGE_BYTES || !r->data || !r->data->data || !r->data->len || !out) return V_INVALID;
        if (r->data->len > 16 << 20) return V_LIMIT;
        uint64_t handle = ++next_image;
        message(PROC_IMAGE, 0, &handle, sizeof handle, r->data->data, r->data->len);
        *(uint64_t *)out = handle;
        return V_OK;
    }
    case V_OP_IMAGE_RELEASE: {
        const VImageRelease *r = args;
        if (r->size < sizeof *r) return V_INVALID;
        message(PROC_IMAGE_GONE, 0, &r->handle, sizeof r->handle, NULL, 0);
        return V_OK;
    }
    }
    unsupported = op;
    return V_INVALID;
}

static int32_t paint_grid(const VGrid *g) {
    if (g->size < sizeof *g || g->reserved || !(g->font_size > 0 && g->font_size <= 512) || !(g->cell_width > 0 && g->cell_width <= 1e6f) ||
        (g->line_count && !g->lines)) return V_INVALID;
    if (g->line_count > V_GRID_MAX_LINES) return V_LIMIT;
    size_t begin = frame.n;
    put32(&frame, PROC_PAINT_GRID);
    put(&frame, &g->font_size, sizeof(float));
    put(&frame, &g->cell_width, sizeof(float));
    put32(&frame, g->face);
    put32(&frame, g->line_count);
    size_t runs_at = frame.n;
    uint32_t runs = 0;
    put32(&frame, 0);
    for (uint32_t i = 0; i < g->line_count; i++) {
        const VGridLine *l = &g->lines[i];
        if (l->text.len > PROC_READ_WINDOW || (l->text.len && !l->text.data) || (l->run_count && !l->runs) ||
            l->run_count > V_GRID_MAX_RUNS - runs || !bounds_valid(l->x, l->y, l->width, l->height)) {
            frame.n = begin;
            return V_INVALID;
        }
        ProcLine line = {l->item, l->x, l->y, l->width, l->height, l->text.len, l->run_count};
        put(&frame, &line, sizeof line);
        put(&frame, l->text.data, l->text.len);
        put(&frame, "\0\0\0", -l->text.len & 3);
        put(&frame, l->runs, l->run_count * sizeof *l->runs);
        runs += l->run_count;
    }
    memcpy(frame.p + runs_at, &runs, sizeof runs);
    ops++;
    return V_OK;
}

static int32_t cell_size(const VCellArgs *a, VCell *out) {
    if (a->size < sizeof *a || a->reserved || !(a->font_size > 0 && a->font_size <= 512) || !out || out->size < sizeof *out) return V_INVALID;
    out->reserved = 0;
    out->width = out->height = 0;
    for (uint32_t i = 0; i < CELLS; i++) {
        if (cells[i].face != a->face || cells[i].size != a->font_size) continue;
        out->width = cells[i].width;
        out->height = cells[i].height;
        waiting_for_cell |= !cells[i].known;
        return V_OK;
    }
    /* Only the desktop can measure a font. Ask, and show this frame once it answered. */
    cells[cell_at].face = a->face;
    cells[cell_at].size = a->font_size;
    cells[cell_at].width = cells[cell_at].height = 0;
    cells[cell_at].known = false;
    cell_at = (cell_at + 1) % CELLS;
    waiting_for_cell = true;
    message(PROC_MEASURE, 0, &a->face, sizeof a->face, &a->font_size, sizeof a->font_size);
    return V_OK;
}

static int32_t paint(uint32_t op, const void *args, void *out) {
    switch (op) {
    case V_OP_PAINT_RECT: {
        const VRect *r = args;
        if (r->size < sizeof *r || r->reserved || r->color.token || !bounds_valid(r->x, r->y, r->width, r->height)) return V_INVALID;
        put32(&frame, PROC_PAINT_RECT);
        put(&frame, &r->x, 4 * sizeof(float) + 4);
        ops++;
        return V_OK;
    }
    case V_OP_PAINT_GRID:
        return paint_grid(args);
    case V_OP_PAINT_CLIP: {
        const VClip *c = args;
        if (c->size < sizeof *c || c->reserved || c->flags & ~V_CLIP_ROUNDED || !bounds_valid(c->x, c->y, c->width, c->height) ||
            !in_range(c->radius, 1e4f)) return V_INVALID;
        if (clips == MAX_CLIPS) return V_LIMIT;
        put32(&frame, PROC_PAINT_CLIP);
        put(&frame, &c->x, 5 * sizeof(float));
        put32(&frame, c->flags);
        clips++;
        ops++;
        return V_OK;
    }
    case V_OP_PAINT_UNCLIP:
        if (!clips) return V_INVALID;
        put32(&frame, PROC_PAINT_UNCLIP);
        clips--;
        ops++;
        return V_OK;
    case V_OP_PAINT_IMAGE: {
        const VImage *i = args;
        if (i->size < sizeof *i || i->reserved || !bounds_valid(i->x, i->y, i->width, i->height)) return V_INVALID;
        put32(&frame, PROC_PAINT_IMAGE);
        put(&frame, &i->handle, sizeof i->handle + 4 * sizeof(float));
        ops++;
        return V_OK;
    }
    case V_OP_MONO_CELL_SIZE:
        return cell_size(args, out);
    case V_OP_REQUEST_FRAME_IN: {
        const VFrameIn *f = args;
        if (f->size < sizeof *f || f->reserved || f->delay < 0 || f->delay > 86400LL * 1000000000) return V_INVALID;
        int64_t at = clock_ns() + (f->delay ? f->delay : 8000000);
        if (!next_frame || at < next_frame) next_frame = at;
        return V_OK;
    }
    }
    unsupported = op;
    return V_INVALID;
}

static int32_t host_call(uint64_t ctx, uint32_t op, const void *args, void *out) {
    if (!pthread_main_np()) return V_WRONG_THREAD;
    if (!phase || ctx != phase) return V_STALE;
    if (!args) return V_INVALID;
    return phase == DECLARE ? declare(ctx, op, args, out) : paint(op, args, out);
}

/* One frame at a time: the next one is drawn once the desktop took this one, so a
 * flood of output costs as many frames as the desktop shows and not more. */
static void draw(void) {
    if (!started || !dirty || !view.visible || replaying || unshown || failed || closing) return;
    dirty = has_draw = has_control = waiting_for_cell = false;
    next_frame = 0;
    ops = clips = unsupported = 0;
    layers.n = frame.n = 0;
    ProcFrame head = {0};
    put(&frame, &head, sizeof head);
    phase = DECLARE;
    int32_t rc = viva->draw(DECLARE, instance);
    phase = PAINT;
    if (rc == V_OK && has_control) {
        head.role = control.role;
        head.cursor = control.cursor;
        head.text_flags = control.text_flags;
        if (control.label && control.label->data && control.label->len <= 4096) {
            head.label_len = control.label->len;
            put(&frame, control.label->data, head.label_len);
            put(&frame, "\0\0\0", -head.label_len & 3);
        }
        VPaintInfo info = {sizeof info, view.focused ? V_STATE_FOCUSED : 0, view.width, view.height, 1, look | V_PAINT_HAS_CLOCK, clock_ns()};
        for (size_t at = 0; at < layers.n; at += sizeof(VDraw)) {
            VDraw layer;
            memcpy(&layer, layers.p + at, sizeof layer);
            /* As in the desktop, a layer that reports an error keeps what it painted. */
            (void)layer.paint(PAINT, OWNER, GENERATION, &info, layer.user);
            for (; clips; clips--, ops++) put32(&frame, PROC_PAINT_UNCLIP);
        }
    }
    phase = 0;
    if (unsupported) return fail("used a Viva operation that is not available to a terminal in its own process", (int32_t)unsupported);
    if (rc != V_OK || !has_control) return fail("could not draw", rc);
    if (waiting_for_cell) return;
    LitheTerminalCaretV1 caret = {.size = sizeof caret, .abi = LITHE_TERM_ABI};
    head.caret_status = terminal.caret ? terminal.caret(instance, &caret) : LITHE_TERM_UNSUPPORTED;
    if (head.caret_status == LITHE_TERM_OK) {
        head.caret_x = caret.x;
        head.caret_y = caret.y;
        head.caret_width = caret.width;
        head.caret_height = caret.height;
    }
    head.ops = ops;
    memcpy(frame.p, &head, sizeof head);
    if (frame.n == last_frame.n && !memcmp(frame.p, last_frame.p, frame.n)) return;
    message(PROC_FRAME, 0, frame.p, frame.n, NULL, 0);
    unshown = true;
    Buf shown = last_frame;
    last_frame = frame;
    frame = shown;
}

/* The stream, in the terms of the desktop's pump: READABLE while there is output the
 * library has not refused, WRITABLE once after a refused write, TICK after a wake. */

static bool readable(void) {
    if (stalled) return false;
    return output.n > output_at || (ended && !end_seen);
}

static bool can_pump(void) {
    return started && !failed && (atomic_load(&woken) || readable() || (blocked && room));
}

static void pump(void) {
    if (!can_pump()) return;
    uint32_t events = 0;
    if (atomic_exchange(&woken, false)) {
        events |= LITHE_TERM_TICK;
        stalled = false;
        dirty = true;
    }
    if (readable()) events |= LITHE_TERM_READABLE;
    if (blocked && room) {
        events |= LITHE_TERM_WRITABLE;
        blocked = false;
    }
    if (events) {
        progressed = false;
        int32_t rc = terminal.pump(instance, events, BUDGET_US);
        if (progressed) dirty = true;
        else if (events & LITHE_TERM_READABLE) stalled = true;
        if (rc != LITHE_TERM_OK && rc != LITHE_TERM_LATER && !(rc == LITHE_TERM_EOF && end_seen)) fail("could not process output", rc);
    }
    /* While output keeps coming the library may never catch up entirely. */
    if (output_at && output_at >= output.n - output_at) {
        memmove(output.p, output.p + output_at, output.n -= output_at);
        output_at = 0;
        trim(&output);
    }
    if (taken >= PROC_READ_WINDOW / 4) {
        message(PROC_TAKEN, 0, &taken, sizeof taken, NULL, 0);
        taken = 0;
    }
}

/* Lets the library finish what arrived. It may parse what it read in a later turn, and
 * says so with a wake, but one that wakes itself all the time is not waited for. */
static void drain(void) {
    for (int idle = 0; idle < 64 && !failed && started && (readable() || atomic_load(&woken)); idle = progressed ? 0 : idle + 1) pump();
}

/* Requests. */

static bool owned(const Dl_info *want, const void *address) {
    Dl_info info;
    return address && dladdr(address, &info) && info.dli_fbase == want->dli_fbase;
}

static bool descriptor_valid(const VPlugin *p) {
    return p && p->major == V_MAJOR && p->minor == V_MINOR && p->size == sizeof *p && p->build == V_BUILD && !p->features &&
        p->draw && p->stop && p->destroy;
}

/* The same checks as terminal_abi.go makes for a library in the desktop. */
static int32_t bind_terminal(int32_t (*bind)(void *, const LitheTerminalHostV1 *, uint32_t, LitheTerminalPluginV1 *),
                             int32_t (*find)(void *), const char *selection, uint32_t len, uint32_t allowed, uint32_t required) {
    static const LitheTerminalStreamV1 stream = {sizeof stream, LITHE_TERM_ABI, host_read, host_write, host_resize};
    LitheTerminalHostV1 host = {.size = sizeof host, .abi = LITHE_TERM_ABI, .binding = OWNER, .selection = (const uint8_t *)selection,
        .selection_len = len, .stream = &stream, .wake = host_wake, .emit = host_emit, .allowed = allowed, .required = required};
    LitheTerminalPluginV1 t = {0};
    if (bind(instance, &host, sizeof t, &t) != LITHE_TERM_OK) return PROC_REFUSED;
    if (t.size != sizeof t) t.configure = NULL, t.caret = NULL;
    if ((t.size != offsetof(LitheTerminalPluginV1, extras) && t.size != offsetof(LitheTerminalPluginV1, configure) && t.size != sizeof t) ||
        t.abi != LITHE_TERM_ABI || !t.start || !t.viewport || !t.pump || !t.begin_close) return PROC_BAD_TABLE;
    const uint32_t ops_mask = LITHE_TERM_FIND | LITHE_TERM_COPY | LITHE_TERM_CLEAR | LITHE_TERM_RETAINED_TEXT;
    const uint32_t known = LITHE_TERM_STREAM | ops_mask | LITHE_TERM_INTERACTIVE | LITHE_TERM_HIDDEN_START;
    uint32_t has = (uint32_t)t.features, needs = (uint32_t)(t.features >> 32);
    if ((has & (LITHE_TERM_STREAM | LITHE_TERM_MANAGED)) != LITHE_TERM_STREAM || needs & ~(has & known)) return PROC_BAD_TABLE;
    if (t.size > offsetof(LitheTerminalPluginV1, extras) && t.extras) {
        if (t.extras->size != sizeof extras || t.extras->abi != LITHE_TERM_ABI) return PROC_BAD_TABLE;
        extras = *t.extras;
    }
    if (has & LITHE_TERM_FIND && find) extras.find = find;
    uint32_t got = (extras.find ? LITHE_TERM_FIND : 0) | (extras.copy ? LITHE_TERM_COPY : 0) | (extras.clear ? LITHE_TERM_CLEAR : 0) |
        (extras.snapshot && extras.prefill ? LITHE_TERM_RETAINED_TEXT : 0);
    if (got != (has & ops_mask) || !extras.snapshot != !extras.prefill) return PROC_BAD_TABLE;
    terminal = t;
    terminal.extras = NULL;
    atomic_store(&bound, true);
    return 0;
}

static int32_t open_terminal(const uint8_t *p, uint32_t n) {
    uint32_t v[6]; /* version, allowed, required, path, symbol, selection */
    if (n < sizeof v) return PROC_UPDATED;
    memcpy(v, p, sizeof v);
    if (v[0] != PROC_VERSION || (uint64_t)v[3] + v[4] + v[5] != n - sizeof v) return PROC_UPDATED;
    char *path = strndup((const char *)p + sizeof v, v[3]), *symbol = strndup((const char *)p + sizeof v + v[3], v[4]);
    if (!path || !symbol) _exit(70);
    void *library = dlopen(path, RTLD_NOW | RTLD_LOCAL | RTLD_FIRST);
    if (!library) return PROC_NOT_LOADED;
    VOpen open = (VOpen)dlsym(library, "viva_plugin_open");
    const VPlugin *descriptor = dlsym(library, symbol);
    int32_t (*bind)(void *, const LitheTerminalHostV1 *, uint32_t, LitheTerminalPluginV1 *) = dlsym(library, "lithe_native_terminal_bind_v1");
    int32_t (*find)(void *) = dlsym(library, "lithe_native_find");
    if (!open || !bind) return PROC_NO_ENTRY;
    Dl_info info;
    if (!descriptor || (uintptr_t)descriptor % _Alignof(VPlugin) || !dladdr(descriptor, &info) || !owned(&info, (const char *)(descriptor + 1) - 1) ||
        !owned(&info, (void *)open) || !owned(&info, (void *)bind) || !descriptor_valid(descriptor)) return PROC_OTHER_VIVA;
    free(path);
    free(symbol);
    uint64_t abi = V_MAJOR | (uint64_t)V_MINOR << 16 | (uint64_t)V_BUILD << 32;
    if (open(host_call, abi, OWNER, GENERATION, &viva, &instance) != V_OK || !instance || !descriptor_valid(viva)) return PROC_REFUSED;
    return bind_terminal(bind, find, (const char *)p + sizeof v + v[3] + v[4], v[5], v[1], v[2]);
}

static uint32_t word(const uint8_t *p, uint32_t n, uint32_t at) {
    uint32_t v = 0;
    if (n >= 4 * (at + 1)) memcpy(&v, p + 4 * at, 4);
    return v;
}

static int32_t set_view(const uint8_t *p, uint32_t n) {
    struct { uint32_t width, height, visible, width_px, height_px, focused; float scale, x, y; } v;
    if (n != sizeof v) return LITHE_TERM_INVALID;
    memcpy(&v, p, sizeof v);
    view = (LitheViewportV1){sizeof view, v.width, v.height, v.visible, LITHE_TERM_ABI, v.width_px, v.height_px, v.focused, v.scale, v.x, v.y};
    dirty = true;
    return terminal.viewport(instance, &view);
}

static bool send_key(const uint8_t *p, uint32_t n) {
    uint32_t v[5];
    if (n < sizeof v || !control.on_key) return false;
    memcpy(v, p, sizeof v);
    if ((uint64_t)v[3] + v[4] != n - sizeof v) return false;
    const char *text = (const char *)p + sizeof v;
    VKeyEvent e = {sizeof e, v[0], v[1], v[2], {v[3] ? text : NULL, v[3], 0}, {v[4] ? text + v[3] : NULL, v[4], 0}};
    return control.on_key(OWNER, GENERATION, &e, control.key_user);
}

static bool send_pointer(const uint8_t *p, uint32_t n) {
    VPointerEvent e = {.size = sizeof e};
    if (n != offsetof(VPointerEvent, reserved) - sizeof e.size || !control.on_pointer) return false;
    memcpy(&e.kind, p, n);
    return control.on_pointer(OWNER, GENERATION, &e, control.pointer_user);
}

static bool send_scroll(const uint8_t *p, uint32_t n) {
    VScrollEvent e = {.size = sizeof e};
    if (n != offsetof(VScrollEvent, reserved) - sizeof e.size || !control.on_scroll) return false;
    memcpy(&e.phase, p, n);
    return control.on_scroll(OWNER, GENERATION, &e, control.scroll_user);
}

/* The editor's state lives here, next to the library that owns it. */
static void send_text(uint32_t id, const uint8_t *p, uint32_t n) {
    uint32_t v[9];
    int32_t rc = V_INVALID;
    if (n >= sizeof v && control.on_text) {
        memcpy(v, p, sizeof v);
        VTextEvent e = {.size = sizeof e, .kind = v[0], .command = v[1], .flags = v[2],
            .text = {n > sizeof v ? (const char *)p + sizeof v : NULL, n - (uint32_t)sizeof v, 0}, .selection_start = v[3], .selection_end = v[4],
            .marked_start = v[5], .marked_end = v[6], .replacement_start = v[7], .replacement_end = v[8]};
        VTextState next = text_state;
        rc = control.on_text(OWNER, GENERATION, &e, &next, control.text_user);
        if (rc == V_OK) {
            Buf value = {0};
            uint32_t len = next.value.data ? next.value.len : 0;
            put(&value, next.value.data, len < 64 << 10 ? len : 64 << 10);
            release(&text_value);
            text_value = value;
            text_state = next;
            text_state.value = (VStr){(const char *)text_value.p, (uint32_t)text_value.n, 0};
        }
        dirty = true;
    }
    uint32_t out[] = {text_state.flags, text_state.selection_start, text_state.selection_end, text_state.composition_start, text_state.composition_end};
    reply(id, rc, out, sizeof out, text_value.p, text_value.n);
}

static void send_output(uint32_t id, int32_t (*get)(void *, uint8_t *, uint32_t, uint32_t *), uint32_t cap) {
    if (!get || !cap || cap > LITHE_TERM_MAX_TEXT) return reply(id, get ? LITHE_TERM_INVALID : LITHE_TERM_UNSUPPORTED, NULL, 0, NULL, 0);
    uint8_t *text = malloc(cap);
    if (!text) _exit(70);
    uint32_t n = 0;
    int32_t rc = get(instance, text, cap, &n);
    if (rc == LITHE_TERM_OK && n > cap) rc = LITHE_TERM_INVALID;
    reply(id, rc, text, rc == LITHE_TERM_OK ? n : 0, NULL, 0);
    free(text);
}

static int32_t act(int32_t (*action)(void *)) {
    int32_t rc = action ? action(instance) : LITHE_TERM_UNSUPPORTED;
    dirty |= rc == LITHE_TERM_OK;
    return rc;
}

static int32_t start(void) {
    started = true;
    dirty = true;
    return terminal.start(instance, (const uint8_t *)"{}", 2);
}

static void set_cell(const uint8_t *p, uint32_t n) {
    struct { uint32_t face; float size, width, height; } c;
    if (n != sizeof c) return;
    memcpy(&c, p, sizeof c);
    for (uint32_t i = 0; i < CELLS; i++) {
        if (cells[i].face != c.face || cells[i].size != c.size) continue;
        cells[i].width = c.width;
        cells[i].height = c.height;
        cells[i].known = dirty = true;
    }
}

static void handle(const ProcHeader *h, const uint8_t *p) {
    uint32_t n = h->size;
    int32_t rc = 0;
    if (h->type == PROC_OPEN) {
        rc = viva ? PROC_REFUSED : open_terminal(p, n);
        return reply(h->id, rc, &terminal.features, sizeof terminal.features, NULL, 0);
    }
    if (!atomic_load(&bound)) return reply(h->id, LITHE_TERM_GONE, NULL, 0, NULL, 0);
    /* What happened after some output must not overtake it now. The desktop does not
     * hold back what it plays again, so this also bounds the output that waits here. */
    if (replaying && (h->type != PROC_OUTPUT || output.n - output_at >= PROC_READ_WINDOW)) drain();
    /* The first frame declares what takes the input. Someone may have typed before it. */
    if (!control.size && h->type >= PROC_KEY && h->type <= PROC_TEXT) draw();
    switch (h->type) {
    case PROC_CONFIGURE:
        rc = terminal.configure ? terminal.configure(instance, p, n) : LITHE_TERM_UNSUPPORTED;
        dirty |= rc == LITHE_TERM_OK;
        break;
    case PROC_VIEWPORT:
        rc = set_view(p, n);
        break;
    case PROC_PREFILL:
        rc = extras.prefill ? extras.prefill(instance, p, n) : LITHE_TERM_UNSUPPORTED;
        break;
    case PROC_START:
        rc = start();
        break;
    case PROC_OUTPUT:
        put(&output, p, n);
        stalled = false;
        return;
    case PROC_OUTPUT_END:
        ended = true;
        stalled = false;
        return;
    case PROC_PASSED_ON:
        room += word(p, n, 0);
        return;
    case PROC_SHOWN:
        unshown = false;
        return;
    case PROC_CELL:
        return set_cell(p, n);
    case PROC_LOOK:
        look = word(p, n, 0);
        dirty = true;
        return;
    case PROC_KEY:
        dirty |= (rc = send_key(p, n));
        break;
    case PROC_POINTER:
        dirty |= (rc = send_pointer(p, n));
        break;
    case PROC_SCROLL:
        dirty |= (rc = send_scroll(p, n));
        break;
    case PROC_TEXT:
        return send_text(h->id, p, n);
    case PROC_COPY:
        return send_output(h->id, extras.copy, word(p, n, 0));
    case PROC_SNAPSHOT:
        /* The desktop asks last when a terminal closes; include what already arrived. */
        for (int64_t until = clock_ns() + 250000000; can_pump() && clock_ns() < until;) pump();
        return send_output(h->id, extras.snapshot, word(p, n, 0));
    case PROC_FIND:
        rc = act(extras.find);
        break;
    case PROC_CLEAR:
        rc = act(extras.clear);
        break;
    case PROC_BEGIN_CLOSE:
        if (!closing) {
            closing = true;
            rc = terminal.begin_close(instance, word(p, n, 0));
        }
        break;
    case PROC_SYNC:
        break;
    case PROC_REPLAY:
        replaying = word(p, n, 0);
        if (!replaying && resized) message(PROC_RESIZE, 0, grid, sizeof grid, NULL, 0);
        resized = stalled = false;
        dirty = true;
        return;
    default:
        _exit(64); /* the desktop does not speak this protocol */
    }
    reply(h->id, rc, NULL, 0, NULL, 0);
}

static void quit(void) {
    alarm(1); /* a library that does not stop must not outlive its terminal */
    if (atomic_load(&bound)) {
        if (!closing) (void)terminal.begin_close(instance, 0);
        atomic_store(&bound, false);
    }
    if (viva && instance) {
        (void)viva->stop(instance);
        (void)viva->destroy(instance);
    }
    _exit(0);
}

/* Handles everything that arrived, so that a key typed into a flood of output waits
 * for one short pump at most. */
static void receive(void) {
    for (;;) {
        reserve(&incoming, 16 << 10);
        ssize_t n = recv(PROC_SOCKET, incoming.p + incoming.n, incoming.cap - incoming.n, MSG_DONTWAIT);
        if (!n) quit();
        if (n < 0) {
            if (errno == EINTR) continue;
            if (errno != EAGAIN) quit();
            break;
        }
        incoming.n += (size_t)n;
        size_t at = 0;
        ProcHeader h;
        while (incoming.n - at >= sizeof h) {
            memcpy(&h, incoming.p + at, sizeof h);
            if (h.size > PROC_MAX_MESSAGE) _exit(64);
            if (incoming.n - at - sizeof h < h.size) {
                reserve(&incoming, h.size);
                break;
            }
            handle(&h, incoming.p + at + sizeof h);
            at += sizeof h + h.size;
        }
        memmove(incoming.p, incoming.p + at, incoming.n -= at);
    }
    trim(&incoming);
}

static void turn(void) {
    pump();
    if (next_frame && view.visible && clock_ns() >= next_frame) {
        next_frame = 0;
        dirty = true;
    }
    draw();
    if (replies.n) {
        struct iovec part = {replies.p, replies.n};
        send_all(&part, 1);
        replies.n = 0;
        trim(&replies);
    }
}

static int until_next_frame(void) {
    if (!next_frame || !view.visible || unshown) return -1;
    int64_t left = next_frame - clock_ns();
    return left <= 0 ? 0 : (int)((left + 999999) / 1000000);
}

/* The socket ends when the desktop does, but a library stuck in a loop never looks. */
static void *watch_desktop(void *desktop) {
    int queue = kqueue();
    struct kevent e;
    EV_SET(&e, (uintptr_t)desktop, EVFILT_PROC, EV_ADD, NOTE_EXIT, 0, NULL);
    while (kevent(queue, &e, 1, &e, 1, NULL) < 0 && errno == EINTR) {}
    _exit(0);
}

/* This is Lithe's executable. If it died from the signal itself, macOS would tell the
 * user that Lithe quit unexpectedly, while Lithe is about to start the terminal again. */
static void crashed(int signal) { _exit(PROC_CRASHED + signal); }

static void catch_crashes(void) {
    static char stack[SIGSTKSZ]; /* the crash may be that the usual one is full */
    const stack_t spare = {.ss_sp = stack, .ss_size = sizeof stack};
    const struct sigaction action = {.sa_handler = crashed, .sa_flags = SA_ONSTACK};
    const int fatal[] = {SIGSEGV, SIGBUS, SIGILL, SIGFPE, SIGTRAP, SIGABRT, SIGSYS};
    sigaltstack(&spare, NULL);
    for (size_t i = 0; i < sizeof fatal / sizeof *fatal; i++) sigaction(fatal[i], &action, NULL);
}

static bool valid_socket(void) {
    struct stat s;
    return !fstat(PROC_SOCKET, &s) && S_ISSOCK(s.st_mode);
}

__attribute__((constructor)) static void lithe_terminal_process(int argc, char **argv) {
    if (argc != 2 || strcmp(argv[1], PROC_ARGUMENT)) return;
    if (!valid_socket() || pipe(wake_pipe)) _exit(64);
    catch_crashes();
    int on = 1;
    setsockopt(PROC_SOCKET, SOL_SOCKET, SO_NOSIGPIPE, &on, sizeof on);
    pthread_set_qos_class_self_np(QOS_CLASS_USER_INTERACTIVE, 0);
    pthread_t watcher;
    pthread_attr_t small;
    pthread_attr_init(&small);
    pthread_attr_setstacksize(&small, 64 << 10);
    pthread_attr_setdetachstate(&small, PTHREAD_CREATE_DETACHED);
    if (pthread_create(&watcher, &small, watch_desktop, (void *)(intptr_t)getppid())) _exit(71);
    struct pollfd wait[] = {{PROC_SOCKET, POLLIN, 0}, {wake_pipe[0], POLLIN, 0}};
    for (;;) {
        /* Work left over from the last turn runs at once, but only after new input. */
        bool more = can_pump() || (dirty && started && view.visible && !replaying && !unshown && !failed && !closing);
        if (poll(wait, 2, more ? 0 : until_next_frame()) < 0 && errno != EINTR) _exit(71);
        if (wait[1].revents) {
            char drop[16];
            (void)!read(wake_pipe[0], drop, sizeof drop);
        }
        receive();
        turn();
    }
}
