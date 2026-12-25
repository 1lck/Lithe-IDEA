#ifndef LITHE_TERMINAL_PROCESS_H
#define LITHE_TERMINAL_PROCESS_H

#include "process.h"

/* The messages of the two surfaces of a terminal's library: the terminal itself and its
 * settings page. A change of any of them needs a new PROC_VERSION. */
enum {
    PROC_READ_WINDOW = 1 << 20,      /* output sent and not yet taken by the library */
    PROC_WRITE_WINDOW = 256 << 10    /* input accepted from the library and not yet passed on */
};

enum {
    /* To the process. A terminal needs u32 allowed, required and its selection in PROC_OPEN. */
    PROC_CONFIGURE = PROC_OWN, /* JSON; for a settings page after a u32 number */
    PROC_VIEWPORT,     /* u32 width, height, visible, width_px, height_px, focused; f32 scale, origin_x, origin_y */
    PROC_PREFILL,      /* text */
    PROC_START,
    PROC_OUTPUT,       /* bytes of the shell */
    PROC_OUTPUT_END,
    PROC_PASSED_ON,    /* u32: bytes of PROC_INPUT the shell took */
    PROC_SHOWN,        /* the desktop took the last frame */
    PROC_CELL,         /* u32 face; f32 font size, width, height */
    PROC_LOOK,         /* u32 VIVA_PAINT_FLAG_* */
    PROC_KEY,          /* u32 key, modifiers, flags, length of text, length of typed; both strings */
    PROC_POINTER,      /* VivaPointerEvent from kind to viewport_height */
    PROC_SCROLL,       /* VivaScrollEvent from phase to viewport_height */
    PROC_TEXT,         /* u32 kind, command, flags, three ranges; text */
    PROC_COPY,         /* u32 capacity */
    PROC_SNAPSHOT,     /* u32 capacity */
    PROC_FIND,
    PROC_CLEAR,
    PROC_BEGIN_CLOSE,  /* u32 reason */
    PROC_SYNC,
    PROC_REPLAY,       /* u32: 1 before messages an earlier process already got, 0 after them */
    PROC_WIDGETS,      /* a settings page: u32 number, u32 of the page they were seen on; ProcWidget... */
    /* From the process. */
    PROC_TAKEN = 64,   /* u32: bytes of PROC_OUTPUT the library read */
    PROC_INPUT,        /* bytes for the shell */
    PROC_RESIZE,       /* u32 cols, rows, width_px, height_px */
    PROC_EVENT,        /* JSON; what a settings page changed */
    PROC_FRAME,        /* ProcFrame, the label, the paint operations */
    PROC_IMAGE,        /* u64 handle; an encoded picture */
    PROC_IMAGE_GONE,   /* u64 handle */
    PROC_MEASURE,      /* u32 face; f32 font size: answer with PROC_CELL */
    PROC_PAGE          /* a settings page: u32 of the page, u32 of the last number it accounts for; ProcNode... unless the page is unchanged */
};

/* Paint operations: u32 kind, then
 *   RECT    f32 x, y, width, height; u8 r, g, b, a
 *   CLIP    f32 x, y, width, height, radius; u32 rounded
 *   UNCLIP
 *   IMAGE   u64 handle; f32 x, y, width, height
 *   GRID    f32 font size, cell width; u32 face, lines, runs; per line a ProcLine,
 *           its text padded to four bytes and its runs as VivaGridRun lays them out */
enum { PROC_PAINT_RECT = 1, PROC_PAINT_CLIP, PROC_PAINT_UNCLIP, PROC_PAINT_IMAGE, PROC_PAINT_GRID };

typedef struct ProcFrame {
    float caret_x, caret_y, caret_width, caret_height;
    int32_t caret_status;
    uint32_t role, cursor, text_flags, label_len, ops;
} ProcFrame;

typedef struct ProcLine {
    uint64_t item;
    float x, y, width, height;
    uint32_t text_len, run_count;
} ProcLine;

/* One Viva call of a settings page, followed by the argument struct without its
 * pointers, the strings those pointed to (u32 length, PROC_NO_TEXT for NULL) and the
 * calls of its children callback. size is all of that. */
typedef struct ProcNode {
    uint32_t op, size;
    uint64_t id; /* the same for the same widget of the next page */
} ProcNode;

/* What Viva reported for one call: size bytes of the out struct without what the user
 * just did, which is in edges, and the text its value pointed to. */
typedef struct ProcWidget {
    uint64_t id;
    uint32_t size, text, edges, reserved;
} ProcWidget;

enum { PROC_NO_TEXT = 0xffffffff, PROC_MAX_ARGS = 128, PROC_MAX_OUT = 64, PROC_MAX_NODES = 4096, PROC_MAX_DEPTH = 32,
       PROC_MAX_OPTIONS = 256, PROC_MAX_TEXT = 64 << 10, PROC_MAX_PAGE = 4 << 20 };

#endif
