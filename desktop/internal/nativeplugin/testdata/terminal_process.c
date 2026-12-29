/* A small stream terminal for the tests of a terminal in its own process: it shows the
 * last line it was sent, sends what is typed to the shell, and breaks on request. */
#include "viva.h"
#include "lithe_native_terminal.h"
#include <signal.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#ifdef _WIN32
#include <windows.h>
#define wait_forever() Sleep(INFINITE)
#define end_at_once() TerminateProcess(GetCurrentProcess(), 9)
#else
#include <unistd.h>
#define wait_forever() pause()
#define end_at_once() raise(SIGKILL)
#endif

typedef struct {
    VivaCall call;
    uint64_t owner, generation;
    LitheTerminalHostV1 host;
    LitheTerminalStreamV1 stream;
    LitheViewportV1 view;
    char line[256], text[64];
    uint32_t len;
} Term;

static int overflow(volatile char *last) {
    volatile char more[4096];
    more[0] = *last;
    return overflow(more) + more[0];
}

/* The bytes that make the fixture misbehave, from the shell or from the keyboard. */
static void misbehave(char c) {
    if (c == 1) *(volatile char *)1 = 0;
    if (c == 2) abort();
    if (c == 3) for (;;) wait_forever();
    if (c == 4) end_at_once();
    if (c == 5) overflow(&c);
}

static VivaStatus paint(VivaCtx ctx, uint64_t owner, uint64_t generation, const VivaPaintInfo *info, void *user) {
    Term *t = user;
    if (owner != t->owner || generation != t->generation || info->size != sizeof *info || info->width != t->view.width) return VIVA_ERR_INTERNAL;
    VivaPaintRectArgs ground = {.size = sizeof ground, .width = info->width, .height = info->height, .color = {10, 20, 30, 255, 0}};
    VivaStatus rc = viva_paint_rect(t->call, ctx, &ground);
    if (rc != VIVA_OK || !t->len) return rc;
    VivaMonoCellMetricsArgs cell = {.size = sizeof cell, .font_size = 13};
    if ((rc = viva_mono_cell(t->call, ctx, &cell)) != VIVA_OK) return rc;
    VivaGridRun run = {.bytes = t->len, .cells = t->len, .color = {200, 210, 220, 255, 0}};
    VivaGridLine line = {.item = 1, .x = 4, .y = 4, .width = 600, .height = cell.height > 0 ? cell.height : 1,
        .text = {t->line, t->len, 0}, .runs = &run, .run_count = 1};
    VivaPaintGridArgs grid = {.size = sizeof grid, .line_count = 1, .lines = &line, .font_size = 13, .cell_width = cell.width > 0 ? cell.width : 8};
    return viva_paint_grid(t->call, ctx, &grid);
}

static int32_t on_key(uint64_t owner, uint64_t generation, const VivaKeyEvent *e, void *user) {
    Term *t = user;
    uint32_t n = 0;
    if (!e->text.len) return 0;
    misbehave(e->text.data[0]);
    return t->stream.write(t->owner, (const uint8_t *)e->text.data, e->text.len, &n) == LITHE_TERM_OK;
}

static int32_t on_text(uint64_t owner, uint64_t generation, const VivaTextEvent *e, VivaTextState *state, void *user) {
    Term *t = user;
    uint32_t n = 0;
    if (e->text.len >= sizeof t->text) return VIVA_ERR_INVALID_ARG;
    if (e->kind == VIVA_TEXT_EVENT_SET_MARKED) { /* echo the composition as the state */
        memcpy(t->text, e->text.data, e->text.len);
        state->value = (VivaStr){t->text, e->text.len, 0};
        state->flags = VIVA_TEXT_STATE_COMPOSING;
        state->composition_start = 0;
        state->composition_end = state->selection_start = state->selection_end = e->text.len;
        return VIVA_OK;
    }
    return t->stream.write(t->owner, (const uint8_t *)e->text.data, e->text.len, &n);
}

static int32_t on_scroll(uint64_t owner, uint64_t generation, const VivaScrollEvent *e, void *user) {
    return 1;
}

static VivaStatus draw(VivaCtx ctx, void *p) {
    Term *t = p;
    VivaDrawArgs d = {.size = sizeof d, .on_paint = paint, .user = t, .owner = t->owner, .generation = t->generation};
    VivaLayoutArgs layout = {.size = sizeof layout, .mask = VIVA_LAYOUT_WIDTH | VIVA_LAYOUT_HEIGHT | VIVA_LAYOUT_CLIP,
        .width = t->view.width, .height = t->view.height, .clip = 1};
    VivaStatus rc = viva_draw(t->call, ctx, &d);
    if (rc == VIVA_OK) rc = viva_layout(t->call, ctx, &layout);
#ifdef UNSUPPORTED
    if (rc == VIVA_OK) rc = viva_text(t->call, ctx, 1, "text", 4);
#endif
    if (rc != VIVA_OK) return rc;
    const VivaStr label = {"Terminal", 8, 0};
    VivaControlArgs c = {.size = sizeof c, .key = 1, .role = VIVA_ROLE_TERMINAL, .label = &label, .on_key = on_key, .key_user = t,
        .on_text = on_text, .text_user = t, .on_scroll = on_scroll, .scroll_user = t, .owner = t->owner, .generation = t->generation, .text_flags = VIVA_CONTROL_TEXT_NAVIGATION_KEYS};
    uint32_t state = 0;
    return viva_control(t->call, ctx, &c, &state);
}

static VivaStatus stop(void *p) { return VIVA_OK; }
static VivaStatus destroy(void *p) {
    free(p);
    return VIVA_OK;
}

static int32_t start(void *p, const uint8_t *plan, uint32_t len) {
    Term *t = p;
    static const char ready[] = "{\"event\":\"ready\"}";
    return t->host.emit(t->owner, (const uint8_t *)ready, sizeof ready - 1);
}

static int32_t viewport(void *p, const LitheViewportV1 *v) {
    Term *t = p;
    t->view = *v;
    return t->stream.resize(t->owner, v->width / 8, v->height / 20, v->width_px, v->height_px);
}

static int32_t pump(void *p, uint32_t events, uint32_t budget) {
    Term *t = p;
    uint8_t data[4096];
    uint32_t n = 0;
    int32_t rc;
    if (!(events & LITHE_TERM_READABLE)) return LITHE_TERM_OK;
    while ((rc = t->stream.read(t->owner, data, sizeof data, &n)) == LITHE_TERM_OK) {
        for (uint32_t i = 0; i < n; i++) {
            misbehave((char)data[i]);
            if (data[i] == '?') { /* a question of the program: answer it */
                uint32_t sent;
                rc = t->stream.write(t->owner, (const uint8_t *)"answer", 6, &sent);
            } else if (data[i] == '!') {
                char event[32];
                for (int k = 0; k < 100; k++) t->host.emit(t->owner, (const uint8_t *)event, (uint32_t)snprintf(event, sizeof event, "{\"n\":%d}", k));
            } else if (data[i] == '#') { /* show the width, which decides what a program printed */
                t->len += (uint32_t)snprintf(t->line + t->len, sizeof t->line - t->len, "%u;", t->view.width);
            } else if (data[i] == '*') { /* ask Viva for another drawing, as any library may */
                t->len += (uint32_t)snprintf(t->line + t->len, sizeof t->line - t->len, "%d;", (int)viva_request_redraw(t->call, t->owner, t->generation));
            } else if (data[i] == '\n') {
                t->len = 0;
            } else if (t->len < sizeof t->line) {
                t->line[t->len++] = (char)data[i];
            }
        }
    }
    return rc == LITHE_TERM_EOF || rc == LITHE_TERM_LATER ? LITHE_TERM_OK : rc;
}

static int32_t begin_close(void *p, uint32_t reason) { return LITHE_TERM_OK; }
static int32_t configure(void *p, const uint8_t *config, uint32_t len) { return LITHE_TERM_OK; }
static int32_t caret(void *p, LitheTerminalCaretV1 *out) {
    out->x = 4;
    out->y = 5;
    out->width = 8;
    out->height = 20;
    return LITHE_TERM_OK;
}

static int32_t snapshot(void *p, uint8_t *dst, uint32_t cap, uint32_t *n) {
    Term *t = p;
    *n = t->len < cap ? t->len : cap;
    memcpy(dst, t->line, *n);
    return LITHE_TERM_OK;
}
static int32_t prefill(void *p, const uint8_t *text, uint32_t len) {
    Term *t = p;
    if (len > sizeof t->line) return LITHE_TERM_INVALID;
    memcpy(t->line, text, t->len = len);
    return LITHE_TERM_OK;
}

#define TABLE_NAME(sha) lithe_native_terminal_viva_v1_##sha
#define TABLE(sha) TABLE_NAME(sha)
#ifdef OTHER_VIVA
#undef VIVA_BUILD_ID
#define VIVA_BUILD_ID 1u
#endif
VIVA_PLUGIN_EXPORT const VivaPlugin TABLE(TEST_VIVA_SHA256) = {
    VIVA_ABI_MAJOR, VIVA_ABI_MINOR, sizeof(VivaPlugin), VIVA_BUILD_ID, 0, draw, stop, destroy
};

VIVA_PLUGIN_EXPORT VivaStatus viva_plugin_open(VivaCall call, uint64_t abi, uint64_t owner, uint64_t generation,
                                               const VivaPlugin **table, void **instance) {
#ifdef BROKEN_OPEN
    abort();
#endif
    Term *t = calloc(1, sizeof *t);
    if (!t) return VIVA_ERR_INTERNAL;
    t->call = call;
    t->owner = owner;
    t->generation = generation;
    *table = &TABLE(TEST_VIVA_SHA256);
    *instance = t;
    return VIVA_OK;
}

VIVA_PLUGIN_EXPORT int32_t lithe_native_terminal_bind_v1(void *p, const LitheTerminalHostV1 *h, uint32_t capacity, LitheTerminalPluginV1 *out) {
    static const LitheTerminalExtrasV1 extras = {.size = sizeof extras, .abi = 1, .snapshot = snapshot, .prefill = prefill};
    Term *t = p;
    t->host = *h;
    t->stream = *h->stream;
    *out = (LitheTerminalPluginV1){sizeof *out, 1, LITHE_TERM_STREAM | LITHE_TERM_INTERACTIVE | LITHE_TERM_HIDDEN_START | LITHE_TERM_RETAINED_TEXT,
        start, viewport, pump, begin_close, &extras, configure, caret};
    return LITHE_TERM_OK;
}
