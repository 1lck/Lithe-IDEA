#ifndef LITHE_PROCESS_PAGE_H
#define LITHE_PROCESS_PAGE_H

/* A page is what a library declares with Viva in a process of its own. The process writes
 * the calls down and answers them from what the desktop last reported (process_declare.c).
 * The desktop makes the same calls with the real Viva, which lays out, paints and operates
 * the controls (process_page.c). Every surface that has controls is made of a page and its
 * own messages. */
#include "process_local.h"

enum {
    /* To the process: ProcSeen; the clock, the VTheme if it is new, ProcDrawing... without
     * their calls, events; ProcWidget... to the end. */
    PROC_SEEN = 96,
    /* From the process: ProcPage; orders; the calls; ProcDrawing... to the end. */
    PROC_PAGE,
    PROC_UNSUPPORTED, /* u32: the Viva operation the library used and cannot use here */
    /* u64 number; the bytes of an image. A page after it has the order to register it. */
    PROC_PAGE_IMAGE
};

/* What the desktop saw and the user did. The status of the answer is what the library's
 * callback returned for the last event. Without a number it only says that the desktop
 * took the last page, and there is no answer. A page that is not on the screen is not
 * taken, and as in the desktop, the library then gets no further by itself: it draws
 * again only for what the user does. */
typedef struct ProcSeen {
    uint32_t number, page; /* of this message; of the page it is about */
    uint32_t clock, theme, drawings, events; /* bytes */
} ProcSeen;

/* The calls are only there if they are other calls than those of the last page, which is
 * when page changed, and the drawings if picture did. */
typedef struct ProcPage {
    uint32_t page, picture;
    uint32_t seen; /* the last number it accounts for */
    uint32_t orders, calls; /* bytes */
} ProcPage;

/* One Viva call, followed by the argument struct without its pointers, the strings those
 * pointed to (u32 length, PROC_NO_TEXT for NULL), an array of plain values and the calls
 * of its children callback. size is all of that.
 *
 * Orders and events have the same head. An order is what the library asks for once, for
 * the element that has the id: V_OP_FOCUS, V_OP_SCROLL (VScroll flags, two offsets),
 * V_OP_SCROLL_TO_KEY (text), V_OP_TEXT_FIELD (a selection), or V_OP_CLIPBOARD_SET (text)
 * for none. What Viva keeps for a library is changed by orders too, which are done one
 * after the other: V_OP_IMAGE_REGISTER and V_OP_IMAGE_RELEASE, whose id is the number of
 * the image, V_OP_TREE_*, whose id is that of the tree, with the argument struct and what
 * it pointed to, and V_OP_TABLE_SELECT, _SORT and _FOCUS with a VTableAct.
 *
 * Events: V_OP_TEXT_FIELD: u32 action, text. V_OP_FOCUS: u32. V_OP_ANIMATE: u64 elapsed,
 * u64 duration. V_OP_DROP_TARGET: u32 whether it was dropped, u32 source, data.
 * V_OP_CONTROL: u32 PROC_ON_*, the event struct without pointers, the texts of a key. */
typedef struct ProcNode {
    uint32_t op, size;
    uint64_t id; /* the same for the same element of the next page */
} ProcNode;

/* Calls Viva does not have: the footer of a dialog, before its body, and a row of a list,
 * after a u32, which row that is. */
enum { PROC_FOOTER = 0xff01, PROC_ROW };
enum { PROC_ON_KEY, PROC_ON_POINTER, PROC_ON_SCROLL };

/* A node in V_OP_TREE_SET_NODES. The labels follow all nodes. */
typedef struct ProcTreeNode { uint32_t key, parent, flags, text; float height; } ProcTreeNode;

/* What Viva reported for one call: size bytes of the out struct without what the user
 * just did, which is in edges, and the text it pointed to. For a table it is the keys of
 * the chosen rows if there can be several. */
typedef struct ProcWidget {
    uint64_t id;
    uint32_t size, text, edges;
    int32_t status;
} ProcWidget;

/* What a paint callback drew, as calls, and what it was told then. The desktop asks Viva
 * for the frame at which it wants to paint again, so there is none while it is hidden. */
typedef struct ProcDrawing {
    uint64_t id;
    float width, height, opacity;
    uint32_t state, flags, size;
    int64_t due; /* by the clock of the page, PROC_NEVER for no such frame */
} ProcDrawing;
#define PROC_NEVER INT64_MAX

/* The widget of a list: the rows Viva asked for, last excluded. */
typedef struct ProcRows { uint32_t first, last; } ProcRows;

/* The bit in the widget of a context menu, or of a row with a submenu, that Viva does not
 * have: it asked for the rows, which are declared only then. */
enum { PROC_MENU_OPENED = 2 };

enum { PROC_NO_TEXT = 0xffffffff, PROC_MAX_ARGS = 144, PROC_MAX_OUT = 112, PROC_MAX_NODES = 32 << 10, PROC_MAX_DEPTH = 32,
       PROC_MAX_OPTIONS = 256, PROC_MAX_TEXT = 64 << 10, PROC_MAX_PAGE = 4 << 20,
       PROC_MAX_ORDERS = 8 << 20, PROC_MAX_IMAGE = 16 << 20, PROC_MAX_IMAGES = 256, PROC_MAX_NEW_IMAGES = 64 << 20 /* bytes between two pages */ };

/* An element takes what was asked for the next one: its layout, its paint callback. The
 * calls that ask for that do not, nor do those that only have elements in them. */
enum { PROC_ELEMENT, PROC_ASIDE, PROC_PAINTS, PROC_PART };

/* How a call travels. Both sides read this one table in the one executable they are.
 * Offsets are those of the argument struct and 0 for what it does not have. */
typedef struct ProcOp {
    uint16_t op, args, out;  /* the operation and the sizes of its structs */
    uint16_t local;          /* what follows from here means nothing to another process */
    uint16_t text[3];        /* strings; the last one of an input is its value */
    uint16_t options, path, count; /* an array of strings, or of VPathCommand */
    uint16_t children, owner;
    uint16_t handle;         /* the number of an image or a tree */
    uint16_t calls[3], users[3]; /* callbacks for what happens later; on the way they only say that they are there */
    uint16_t edge;           /* the word of the out struct that says what the user just did, */
    uint16_t value;          /* its text, */
    uint16_t key, kind;
    uint32_t edges;          /* and the bits of the word that do */
} ProcOp;

const ProcOp *proc_op(uint32_t op);
static inline bool proc_is_input(uint32_t op) { return op == V_OP_TEXT_FIELD || op == V_OP_TEXT_AREA; }
static inline bool proc_is_choice(uint32_t op) { return op >= V_OP_CHECKBOX && op <= V_OP_COMBOBOX; }
/* Viva may refuse these because of the rest of the page, which is no error of it. */
static inline bool proc_may_fail(uint32_t op) {
    return op == V_OP_MENU || op == V_OP_CONTEXT_MENU || op == V_OP_DRAG_SOURCE || op == V_OP_DROP_TARGET || op == V_OP_ANIMATE;
}
static inline uint32_t proc_text_limit(uint32_t op) { return op == V_OP_MARKDOWN ? V_MARKDOWN_MAX_SOURCE : PROC_MAX_TEXT; }

/* The process. A surface passes its library's calls and the desktop's PROC_SEEN on, and
 * lets the page draw at the end of its turn. */
int32_t proc_page_call(uint64_t ctx, uint32_t op, const void *args, void *out);
void proc_page_seen(const ProcHeader *h, const uint8_t *p);
void proc_page_settle(void);          /* before anything else happens to the library */
void proc_page_again(uint32_t number); /* something did; 0 if it had no number */
bool proc_page_taken(void);           /* the library may go on by itself */
int64_t proc_page_turn(void);

/* The desktop: a Viva plugin that declares the page it was given. Only the UI thread
 * uses it. */
int32_t proc_page_open(VCall call, uint64_t abi, uint64_t owner, uint64_t generation, const VPlugin **out, void **instance);
bool proc_page_valid(const uint8_t *orders, size_t on, const uint8_t *calls, size_t cn, const uint8_t *drawings, size_t dn);
void proc_page_set(uintptr_t page, const uint8_t *calls, size_t n);
void proc_page_paint(uintptr_t page, const uint8_t *drawings, size_t n);
void proc_page_order(uintptr_t page, const uint8_t *orders, size_t n);
void proc_page_hold(uintptr_t page, const uint64_t *widgets, size_t n);
void proc_page_image(uintptr_t page, uint64_t number, const uint8_t *data, size_t n); /* before its order */
/* Gives the page what it passes to litheProcessPageAsk when Viva wants to know now what the
 * library makes of an event. */
void proc_page_asks(uintptr_t page, uintptr_t handle);
int32_t litheProcessPageAsk(uintptr_t handle); /* in Go; negative without an answer */
/* Whether the last declaration changed what Viva keeps for the library, so that the process
 * has to hear what came of it even if it looks the same. */
bool proc_page_moved(uintptr_t page);
/* Forgets what another process was told. The page stays as it is. */
void proc_page_renew(uintptr_t page);
/* What Viva reported while the page was declared. NULL if it was not since the last call. */
const uint8_t *proc_page_widgets(uintptr_t page, size_t *n, bool *edited);
/* A submit received after the last frame, without taking it from the page. */
bool proc_page_has_submit(uintptr_t page);
/* What was painted and typed since the last call and the process does not know: the sizes
 * of ProcSeen and what they are of. NULL if there is nothing. */
const uint8_t *proc_page_news(uintptr_t page, uint32_t sizes[4], size_t *n, bool *submitted);

#endif
