/* Compiled by TestTerminalProcessLayout: the subset the terminal process carries must
 * be the pinned viva.h, field by field. */
#include "viva.h"
#include "../terminal_process_viva.h"
#include <stddef.h>

#define SAME(a, b) _Static_assert((a) == (b), #a)
#define TYPE(ours, theirs) SAME(sizeof(ours), sizeof(theirs))
#define FIELD(ours, a, theirs, b) SAME(offsetof(ours, a), offsetof(theirs, b)); SAME(sizeof(((ours *)0)->a), sizeof(((theirs *)0)->b))

SAME(V_INVALID, VIVA_ERR_INVALID_ARG); SAME(V_STALE, VIVA_ERR_STALE_CTX); SAME(V_WRONG_THREAD, VIVA_ERR_WRONG_THREAD);
SAME(V_LIMIT, VIVA_ERR_LIMIT); SAME(V_WRONG_PHASE, VIVA_ERR_WRONG_PHASE);
SAME(V_MAJOR, VIVA_ABI_MAJOR); SAME(V_MINOR, VIVA_ABI_MINOR); SAME(V_BUILD, VIVA_BUILD_ID);
SAME(V_OP_COLUMN, VIVA_OP_COLUMN); SAME(V_OP_ROW, VIVA_OP_ROW); SAME(V_OP_LAYOUT, VIVA_OP_LAYOUT);
SAME(V_OP_IMAGE_REGISTER, VIVA_OP_IMAGE_REGISTER); SAME(V_OP_IMAGE_RELEASE, VIVA_OP_IMAGE_RELEASE);
SAME(V_OP_STACK, VIVA_OP_STACK); SAME(V_OP_SLOT, VIVA_OP_SLOT); SAME(V_OP_CONTROL, VIVA_OP_CONTROL); SAME(V_OP_DRAW, VIVA_OP_DRAW);
SAME(V_OP_PAINT_RECT, VIVA_OP_PAINT_RECT); SAME(V_OP_PAINT_IMAGE, VIVA_OP_PAINT_IMAGE); SAME(V_OP_PAINT_CLIP, VIVA_OP_PAINT_CLIP);
SAME(V_OP_PAINT_UNCLIP, VIVA_OP_PAINT_UNCLIP); SAME(V_OP_MONO_CELL_SIZE, VIVA_OP_MONO_CELL_SIZE);
SAME(V_OP_REQUEST_FRAME_IN, VIVA_OP_REQUEST_FRAME_IN); SAME(V_OP_PAINT_GRID, VIVA_OP_PAINT_GRID);
SAME(V_STATE_FOCUSED, VIVA_STATE_FOCUSED); SAME(V_PAINT_HAS_CLOCK, VIVA_PAINT_FLAG_HAS_CLOCK); SAME(V_CLIP_ROUNDED, VIVA_CLIP_ROUNDED);
SAME(V_IMAGE_BYTES, VIVA_IMAGE_BYTES); SAME(V_GRID_MAX_LINES, VIVA_GRID_MAX_LINES); SAME(V_GRID_MAX_RUNS, VIVA_GRID_MAX_RUNS);
/* What the desktop's side reads as plain numbers. */
SAME(1, VIVA_PAINT_FLAG_REDUCE_MOTION); SAME(4, VIVA_PAINT_FLAG_DARK); SAME(12, VIVA_CURSOR_MAX); SAME(65536, VIVA_GRID_MAX_COLUMNS);
SAME(1, VIVA_TEXT_RUN_ITALIC); SAME(2, VIVA_TEXT_RUN_UNDERLINE); SAME(4, VIVA_TEXT_RUN_STRIKE); SAME(8, VIVA_TEXT_RUN_LIGATURES);
SAME(1, VIVA_KEY_REPEAT); SAME(2, VIVA_KEY_RELEASE); SAME(4, VIVA_KEY_ALT_GR); SAME(1, VIVA_POINTER_CAPTURED);
SAME(2, VIVA_POINTER_ON_SURFACE); SAME(1, VIVA_SCROLL_PRECISE); SAME(1, VIVA_TEXT_EVENT_HAS_REPLACEMENT); SAME(2, VIVA_TEXT_EVENT_RECTANGULAR);
SAME(1, VIVA_TEXT_STATE_COMPOSING); SAME(2, VIVA_TEXT_STATE_TENTATIVE); SAME(4, VIVA_TEXT_STATE_REVERSED); SAME(8, VIVA_TEXT_STATE_REDRAW);
SAME(1, VIVA_CONTROL_TEXT_ALT_SENDS_ESCAPE); SAME(2, VIVA_CONTROL_TEXT_KEY_RELEASES); SAME(4, VIVA_CONTROL_TEXT_DISABLE_IME);
SAME(8, VIVA_CONTROL_TEXT_NAVIGATION_KEYS); SAME(16, VIVA_CONTROL_TEXT_HIDE_NATIVE_OVERLAYS);
SAME(1, VIVA_TEXT_EVENT_INSERT); SAME(2, VIVA_TEXT_EVENT_SET_MARKED); SAME(3, VIVA_TEXT_EVENT_UNMARK); SAME(4, VIVA_TEXT_EVENT_COMMAND);
SAME(5, VIVA_TEXT_EVENT_SET_SELECTION); SAME(6, VIVA_TEXT_EVENT_PASTE); SAME(7, VIVA_TEXT_EVENT_PASTE_NO_TEXT); SAME(8, VIVA_TEXT_EVENT_CANCEL_COMPOSITION);

TYPE(VStr, VivaStr); FIELD(VStr, len, VivaStr, len);
TYPE(VColor, VivaColor); FIELD(VColor, token, VivaColor, token);
TYPE(VPlugin, VivaPlugin); FIELD(VPlugin, build, VivaPlugin, build_id); FIELD(VPlugin, features, VivaPlugin, features);
FIELD(VPlugin, draw, VivaPlugin, draw); FIELD(VPlugin, stop, VivaPlugin, stop); FIELD(VPlugin, destroy, VivaPlugin, destroy);
TYPE(VBox, VivaBoxArgs); FIELD(VBox, children, VivaBoxArgs, children); FIELD(VBox, user, VivaBoxArgs, user);
TYPE(VPaintInfo, VivaPaintInfo); FIELD(VPaintInfo, state, VivaPaintInfo, state); FIELD(VPaintInfo, width, VivaPaintInfo, width);
FIELD(VPaintInfo, height, VivaPaintInfo, height); FIELD(VPaintInfo, opacity, VivaPaintInfo, opacity); FIELD(VPaintInfo, flags, VivaPaintInfo, flags);
FIELD(VPaintInfo, now, VivaPaintInfo, now_ns);
TYPE(VDraw, VivaDrawArgs); FIELD(VDraw, paint, VivaDrawArgs, on_paint); FIELD(VDraw, user, VivaDrawArgs, user);
FIELD(VDraw, owner, VivaDrawArgs, owner); FIELD(VDraw, generation, VivaDrawArgs, generation);
TYPE(VRect, VivaPaintRectArgs); FIELD(VRect, x, VivaPaintRectArgs, x); FIELD(VRect, height, VivaPaintRectArgs, height); FIELD(VRect, color, VivaPaintRectArgs, color);
TYPE(VClip, VivaPaintClipArgs); FIELD(VClip, flags, VivaPaintClipArgs, flags); FIELD(VClip, x, VivaPaintClipArgs, x); FIELD(VClip, radius, VivaPaintClipArgs, radius);
TYPE(VImage, VivaPaintImageArgs); FIELD(VImage, handle, VivaPaintImageArgs, handle); FIELD(VImage, x, VivaPaintImageArgs, x); FIELD(VImage, height, VivaPaintImageArgs, height);
TYPE(VImageRegister, VivaImageRegisterArgs); FIELD(VImageRegister, kind, VivaImageRegisterArgs, kind); FIELD(VImageRegister, data, VivaImageRegisterArgs, data);
TYPE(VImageRelease, VivaImageReleaseArgs); FIELD(VImageRelease, handle, VivaImageReleaseArgs, handle);
TYPE(VCellArgs, VivaMonoCellArgs); FIELD(VCellArgs, face, VivaMonoCellArgs, mono_face); FIELD(VCellArgs, font_size, VivaMonoCellArgs, font_size);
TYPE(VCell, VivaMonoCellSize); FIELD(VCell, width, VivaMonoCellSize, width); FIELD(VCell, height, VivaMonoCellSize, height);
TYPE(VFrameIn, VivaRequestFrameArgs); FIELD(VFrameIn, delay, VivaRequestFrameArgs, delay_ns);
TYPE(VGridRun, VivaGridRun); FIELD(VGridRun, column, VivaGridRun, column); FIELD(VGridRun, bytes, VivaGridRun, bytes); FIELD(VGridRun, cells, VivaGridRun, cells);
FIELD(VGridRun, flags, VivaGridRun, flags); FIELD(VGridRun, color, VivaGridRun, color); FIELD(VGridRun, weight, VivaGridRun, weight);
TYPE(VGridLine, VivaGridLine); FIELD(VGridLine, item, VivaGridLine, item); FIELD(VGridLine, x, VivaGridLine, x); FIELD(VGridLine, height, VivaGridLine, height);
FIELD(VGridLine, text, VivaGridLine, text); FIELD(VGridLine, runs, VivaGridLine, runs); FIELD(VGridLine, run_count, VivaGridLine, run_count);
TYPE(VGrid, VivaPaintGridArgs); FIELD(VGrid, line_count, VivaPaintGridArgs, line_count); FIELD(VGrid, lines, VivaPaintGridArgs, lines);
FIELD(VGrid, font_size, VivaPaintGridArgs, font_size); FIELD(VGrid, cell_width, VivaPaintGridArgs, cell_width); FIELD(VGrid, face, VivaPaintGridArgs, mono_face);
TYPE(VKeyEvent, VivaKeyEvent); FIELD(VKeyEvent, key, VivaKeyEvent, key); FIELD(VKeyEvent, modifiers, VivaKeyEvent, modifiers);
FIELD(VKeyEvent, flags, VivaKeyEvent, flags); FIELD(VKeyEvent, text, VivaKeyEvent, text); FIELD(VKeyEvent, typed, VivaKeyEvent, typed);
TYPE(VPointerEvent, VivaPointerEvent); FIELD(VPointerEvent, kind, VivaPointerEvent, kind); FIELD(VPointerEvent, button, VivaPointerEvent, button);
FIELD(VPointerEvent, modifiers, VivaPointerEvent, modifiers); FIELD(VPointerEvent, flags, VivaPointerEvent, flags);
FIELD(VPointerEvent, click_count, VivaPointerEvent, click_count); FIELD(VPointerEvent, pointer_id, VivaPointerEvent, pointer_id);
FIELD(VPointerEvent, device, VivaPointerEvent, device); FIELD(VPointerEvent, x, VivaPointerEvent, x); FIELD(VPointerEvent, y, VivaPointerEvent, y);
FIELD(VPointerEvent, screen_x, VivaPointerEvent, screen_x); FIELD(VPointerEvent, viewport_height, VivaPointerEvent, viewport_height);
TYPE(VScrollEvent, VivaScrollEvent); FIELD(VScrollEvent, phase, VivaScrollEvent, phase); FIELD(VScrollEvent, modifiers, VivaScrollEvent, modifiers);
FIELD(VScrollEvent, flags, VivaScrollEvent, flags); FIELD(VScrollEvent, x, VivaScrollEvent, x); FIELD(VScrollEvent, delta_y, VivaScrollEvent, delta_y);
FIELD(VScrollEvent, pages, VivaScrollEvent, pages); FIELD(VScrollEvent, viewport_height, VivaScrollEvent, viewport_height);
TYPE(VTextEvent, VivaTextEvent); FIELD(VTextEvent, kind, VivaTextEvent, kind); FIELD(VTextEvent, command, VivaTextEvent, command);
FIELD(VTextEvent, flags, VivaTextEvent, flags); FIELD(VTextEvent, text, VivaTextEvent, text); FIELD(VTextEvent, selection_start, VivaTextEvent, selection_start);
FIELD(VTextEvent, marked_start, VivaTextEvent, marked_start); FIELD(VTextEvent, replacement_end, VivaTextEvent, replacement_end);
TYPE(VTextState, VivaTextState); FIELD(VTextState, flags, VivaTextState, flags); FIELD(VTextState, value, VivaTextState, value);
FIELD(VTextState, selection_start, VivaTextState, selection_start); FIELD(VTextState, composition_end, VivaTextState, composition_end);
TYPE(VControl, VivaControlArgs); FIELD(VControl, role, VivaControlArgs, role); FIELD(VControl, flags, VivaControlArgs, flags);
FIELD(VControl, cursor, VivaControlArgs, cursor); FIELD(VControl, label, VivaControlArgs, label); FIELD(VControl, on_key, VivaControlArgs, on_key);
FIELD(VControl, on_pointer, VivaControlArgs, on_pointer); FIELD(VControl, on_scroll, VivaControlArgs, on_scroll); FIELD(VControl, owner, VivaControlArgs, owner);
FIELD(VControl, text_flags, VivaControlArgs, text_flags); FIELD(VControl, on_text, VivaControlArgs, on_text); FIELD(VControl, on_paste, VivaControlArgs, on_paste);
FIELD(VControl, paste_user, VivaControlArgs, paste_user);
