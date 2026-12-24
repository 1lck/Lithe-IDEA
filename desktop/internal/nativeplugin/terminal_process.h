#ifndef LITHE_TERMINAL_PROCESS_H
#define LITHE_TERMINAL_PROCESS_H

#include <stdint.h>

/* What the desktop and the process that runs one terminal's library, or its settings
 * page, say to each other over a socket pair, or a named pipe on Windows. That process is
 * the desktop's own executable, which terminal_process.c takes over before Go starts, so a
 * crash of the library ends that process and not the desktop. PROC_VERSION catches an executable that was
 * replaced by an update while the desktop kept running.
 *
 * Every message is a ProcHeader and its payload, in the byte order of the machine.
 * A nonzero id asks for one PROC_REPLY with that id. It is sent at the end of the
 * turn, after the frame that shows the effect of the request. */
#define PROC_ARGUMENT "--lithe-terminal-process"

enum {
    PROC_VERSION = 2,
    PROC_SOCKET = 3,                 /* the descriptor the process inherits; on Windows its second argument is the handle */
    PROC_READ_WINDOW = 1 << 20,      /* output sent and not yet taken by the library */
    PROC_WRITE_WINDOW = 256 << 10,   /* input accepted from the library and not yet passed on */
    PROC_MAX_MESSAGE = 17 << 20,
    PROC_CRASHED = 128               /* the exit code after a crash, plus the signal; on Windows it is that of the exception */
};

enum {
    /* To the process. */
    PROC_OPEN = 1,     /* u32 version, allowed, required and the lengths of three strings: path, descriptor symbol, selection */
    PROC_CONFIGURE,    /* JSON */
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
    PROC_OPEN_SETTINGS, /* as PROC_OPEN; only this, PROC_CONFIGURE after a u32 number, and PROC_WIDGETS follow */
    PROC_WIDGETS,      /* u32 number, u32 of the page they were seen on; ProcWidget... */
    /* From the process. */
    PROC_REPLY = 64,   /* status; the payload depends on the request */
    PROC_TAKEN,        /* u32: bytes of PROC_OUTPUT the library read */
    PROC_INPUT,        /* bytes for the shell */
    PROC_RESIZE,       /* u32 cols, rows, width_px, height_px */
    PROC_EVENT,        /* JSON */
    PROC_FRAME,        /* ProcFrame, the label, the paint operations */
    PROC_IMAGE,        /* u64 handle; an encoded picture */
    PROC_IMAGE_GONE,   /* u64 handle */
    PROC_MEASURE,      /* u32 face; f32 font size: answer with PROC_CELL */
    PROC_FAILED,       /* status; text: the library misbehaved but did not crash */
    PROC_PAGE          /* u32 of the page, u32 of the last number it accounts for; ProcNode... unless the page is unchanged */
};

/* Why PROC_OPEN failed: the status of its reply. */
enum { PROC_NOT_LOADED = 1, PROC_NO_ENTRY, PROC_OTHER_VIVA, PROC_REFUSED, PROC_BAD_TABLE, PROC_UPDATED };

/* Paint operations: u32 kind, then
 *   RECT    f32 x, y, width, height; u8 r, g, b, a
 *   CLIP    f32 x, y, width, height, radius; u32 rounded
 *   UNCLIP
 *   IMAGE   u64 handle; f32 x, y, width, height
 *   GRID    f32 font size, cell width; u32 face, lines, runs; per line a ProcLine,
 *           its text padded to four bytes and its runs as VivaGridRun lays them out */
enum { PROC_PAINT_RECT = 1, PROC_PAINT_CLIP, PROC_PAINT_UNCLIP, PROC_PAINT_IMAGE, PROC_PAINT_GRID };

typedef struct ProcHeader {
    uint32_t type, size, id;
    int32_t status;
} ProcHeader;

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
