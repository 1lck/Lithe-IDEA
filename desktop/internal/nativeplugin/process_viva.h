#ifndef LITHE_PROCESS_VIVA_H
#define LITHE_PROCESS_VIVA_H

#include <stdint.h>

/* The part of the pinned capi/viva.h that the surfaces in a process of their own need,
 * because the package cannot include a header of another module. testdata/terminal_process_layout.c
 * compares every type and number with the real header. */
enum {
    V_OK = 0, V_INVALID = 1, V_STALE = 2, V_WRONG_THREAD = 3, V_LIMIT = 4, V_NOT_ACTIVE = 7, V_WRONG_PHASE = 9,
    V_MAJOR = 1, V_MINOR = 1, V_BUILD = 2, V_FEATURE_REDRAW = 1,

    V_OP_COLUMN = 1, V_OP_ROW = 2, V_OP_LAYOUT = 6, V_OP_IMAGE_REGISTER = 35, V_OP_IMAGE_RELEASE = 37,
    V_OP_STACK = 41, V_OP_SLOT = 42, V_OP_CONTROL = 66, V_OP_DRAW = 192, V_OP_PAINT_RECT = 193,
    V_OP_PAINT_IMAGE = 197, V_OP_PAINT_CLIP = 281, V_OP_PAINT_UNCLIP = 282, V_OP_MONO_CELL_SIZE = 284,
    V_OP_REQUEST_FRAME_IN = 285, V_OP_PAINT_GRID = 301,

    V_OP_TEXT = 3, V_OP_BUTTON = 4, V_OP_REDRAW = 5, V_OP_STYLE = 7, V_OP_PARAGRAPH = 32, V_OP_BUTTON_VARIANT = 34,
    V_OP_SPACER = 38, V_OP_DIVIDER = 39, V_OP_FLOW = 40, V_OP_SCROLL = 96, V_OP_TEXT_FIELD = 128, V_OP_TEXT_AREA = 129,
    V_OP_CHECKBOX = 130, V_OP_SWITCH = 131, V_OP_RADIO_GROUP = 132, V_OP_SELECT = 133, V_OP_COMBOBOX = 134,
    V_OP_TOOLTIP = 160, V_OP_POPOVER = 164,

    V_OP_ICON = 33, V_OP_KEY = 64, V_OP_FOCUS = 65, V_OP_LIST = 99, V_OP_CLIPBOARD_SET = 135, V_OP_DIALOG = 165, V_OP_SHORTCUT = 166,
    V_OP_PAINT_ROUNDED = 194, V_OP_PAINT_PATH = 195, V_OP_PAINT_TEXT = 196, V_OP_MARKDOWN = 280, V_OP_THEME = 286,

    V_CHOICE_SET_VALUE = 4, V_CHOICE_CHANGED = 2, V_CHOICE_CHECKED = 4, V_INPUT_SET_SELECTION = 8, V_INPUT_CHANGED = 4,
    V_INPUT_SUBMITTED = 8, V_OVERLAY_OPEN = 1, V_OVERLAY_DISMISSED = 2, V_SCROLL_SET_OFFSET = 8, V_SCROLL_SET_OFFSET_X = 16,
    V_LAYOUT_WIDTH = 1, V_LAYOUT_HEIGHT = 2, V_FOCUS_REQUEST = 1, V_FOCUS_AUTO = 2, V_SHORTCUT_TRIGGERED = 1,
    V_MARKDOWN_LINK_CLICKED = 1, V_MARKDOWN_MAX_SOURCE = 256 << 10, V_PATH_MAX_COMMANDS = 512, V_EDIT_SUBMIT = 1, V_EDIT_CANCEL = 2,
    V_COLORS = 24,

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

typedef int32_t (*VChildren)(uint64_t ctx, void *user);
typedef struct { uint32_t size, key; const VStr *text; } VText; /* also VivaButtonArgs, and VivaTooltipArgs with its side as key */
typedef struct { uint32_t size, reserved; } VLeaf;
typedef struct { uint32_t size, reserved; uint64_t owner, generation; } VRedraw;
typedef struct {
    uint32_t size, mask;
    float width, height, min_width, max_width, min_height, max_height, basis, grow, shrink, gap, pad_top, pad_right, pad_bottom, pad_left;
    uint32_t items, justify, self, clip;
} VLayout;
typedef struct { uint32_t size, mask; VColor background, foreground, border_color; float border_width, radius; } VStyle;
typedef struct { uint32_t size, mask, key; int32_t max_lines; const VStr *text; float font_size, weight; VColor color; } VParagraph;
typedef struct { uint32_t size, key, variant, padding; const VStr *label; } VButton;
typedef struct {
    uint32_t size, key, flags, direction;
    float grow, gap, offset, offset_x;
    VChildren children;
    void *user;
} VScroll;
typedef struct { uint32_t size, flags; float offset, offset_x, content, viewport, content_width, viewport_width; } VScrollState;
typedef struct {
    uint32_t size, key, anchor_key, flags, side, align, open;
    float offset, align_offset, width, padding, margin, title_weight;
    uint32_t reserved;
    const VStr *title, *description;
    VChildren body;
    void *user;
} VPopover;
typedef struct {
    uint32_t size, key, flags;
    int32_t value;
    const VStr *label, *placeholder, *options;
    uint32_t count, reserved;
    uint64_t owner, generation;
} VChoice;
typedef struct { uint32_t size, flags; int32_t value; uint32_t reserved; } VChoiceState;
typedef struct {
    uint32_t size, key, flags, reserved;
    const VStr *label, *placeholder, *value;
    uint32_t selection_start, selection_end;
    void *on_submit, *submit_user, *on_cancel, *cancel_user; /* VOnEdit */
    uint64_t owner, generation;
} VInput;
typedef struct {
    uint32_t size, flags;
    VStr value;
    uint32_t selection_start, selection_end, caret, composition_start, composition_end, reserved;
} VInputState;
typedef struct { uint32_t size, key, action, reserved; VStr value; } VEditEvent;
typedef void (*VOnEdit)(uint64_t owner, uint64_t generation, const VEditEvent *event, void *user);

typedef struct { uint32_t kind; float x, y, c1x, c1y, c2x, c2y; } VPathCommand;
typedef struct {
    uint32_t size, key;
    float view_box, view_height, stroke;
    uint32_t cap, join, count;
    const VPathCommand *commands;
} VIcon;
typedef struct { uint32_t size, reserved; const VStr *text; } VKey; /* also VivaClipboardArgs */
typedef struct { uint32_t size, mask, reserved, reserved2; void *on_focus, *user; uint64_t owner, generation; } VFocus;
typedef int32_t (*VRow)(uint64_t ctx, void *user, uint32_t row, uint32_t key);
typedef struct { uint32_t size, key, flags, count; float grow, row_height; uint32_t reserved; VRow row; void *user; } VList;
typedef struct {
    uint32_t size, key, flags, reserved;
    float width, height;
    uint32_t open, reserved2;
    const VStr *title, *description;
    VChildren body;
    void *body_user;
    VChildren footer;
    void *footer_user;
} VDialog;
typedef struct { uint32_t size, key, modifiers, flags; uint64_t owner, generation; const VStr *chord; } VShortcut;
typedef struct { uint32_t size, flags, key; float font_size, line_height; uint32_t reserved; const VStr *source, *label; } VMarkdown;
typedef struct { uint32_t size, flags; VStr clicked_link; } VMarkdownState;
typedef struct { uint32_t size, flags; VColor colors[V_COLORS]; } VTheme;
typedef struct { uint32_t size, reserved; float x, y, width, height, radius; VColor color; } VRounded;
typedef struct {
    uint32_t size, count, flags, fill_rule, cap, join;
    float x, y, width, height, view_box, view_height, stroke_width;
    VColor fill, stroke;
    const VPathCommand *commands;
} VPath;
typedef struct {
    uint32_t size, align;
    float x, y, width, height, font_size, weight;
    const VStr *text;
    VColor color;
} VPaintText;

#endif
