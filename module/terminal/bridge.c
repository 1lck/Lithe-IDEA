//go:build mottyplugin

#include "bridge.h"
#include "_cgo_export.h"

static VivaStatus paint_rects(Motty *m, VivaCtx ctx, const PaintOp *ops, uint32_t count) {
    for (uint32_t i = 0; i < count; i++) {
        VivaPaintRectArgs args = {.size=sizeof args, .x=ops[i].x, .y=ops[i].y,
            .width=ops[i].w, .height=ops[i].h, .color=ops[i].color};
        VivaStatus rc = viva_paint_rect(m->call, ctx, &args);
        if (rc != VIVA_OK) return rc;
    }
    return VIVA_OK;
}

static VivaStatus paint_grid(Motty *m, VivaCtx ctx, char *text, const MottyLine *lines, uint32_t rows,
                             const MottySpan *spans, uint32_t runs, MottyFont font) {
    if (rows > 500 || rows > VIVA_GRID_MAX_LINES || runs > VIVA_GRID_MAX_RUNS) return VIVA_ERR_LIMIT;
    if (runs > m->grid_capacity) {
        uint32_t capacity = runs + runs/2;
        VivaGridRun *next = realloc(m->grid_runs, capacity * sizeof *next);
        if (!next) return VIVA_ERR_INTERNAL;
        m->grid_runs = next;
        m->grid_capacity = capacity;
    }
    for (uint32_t i = 0; i < runs; ++i) {
        const MottySpan *s = spans + i;
        m->grid_runs[i] = (VivaGridRun){.column=s->column, .bytes=s->bytes, .cells=s->cells,
            .flags=s->flags, .color=s->color, .weight=s->bold ? font.bold : font.weight};
    }
    // The cell holds the line spacing, so center the font's own line in it.
    VivaMonoCellMetricsArgs mono = {.size=sizeof mono, .font_size=font.size, .mono_face=font.face};
    VivaStatus rc = viva_mono_cell(m->call, ctx, &mono);
    if (rc != VIVA_OK) return rc;
    float height = mono.height > 0 ? mono.height : font.cell_height;
    VivaGridLine batch[rows];
    uint32_t offset = 0;
    for (uint32_t i = 0; i < rows; ++i) {
        const MottyLine *line = lines + i;
        if (line->spans > runs-offset) return VIVA_ERR_INVALID_ARG;
        batch[i] = (VivaGridLine){.item=line->item, .x=line->x,
            .y=line->y + (font.cell_height-height)*0.5f,
            .width=line->width, .height=height, .text={text, line->bytes, 0},
            .runs=m->grid_runs+offset, .run_count=line->spans};
        text += line->bytes;
        offset += line->spans;
    }
    VivaPaintGridArgs args = {.size=sizeof args, .line_count=rows, .lines=batch,
        .font_size=font.size, .cell_width=font.cell_width, .mono_face=font.face};
    return viva_paint_grid(m->call, ctx, &args);
}

static VivaStatus paint_on_ui(Motty *m, VivaCtx ctx, const PaintOp *ops, uint32_t count,
                       char *text, const MottyLine *lines, uint32_t rows,
                       const MottySpan *spans, uint32_t runs, uint32_t before,
                       MottyFont font, int64_t next_ns) {
    if (before > count) return VIVA_ERR_INVALID_ARG;
    VivaStatus rc = paint_rects(m, ctx, ops, before);
    if (rc == VIVA_OK && rows) rc = paint_grid(m, ctx, text, lines, rows, spans, runs, font);
    if (rc == VIVA_OK) rc = paint_rects(m, ctx, ops+before, count-before);
    if (rc != VIVA_OK || next_ns <= 0) return rc;
    VivaRequestFrameArgs frame = {.size=sizeof frame, .delay_ns=next_ns};
    return viva_request_frame_in(m->call, ctx, &frame);
}

VivaStatus paint_layer(Motty *m, VivaCtx ctx, const PaintOp *ops, uint32_t count,
                       char *text, const MottyLine *lines, uint32_t rows,
                       const MottySpan *spans, uint32_t runs, uint32_t before,
                       MottyFont font, int64_t next_ns) {
    return TO_HOST(m, paint_on_ui(m, ctx, ops, count, text, lines, rows, spans, runs,
                                   before, font, next_ns));
}

static int active(Motty *m, uint64_t owner, uint64_t generation) {
    return m && m->handle && m->owner == owner && m->generation == generation;
}

static VivaStatus VIVA_CALL paint(VivaCtx ctx, uint64_t owner, uint64_t generation,
                                  const VivaPaintInfo *info, void *user) {
    PaintLayer *layer = user;
    Motty *m = layer->owner;
    if (!active(m, owner, generation) || !info || info->size != sizeof *info)
        return VIVA_ERR_INVALID_ARG;
    return (int32_t)TO_PLUGIN(m, mottyPaint(m, ctx, info->width, info->height, layer->index,
                                            info->flags, info->now_ns));
}

static int32_t VIVA_CALL key(uint64_t owner, uint64_t generation, const VivaKeyEvent *e, void *user) {
    Motty *m = user;
    if (!active(m, owner, generation) || !e || e->size != sizeof *e) return 0;
    int repeat = 0, release = 0;
#ifdef VIVA_KEY_RELEASE
    repeat = (e->flags & VIVA_KEY_REPEAT) != 0;
    release = (e->flags & VIVA_KEY_RELEASE) != 0;
#endif
    return (int32_t)TO_PLUGIN(m, mottyKey(m, e->key, e->modifiers, e->text, repeat, release));
}

static int32_t VIVA_CALL pointer(uint64_t owner, uint64_t generation, const VivaPointerEvent *e, void *user) {
    Motty *m = user;
    if (!active(m, owner, generation) || !e || e->size != sizeof *e) return 0;
    return (int32_t)TO_PLUGIN(m, mottyPointer(m, e->kind, e->button, e->modifiers, e->flags, e->click_count, e->x, e->y));
}

static int32_t VIVA_CALL scroll(uint64_t owner, uint64_t generation, const VivaScrollEvent *e, void *user) {
    Motty *m = user;
    if (!active(m, owner, generation) || !e || e->size != sizeof *e) return 0;
    return (int32_t)TO_PLUGIN(m, mottyScroll(m, e->modifiers, e->flags, e->x, e->y, e->delta_x, e->delta_y, e->pages));
}

#ifdef VIVA_TEXT_EVENT_INSERT
static int32_t VIVA_CALL text(uint64_t owner, uint64_t generation, const VivaTextEvent *e,
                              VivaTextState *state, void *user) {
    Motty *m = user;
    if (!active(m, owner, generation) || !e || e->size != sizeof *e ||
        !state || state->size != sizeof *state) return VIVA_ERR_INVALID_ARG;
    return (int32_t)TO_PLUGIN(m, mottyText(m, (VivaTextEvent *)e, state));
}
#endif

typedef struct {
    Motty *m;
    VivaLayoutArgs layout;
    uint32_t layers;
    uint32_t cursor;
    uint8_t meta;
} Canvas;

static VivaStatus VIVA_CALL canvas_children(VivaCtx ctx, void *user) {
    Canvas *canvas = user;
    Motty *m = canvas->m;
    // Background and overflow slots lie beneath the one keyboard control.
    for (uint32_t i = 0; i < canvas->layers; ++i) {
        PaintLayer *layer = i ? &m->extra[i-1] : &m->first;
        *layer = (PaintLayer){m, i};
        VivaDrawArgs d = {.size=sizeof d, .on_paint=paint, .user=layer,
            .owner=m->owner, .generation=m->generation};
        VivaStatus rc = viva_draw(m->call, ctx, &d);
        if (rc != VIVA_OK) return rc;
        rc = viva_layout(m->call, ctx, &canvas->layout);
        if (rc != VIVA_OK) return rc;
        if (i+1 == canvas->layers) break;
        rc = viva_slot(m->call, ctx);
        if (rc != VIVA_OK) return rc;
    }
    const VivaStr label = {"Terminal", 8, 0};
    VivaControlArgs a = {.size=sizeof a, .key=1, .role=VIVA_ROLE_TERMINAL,
        .cursor=canvas->cursor, .label=&label,
        .on_key=key, .key_user=m,
        .on_pointer=pointer, .pointer_user=m,
        .on_scroll=scroll, .scroll_user=m,
        .owner=m->owner, .generation=m->generation};
#ifdef VIVA_TEXT_EVENT_INSERT
    a.on_text = text;
    a.text_user = m;
    a.text_flags = VIVA_CONTROL_TEXT_NAVIGATION_KEYS;
    if (canvas->meta) a.text_flags |= VIVA_CONTROL_TEXT_ALT_SENDS_ESCAPE;
#endif
    uint32_t state = 0;
    return viva_control(m->call, ctx, &a, &state);
}

static VivaStatus declare_on_ui(Motty *m, VivaCtx ctx, float width, float height, uint32_t layers,
                                uint32_t cursor, uint8_t meta) {
    Canvas canvas = {.m=m, .layers=layers, .cursor=cursor, .meta=meta, .layout={.size=sizeof(VivaLayoutArgs),
        .width=width, .height=height, .clip=1,
        .mask=VIVA_LAYOUT_WIDTH | VIVA_LAYOUT_HEIGHT | VIVA_LAYOUT_CLIP}};
    if (layers == 1) return canvas_children(ctx, &canvas);
    // At most two strips per row, for at most 500 rows. Paint cookies must
    // stay at stable addresses for the lifetime of any retained declaration.
    if (!layers || layers > 1000) return VIVA_ERR_LIMIT;
    if (!m->extra) {
        m->extra = calloc(999, sizeof *m->extra);
        if (!m->extra) return VIVA_ERR_INTERNAL;
    }
    VivaStatus rc = viva_layout(m->call, ctx, &canvas.layout);
    if (rc != VIVA_OK) return rc;
    return viva_stack(m->call, ctx, 2, 0, 0, canvas_children, &canvas);
}

VivaStatus declare_canvas(Motty *m, VivaCtx ctx, float width, float height, uint32_t layers,
                          uint32_t cursor, uint8_t meta) {
    return TO_HOST(m, declare_on_ui(m, ctx, width, height, layers, cursor, meta));
}

static VivaStatus VIVA_CALL draw(VivaCtx ctx, void *p) {
    Motty *m = p;
    if (!m || !m->handle) return VIVA_ERR_NOT_ACTIVE;
    if (m->is_settings) return (VivaStatus)TO_PLUGIN(m, mottySettingsDraw(m, ctx));
    return (VivaStatus)TO_PLUGIN(m, mottyDraw(m, ctx));
}

static VivaStatus VIVA_CALL stop(void *p) {
    Motty *m = p;
    if (m && m->handle) {
        if (m->is_settings) {
            (void)TO_PLUGIN(m, (mottySettingsStop(m), 0));
        } else {
            (void)TO_PLUGIN(m, (mottyStop(m), 0));
        }
        m->handle = 0;
    }
    return VIVA_OK;
}

static VivaStatus VIVA_CALL destroy(void *p) {
    stop(p);
#if MOTTY_RELAY
    if (p) relay_destroy(((Motty *)p)->relay);
#endif
    if (p) free(((Motty *)p)->grid_runs);
    if (p) free(((Motty *)p)->extra);
    free(p);
    return VIVA_OK;
}

#define TERMINAL_VIVA_TABLE lithe_native_terminal_viva_v1_2d2aecb2bae0d71a8657feda4a51298832290fc41cacc7e893e793ed0fddfd13
VIVA_PLUGIN_EXPORT const VivaPlugin TERMINAL_VIVA_TABLE = {VIVA_ABI_MAJOR, VIVA_ABI_MINOR, sizeof(VivaPlugin),
    VIVA_BUILD_ID, 0, draw, stop, destroy};

VIVA_PLUGIN_EXPORT VivaStatus VIVA_CALL viva_plugin_open(VivaCall call, uint64_t abi,
        uint64_t owner, uint64_t generation, const VivaPlugin **out, void **instance) {
    if (!call || !owner || !out || !instance) return VIVA_ERR_INVALID_ARG;
    if ((abi & 0xffff) != VIVA_ABI_MAJOR || ((abi >> 16) & 0xffff) != VIVA_ABI_MINOR ||
        ((abi >> 32) & 0xffff) != VIVA_BUILD_ID) return VIVA_ERR_INCOMPATIBLE;
    Motty *m = calloc(1, sizeof *m);
    if (!m) return VIVA_ERR_INTERNAL;
#if MOTTY_RELAY
    m->relay = relay_create();
    if (!m->relay) { free(m); return VIVA_ERR_INTERNAL; }
#endif
    m->call = call;
    m->owner = owner;
    m->generation = generation;
    *out = &TERMINAL_VIVA_TABLE;
    *instance = m;
    return VIVA_OK;
}

static int32_t start(void *p, const uint8_t *plan, uint32_t len) {
    return (int32_t)TO_PLUGIN(p, mottyStart(p, (uint8_t *)plan, len));
}
static int32_t configure(void *p, const uint8_t *config, uint32_t len) {
    Motty *m = p;
    if (!m || !m->handle) return LITHE_TERM_GONE;
    if (!config || !len || len > LITHE_TERM_MAX_TEXT) return LITHE_TERM_INVALID;
    return (int32_t)TO_PLUGIN(m, mottyConfigure(m, (uint8_t *)config, len));
}
static int32_t caret(void *p, LitheTerminalCaretV1 *out) {
    Motty *m = p;
    if (!m || !m->handle) return LITHE_TERM_GONE;
    if (!out || out->size < sizeof *out || out->abi != LITHE_TERM_ABI) return LITHE_TERM_INVALID;
    return (int32_t)TO_PLUGIN(m, mottyCaret(m, &out->x, &out->y, &out->width, &out->height));
}
static int32_t viewport(void *p, const LitheViewportV1 *v) {
    if (!v || v->size < sizeof *v || v->abi != LITHE_TERM_ABI) return LITHE_TERM_INVALID;
    return (int32_t)TO_PLUGIN(p, mottyViewport(p, (LitheViewportV1 *)v));
}
static int32_t pump(void *p, uint32_t events, uint32_t budget) {
    return (int32_t)TO_PLUGIN(p, mottyPump(p, events, budget));
}
static int32_t begin_close(void *p, uint32_t reason) {
    (void)reason;
    return (int32_t)TO_PLUGIN(p, mottyClose(p));
}
static int32_t copy_selection(void *p, uint8_t *dst, uint32_t cap, uint32_t *n) {
    return (int32_t)TO_PLUGIN(p, mottyCopy(p, dst, cap, n));
}
static int32_t clear_grid(void *p) { return (int32_t)TO_PLUGIN(p, mottyClear(p)); }
static int32_t snapshot(void *p, uint8_t *dst, uint32_t cap, uint32_t *n) {
    return (int32_t)TO_PLUGIN(p, mottySnapshot(p, dst, cap, n));
}
static int32_t prefill(void *p, const uint8_t *text, uint32_t len) {
    return (int32_t)TO_PLUGIN(p, mottyPrefill(p, (uint8_t *)text, len));
}

VIVA_PLUGIN_EXPORT int32_t lithe_native_terminal_bind_v1(void *p, const LitheTerminalHostV1 *h,
        uint32_t capacity, LitheTerminalPluginV1 *out) {
    static const LitheTerminalExtrasV1 extras = {.size=sizeof extras, .abi=LITHE_TERM_ABI,
        .copy=copy_selection, .clear=clear_grid, .snapshot=snapshot, .prefill=prefill};
    const uint32_t features = LITHE_TERM_STREAM | LITHE_TERM_HIDDEN_START |
        LITHE_TERM_RETAINED_TEXT | LITHE_TERM_CLEAR | LITHE_TERM_COPY
#ifdef VIVA_TEXT_EVENT_INSERT
        | LITHE_TERM_INTERACTIVE
#endif
        ;
    Motty *m = p;
    if (!m || m->handle || !h || h->size < sizeof *h || h->abi != LITHE_TERM_ABI ||
        h->binding != m->owner || !h->wake || !h->emit || !h->selection ||
        !h->selection_len || h->selection_len > LITHE_TERM_MAX_TEXT || h->surface ||
        !h->stream || h->stream->size < sizeof *h->stream || h->stream->abi != LITHE_TERM_ABI ||
        !h->stream->read || !h->stream->write || !h->stream->resize ||
        !out || capacity < sizeof *out) return LITHE_TERM_INVALID;
    if (h->required & ~(features & h->allowed)) return LITHE_TERM_UNSUPPORTED;
    m->handle = TO_PLUGIN(m, mottyBind(m, (uint8_t *)h->selection, h->selection_len));
    if (!m->handle) return LITHE_TERM_UNSUPPORTED;
    m->stream = *h->stream;
    m->wake = h->wake;
    m->emit = h->emit;
    *out = (LitheTerminalPluginV1){sizeof *out, LITHE_TERM_ABI, features,
        start, viewport, pump, begin_close, &extras, configure, caret};
    return LITHE_TERM_OK;
}

static int32_t settings_configure(void *p, const uint8_t *config, uint32_t len) {
    Motty *m = p;
    if (!m || !m->handle || !m->is_settings) return LITHE_TERM_GONE;
    if (!config || !len || len > LITHE_TERM_MAX_TEXT) return LITHE_TERM_INVALID;
    return (int32_t)TO_PLUGIN(m, mottySettingsConfigure(m, (uint8_t *)config, len));
}

VIVA_PLUGIN_EXPORT int32_t lithe_native_terminal_settings_bind_v1(void *p,
        const LitheTerminalSettingsHostV1 *h, uint32_t capacity,
        LitheTerminalSettingsPluginV1 *out) {
    Motty *m = p;
    if (!m || m->handle || !h || h->size < sizeof *h || h->abi != LITHE_TERM_ABI ||
        h->binding != m->owner || !h->update || !out || capacity < sizeof *out) {
        return LITHE_TERM_INVALID;
    }
    m->is_settings = 1;
    m->settings_update = h->update;
    m->handle = TO_PLUGIN(m, mottySettingsBind(m));
    if (!m->handle) {
        m->is_settings = 0;
        m->settings_update = NULL;
        return LITHE_TERM_FAILED;
    }
    *out = (LitheTerminalSettingsPluginV1){sizeof *out, LITHE_TERM_ABI, settings_configure};
    return LITHE_TERM_OK;
}
