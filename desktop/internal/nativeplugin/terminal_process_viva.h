#ifndef LITHE_TERMINAL_PROCESS_VIVA_H
#define LITHE_TERMINAL_PROCESS_VIVA_H

#include <stdint.h>

/* The part of the pinned capi/viva.h that a terminal's canvas needs, because the
 * package cannot include a header of another module. testdata/terminal_process_layout.c
 * compares every type and number with the real header. */
enum {
    V_OK = 0, V_INVALID = 1, V_STALE = 2, V_WRONG_THREAD = 3, V_LIMIT = 4, V_WRONG_PHASE = 9,
    V_MAJOR = 1, V_MINOR = 1, V_BUILD = 2,

    V_OP_COLUMN = 1, V_OP_ROW = 2, V_OP_LAYOUT = 6, V_OP_IMAGE_REGISTER = 35, V_OP_IMAGE_RELEASE = 37,
    V_OP_STACK = 41, V_OP_SLOT = 42, V_OP_CONTROL = 66, V_OP_DRAW = 192, V_OP_PAINT_RECT = 193,
    V_OP_PAINT_IMAGE = 197, V_OP_PAINT_CLIP = 281, V_OP_PAINT_UNCLIP = 282, V_OP_MONO_CELL_SIZE = 284,
    V_OP_REQUEST_FRAME_IN = 285, V_OP_PAINT_GRID = 301,

    V_STATE_FOCUSED = 4, V_PAINT_HAS_CLOCK = 2, V_CLIP_ROUNDED = 1, V_IMAGE_BYTES = 0,
    V_GRID_MAX_LINES = 4096, V_GRID_MAX_RUNS = 32768
};

typedef struct { const char *data; uint32_t len, reserved; } VStr;
typedef struct { uint8_t r, g, b, a; uint32_t token; } VColor;

typedef int32_t (*VCall)(uint64_t ctx, uint32_t op, const void *args, void *out);
typedef struct {
    uint32_t major, minor, size, build;
    uint64_t features;
    int32_t (*draw)(uint64_t ctx, void *instance);
    int32_t (*stop)(void *instance);
    int32_t (*destroy)(void *instance);
} VPlugin;
typedef int32_t (*VOpen)(VCall call, uint64_t abi, uint64_t owner, uint64_t generation, const VPlugin **out, void **instance);

typedef struct { uint32_t size, key; float grow, gap; int32_t (*children)(uint64_t ctx, void *user); void *user; } VBox;
typedef struct { uint32_t size, state; float width, height, opacity; uint32_t flags; int64_t now; } VPaintInfo;
typedef struct {
    uint32_t size, reserved;
    int32_t (*paint)(uint64_t ctx, uint64_t owner, uint64_t generation, const VPaintInfo *info, void *user);
    void *user;
    uint64_t owner, generation;
} VDraw;
typedef struct { uint32_t size, reserved; float x, y, width, height; VColor color; } VRect;
typedef struct { uint32_t size, flags; float x, y, width, height, radius; uint32_t reserved; } VClip;
typedef struct { uint32_t size, reserved; uint64_t handle; float x, y, width, height; } VImage;
typedef struct { uint32_t size, kind; const VStr *data; } VImageRegister;
typedef struct { uint32_t size, reserved; uint64_t handle; } VImageRelease;
typedef struct { uint32_t size, face; float font_size; uint32_t reserved; } VCellArgs;
typedef struct { uint32_t size, reserved; float width, height; } VCell;
typedef struct { uint32_t size, reserved; int64_t delay; } VFrameIn;
typedef struct { uint32_t column, bytes, cells, flags; VColor color; float weight; } VGridRun;
typedef struct { uint64_t item; float x, y, width, height; VStr text; const VGridRun *runs; uint32_t run_count, reserved; } VGridLine;
typedef struct { uint32_t size, line_count; const VGridLine *lines; float font_size, cell_width; uint32_t face, reserved; } VGrid;

typedef struct { uint32_t size, key, modifiers, flags; VStr text, typed; } VKeyEvent;
typedef struct {
    uint32_t size, kind, button, modifiers, flags, click_count;
    int32_t pointer_id;
    uint32_t device;
    float x, y, screen_x, screen_y, viewport_width, viewport_height;
    uint32_t reserved, reserved2;
} VPointerEvent;
typedef struct {
    uint32_t size, phase, modifiers, flags;
    float x, y, delta_x, delta_y, pages, viewport_width, viewport_height;
    uint32_t reserved;
} VScrollEvent;
typedef struct {
    uint32_t size, kind, command, flags;
    VStr text;
    uint32_t selection_start, selection_end, marked_start, marked_end, replacement_start, replacement_end, reserved, reserved2;
} VTextEvent;
typedef struct {
    uint32_t size, flags;
    VStr value;
    uint32_t selection_start, selection_end, composition_start, composition_end, reserved;
} VTextState;
typedef struct {
    uint32_t size, key, role, flags, cursor, reserved;
    const VStr *label;
    int32_t (*on_key)(uint64_t owner, uint64_t generation, const VKeyEvent *event, void *user);
    void *key_user;
    int32_t (*on_pointer)(uint64_t owner, uint64_t generation, const VPointerEvent *event, void *user);
    void *pointer_user;
    int32_t (*on_scroll)(uint64_t owner, uint64_t generation, const VScrollEvent *event, void *user);
    void *scroll_user;
    uint64_t owner, generation;
    uint32_t text_flags, reserved2;
    int32_t (*on_text)(uint64_t owner, uint64_t generation, const VTextEvent *event, VTextState *state, void *user);
    void *text_user;
    int32_t (*on_paste)(uint64_t owner, uint64_t generation, const void *event, void *user);
    void *paste_user;
} VControl;

#endif
