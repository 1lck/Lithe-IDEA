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
    VivaGridRun *grid_runs; // reusable scalar scratch, never holds Go pointers
    uint32_t grid_capacity;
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

// meta makes the Option key send Escape instead of composing characters.
VivaStatus declare_canvas(Motty *m, VivaCtx ctx, float width, float height, uint32_t layers,
                          uint32_t cursor, uint8_t meta);

typedef struct {
    float x, y, w, h;
    VivaColor color;
} PaintOp;

// Pointer-free descriptors. Only the C callback stack builds the borrowed
// pointers into Go's concatenated bytes, never the persistent Motty object.
typedef struct {
    uint64_t item;
    float x, y, width;
    uint32_t bytes, spans;
} MottyLine;
typedef struct {
    uint16_t column, bytes, cells;
    uint8_t flags, bold;
    VivaColor color;
} MottySpan;
typedef struct {
    uint32_t face; // the host's Viva mono face
    float size, weight, bold, cell_width, cell_height;
} MottyFont;

// paint_layer draws the first `before` rectangles, the grid and the remaining
// rectangles, then asks for another frame in next_ns unless that is 0.
VivaStatus paint_layer(Motty *m, VivaCtx ctx, const PaintOp *ops, uint32_t count,
                       char *text, const MottyLine *lines, uint32_t rows,
                       const MottySpan *spans, uint32_t runs, uint32_t before,
                       MottyFont font, int64_t next_ns);

typedef struct {
    uint32_t offset, len;
} SettingsSpan;

typedef struct {
    SettingsSpan font_title, font_help, font_family, font_size, font_weight, font_weight_help;
    SettingsSpan font_spacing, font_ligatures, font_ligatures_help, font_previous, font_next;
    SettingsSpan weight_text;
    uint32_t family_count, size_count, spacing_count;
    int32_t family_index, size_index, spacing_index;
    uint8_t fonts_loaded, font_has_previous, font_has_next, ligatures_on, weight_sync;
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
    uint8_t family_changed, size_changed, spacing_changed, ligatures_changed, ligatures_on;
    int32_t family_index, size_index, spacing_index, font_page_delta;
    uint8_t weight_changed, weight_focused, weight_submitted;
    char weight[16];
    uint32_t weight_len;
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
                            const SettingsSpan *options, uint32_t option_count, uint32_t shell_count,
                            SettingsEvents *events, char *text_out, uint32_t text_cap,
                            uint32_t *text_len);
#endif
