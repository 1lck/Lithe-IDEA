#ifndef MOTTY_BRIDGE_H
#define MOTTY_BRIDGE_H

#include <stdlib.h>
#include "relay.h"
#include <motty_abi/viva.h>
#include <motty_abi/lithe_native_terminal.h>

#if VIVA_ABI_MAJOR != 1 || VIVA_ABI_MINOR != 1 || VIVA_BUILD_ID != 2 || \
    !defined(VIVA_TEXT_EVENT_INSERT) || !defined(VIVA_OP_PAINT_GRID)
#error "Motty requires Viva #147 ABI 1.1 build 2 (text + grid)"
#endif
_Static_assert(LITHE_TERM_ABI == 1, "Motty requires desktop terminal ABI 1");

// C-owned callback cookie. The integer handle is the only reference to Go
// state. Never retain the host's selection, table addresses or a draw context.
typedef struct Motty Motty;
typedef struct {
    Motty *owner;
    uint32_t index;
} PaintLayer;

struct Motty {
#if MOTTY_RELAY
    Relay *relay;
#endif
    VivaCall call;
    uint64_t owner, generation;
    uintptr_t handle;
    LitheTerminalStreamV1 stream;
    int32_t (*wake)(uint64_t);
    int32_t (*emit)(uint64_t, const uint8_t *, uint32_t);
    uint8_t is_settings;
    uint32_t settings_help_key;
    int32_t (*settings_update)(uint64_t, const uint8_t *, uint32_t);
    PaintLayer first, *extra;
#ifdef VIVA_OP_PAINT_GRID
    VivaGridRun *grid_runs; // reusable scalar scratch, never holds Go pointers
    uint32_t grid_capacity;
#endif
};

static inline int32_t host_read(Motty *m, uint8_t *p, uint32_t len, uint32_t *n) {
    return TO_HOST(m, m->stream.read(m->owner, p, len, n));
}
static inline int32_t host_write(Motty *m, uint8_t *p, uint32_t len, uint32_t *n) {
    return TO_HOST(m, m->stream.write(m->owner, p, len, n));
}
static inline int32_t host_resize(Motty *m, uint32_t cols, uint32_t rows, uint32_t w, uint32_t h) {
    return TO_HOST(m, m->stream.resize(m->owner, cols, rows, w, h));
}
static inline void host_wake(Motty *m) { (void)TO_HOST(m, m->wake(m->owner)); }
static inline void host_emit(Motty *m, uint8_t *p, uint32_t len) { (void)TO_HOST(m, m->emit(m->owner, p, len)); }
static inline int32_t host_settings_update(Motty *m, uint8_t *p, uint32_t len) {
    return TO_HOST(m, m->settings_update(m->owner, p, len));
}

// The text span is borrowed synchronously. Build the nested pointers here,
// rather than passing a Go object containing a pointer into the Go heap.
static inline VivaStatus paint_text(Motty *m, VivaCtx ctx, float x, float y, float w,
                                    float h, float weight, VivaColor color, char *p, uint32_t n) {
    VivaStr str = {p, n, 0};
    VivaPaintTextArgs args = {.size=sizeof args, .x=x, .y=y, .width=w, .height=h,
        .font_size=15, .weight=weight, .text=&str, .color=color};
    return viva_paint_text(m->call, ctx, &args);
}
static inline VivaStatus paint_rect(Motty *m, VivaCtx ctx, float x, float y, float w,
                                    float h, VivaColor color) {
    VivaPaintRectArgs args = {.size=sizeof args, .x=x, .y=y, .width=w, .height=h, .color=color};
    return viva_paint_rect(m->call, ctx, &args);
}
VivaStatus declare_canvas(Motty *m, VivaCtx ctx, float width, float height, uint32_t layers, uint32_t cursor);

// All offsets are into the separate, synchronously borrowed text buffer.
typedef struct {
    float x, y, w, h, weight;
    VivaColor color;
    uint32_t offset, len;
} PaintOp;

#ifdef VIVA_OP_PAINT_GRID
#define MOTTY_GRID 1
#else
#define MOTTY_GRID 0
#endif

// Pointer-free descriptors. Only the C callback stack builds the borrowed
// pointers into Go's concatenated bytes, never the persistent Motty object.
typedef struct {
    uint64_t item;
    float y, width;
    uint32_t bytes, spans;
} MottyLine;
typedef struct {
    uint16_t column, bytes, cells;
    uint8_t flags, bold;
    VivaColor color;
} MottySpan;

VivaStatus paint_layer(Motty *m, VivaCtx ctx, const PaintOp *ops, uint32_t count,
                       char *text, const MottyLine *lines, uint32_t rows,
                       const MottySpan *spans, uint32_t runs, uint32_t before,
                       float cell_width, float cell_height);

static inline VivaStatus paint_batch(Motty *m, VivaCtx ctx, const PaintOp *ops,
                                     uint32_t count, char *text) {
    for (uint32_t i = 0; i < count; i++) {
        const PaintOp *op = ops + i;
        VivaStatus rc = op->len
            ? paint_text(m, ctx, op->x, op->y, op->w, op->h, op->weight, op->color,
                         text + op->offset, op->len)
            : paint_rect(m, ctx, op->x, op->y, op->w, op->h, op->color);
        if (rc != VIVA_OK) return rc;
    }
    return VIVA_OK;
}

typedef struct {
    uint32_t offset, len;
} SettingsSpan;

typedef struct {
    SettingsSpan title, badge;
    SettingsSpan shell_title, shell_help, shell_label;
    SettingsSpan behavior_title;
    SettingsSpan shell_integration, shell_integration_help;
    SettingsSpan click_move, click_move_help;
    SettingsSpan option_as_meta, option_as_meta_help;
    SettingsSpan ctrl_v_paste, ctrl_v_paste_help;
    SettingsSpan word_wrap, word_wrap_help;
    SettingsSpan scrollback_title, scrollback_help, scrollback_lines;
    SettingsSpan scrollback_less, scrollback_more, scrollback_default, scrollback_text;
    SettingsSpan cursor_title, cursor_help;
    SettingsSpan cursor_shape_label, cursor_shape_opts[3];
    SettingsSpan cursor_thickness_label, cursor_thickness_opts[3];
    VivaColor text_color, muted_color, card_color, line_color, accent_color, badge_color;
    int32_t shell_index;
    int32_t cursor_shape_index;
    int32_t cursor_thickness_index;
    uint8_t shells_loaded;
    uint8_t shell_integration_on;
    uint8_t click_move_on;
    uint8_t option_as_meta_offered;
    uint8_t option_as_meta_on;
    uint8_t ctrl_v_offered;
    uint8_t ctrl_v_on;
    uint8_t word_wrap_on;
    uint8_t scrollback_can_less;
    uint8_t scrollback_can_more;
    uint8_t scrollback_can_default;
    uint8_t scrollback_sync_text;
} SettingsModel;

typedef struct {
    uint8_t shell_changed;
    int32_t shell_index;
    uint8_t shell_integration_changed, shell_integration_on;
    uint8_t click_move_changed, click_move_on;
    uint8_t option_as_meta_changed, option_as_meta_on;
    uint8_t ctrl_v_changed, ctrl_v_on;
    uint8_t word_wrap_changed, word_wrap_on;
    uint8_t scrollback_less_clicked;
    uint8_t scrollback_more_clicked;
    uint8_t scrollback_default_clicked;
    uint8_t scrollback_text_changed;
    uint8_t scrollback_text_submitted;
    uint8_t scrollback_text_focused;
    uint8_t cursor_shape_changed;
    int32_t cursor_shape_index;
    uint8_t cursor_thickness_changed;
    int32_t cursor_thickness_index;
} SettingsEvents;

VivaStatus declare_settings(Motty *m, VivaCtx ctx, const SettingsModel *model,
                            const char *strings, uint32_t strings_len,
                            const SettingsSpan *shell_opts, uint32_t shell_count,
                            SettingsEvents *events, char *text_out, uint32_t text_cap,
                            uint32_t *text_len);
#endif
