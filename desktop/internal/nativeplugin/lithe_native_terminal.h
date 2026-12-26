#ifndef LITHE_NATIVE_TERMINAL_H
#define LITHE_NATIVE_TERMINAL_H

#include <stdint.h>

/* Private desktop experiment, not a plugin SDK. Requires the exact pinned
 * Viva headers and target. ABI 1 below does NOT identify a Viva layout.
 * Host tables and byte spans are borrowed for one call. Copy host fields
 * and nested tables by value; never retain a borrowed address. Plugin extras
 * remain readable until stop; the host copies them at bind. UI thread only
 * unless otherwise noted. All text is UTF-8, lengths in bytes, no terminator. */
enum {
    LITHE_TERM_ABI = 1,
    LITHE_TERM_STREAM = 1, LITHE_TERM_MANAGED = 2,
    LITHE_TERM_FIND = 4, LITHE_TERM_COPY = 8, LITHE_TERM_CLEAR = 16,
    LITHE_TERM_RETAINED_TEXT = 32, LITHE_TERM_INTERACTIVE = 64,
    LITHE_TERM_HIDDEN_START = 128, LITHE_TERM_MAX_TEXT = 256 * 1024,
    LITHE_TERM_READABLE = 1, LITHE_TERM_WRITABLE = 2, LITHE_TERM_TICK = 4,
    LITHE_TERM_OK = 0, LITHE_TERM_LATER = 1, LITHE_TERM_EOF = 2,
    LITHE_TERM_INVALID = -1, LITHE_TERM_GONE = -2,
    LITHE_TERM_UNSUPPORTED = -3, LITHE_TERM_FAILED = -4
};

/* Nonblocking, UI thread only. Resize is allowed before start; read/write
 * are available from start. OK consumes exactly *n bytes (possibly
 * partial); keep the suffix until writable. Other statuses consume none.
 * Deliver EOF separately, after the last bytes. Maximum span: 256 KiB. */
typedef struct LitheTerminalStreamV1 {
    uint32_t size, abi;
    int32_t (*read)(uint64_t binding, uint8_t *dst, uint32_t cap, uint32_t *n);
    int32_t (*write)(uint64_t binding, const uint8_t *src, uint32_t len, uint32_t *n);
    int32_t (*resize)(uint64_t binding, uint32_t cols, uint32_t rows,
                      uint32_t width_px, uint32_t height_px);
} LitheTerminalStreamV1;

/* features: low 32 bits advertise support; corresponding high bits require
 * host support and approval. Unknown low bits are ignored. A required bit
 * must also be advertised. Exactly one session bit must match the host. */
#define LITHE_TERM_REQUIRE(bits) ((uint64_t)(bits) << 32)

/* Optional operations, exact V1 size. Advertise each operation independently;
 * retainedText requires BOTH snapshot and prefill. Unadvertised slots are NULL.
 * Output goes into caller storage (1..MAX_TEXT); OK sets *n <= cap without
 * splitting a character. No output on failure. Copy exports selection only:
 * never access a system clipboard. Find presents the field; an exported
 * lithe_native_find takes precedence, with no second dispatch on refusal.
 * Snapshot returns the plain-text tail, including while draining. Prefill is
 * pre-start display only: never parse escapes, execute, enqueue input, write
 * to a transport or generate replies. Only TAB, CR and LF controls allowed. */
typedef struct LitheTerminalExtrasV1 {
    uint32_t size, abi;
    int32_t (*find)(void *instance);
    int32_t (*copy)(void *instance, uint8_t *dst, uint32_t cap, uint32_t *n);
    int32_t (*clear)(void *instance);
    int32_t (*snapshot)(void *instance, uint8_t *dst, uint32_t cap, uint32_t *n);
    int32_t (*prefill)(void *instance, const uint8_t *text, uint32_t len);
} LitheTerminalExtrasV1;

/* Reserved surface extensions, NOT implemented. Canvas passes NULL. Exactly
 * one matching table would be present; no fallback or ambient window handle. */
enum { LITHE_TERM_BITMAP = 1, LITHE_TERM_TEXTURE = 2, LITHE_TERM_CHILD = 3 };

typedef struct LitheTerminalFrameV1 {
    uint32_t size, abi;
    uint64_t generation, lease;
    uint32_t format, width_px, height_px, stride_bytes;
    uint8_t *pixels; /* bitmap only: host allocation, never free */
    uint64_t device, texture, acquire_fence; /* texture only: opaque host tokens */
} LitheTerminalFrameV1;

/* Host owns a bounded pool. Producer borrows a lease until submit succeeds
 * or cancel; wait for acquire_fence on the matching device before writing.
 * Submit a finished frame (dirty rectangle in pixels, ready_fence for GPU).
 * Success ends producer access. After consumption or discard, even for stale
 * frames, host returns the lease to its pool and notifies returned exactly
 * once. Failed submits remain producer-owned and must be cancelled. Drain all
 * leases/fences and callbacks before stop; never recycle a live generation. */
typedef struct LitheTerminalFramesV1 {
    uint32_t size, abi, max_in_flight;
    int32_t (*lease)(uint64_t binding, uint32_t capacity, LitheTerminalFrameV1 *out);
    int32_t (*submit)(uint64_t binding, uint64_t generation, uint64_t lease,
                      uint32_t x, uint32_t y, uint32_t width, uint32_t height,
                      uint64_t ready_fence, void (*returned)(uint64_t binding,
                      uint64_t generation, uint64_t lease));
    int32_t (*cancel)(uint64_t binding, uint64_t generation, uint64_t lease);
} LitheTerminalFramesV1;

/* Host owns clipping, focus and container lifetime. Plugin owns its child
 * only. On host revocation it must detach synchronously and stop using the
 * borrowed platform handle before the host destroys the container. Revoke
 * before stop; no duplicate Viva input while the child owns input. */
typedef struct LitheTerminalChildV1 {
    uint32_t size, abi;
    int32_t (*attach)(uint64_t binding, void (*revoke)(uint64_t binding,
                      uint64_t generation), uint64_t *generation, void **container);
} LitheTerminalChildV1;

typedef struct LitheTerminalSurfaceV1 {
    uint32_t size, abi, kind;
    const LitheTerminalFramesV1 *frames; /* bitmap or texture */
    const LitheTerminalChildV1 *child;
} LitheTerminalSurfaceV1;

/* binding is this Viva owner's token. Only wake and emit may be called
 * from workers. Callbacks become available after successful negotiation
 * and are revoked before stop. Events are UTF-8 JSON objects <= 256 KiB.
 * Wake after publishing display changes not implied by stream read progress
 * or a successful display action, and when yielding with more work queued.
 * Wakes may coalesce: retain pending work across turns. An idle tick, draw
 * or unchanged viewport must not unconditionally wake. Emit is not a wake.
 *
 * Emit {"event":"ready"} before start returns. It may also say which terminal
 * this is to programs that read only the environment, with "program" and
 * "programVersion": TERM_PROGRAM and TERM_PROGRAM_VERSION of the process the
 * host then starts on the stream. Each is 1..64 ASCII letters, digits, '.',
 * '_', '+' or '-'; anything else counts as missing. Without a program the host
 * gives its own name and version. */
typedef struct LitheTerminalHostV1 {
    uint32_t size, abi;
    uint64_t binding;
    const uint8_t *selection;
    uint32_t selection_len;
    const LitheTerminalStreamV1 *stream; /* NULL for managed */
    int32_t (*wake)(uint64_t binding);
    int32_t (*emit)(uint64_t binding, const uint8_t *event, uint32_t len);
    const LitheTerminalSurfaceV1 *surface; /* NULL: Viva canvas */
    uint32_t allowed, required; /* declared AND granted features; request minimum */
} LitheTerminalHostV1;

typedef struct LitheViewportV1 {
    uint32_t size, width, height, visible; /* logical content size */
    uint32_t abi, width_px, height_px, focused;
    float scale, origin_x, origin_y;
} LitheViewportV1;

/* The cells an input method writes over, in logical pixels from the top left
 * of the content. */
typedef struct LitheTerminalCaretV1 {
    uint32_t size, abi;
    float x, y, width, height;
} LitheTerminalCaretV1;

/* UI thread, no reentry. start accepts one plan, not a launch confirmation.
 * Stream receives {} only. begin_close also applies before start; pump may
 * continue to drain, but writes and resizes are then refused. stop must
 * quiesce workers; destroy releases the instance. No library unload.
 *
 * configure hands over the appearance and behavior the user chose in the
 * desktop, as one complete UTF-8 JSON object <= LITHE_TERM_MAX_TEXT bytes. The
 * host calls it after bind and before the first viewport, and again whenever a
 * value changes, until begin_close. An object replaces the previous one; a
 * missing member means the plugin's own default, and unknown members are
 * ignored. It must not write to the transport, but may resize it when the
 * cell changed. The host redraws after OK.
 *
 *   colors        "#rrggbb" or "#rrggbbaa" members: background, solid (opaque
 *                 ground under reversed cells and glyph edges), foreground,
 *                 cursor, selection; ansi, an array of 16 of them
 *   font          face (a Viva mono_face of this process), size, weight (a
 *                 Viva text weight), ligatures, and the grid it gives:
 *                 cellWidth and cellHeight in logical pixels, snapped to the
 *                 display, the height with the line spacing in it. Both are
 *                 missing until the terminal was laid out once
 *   cursor        shape ("", "bar", "underline"), thickness ("", "thin",
 *                 "thick"); "" is a block and the normal thickness
 *   scrollback    lines to keep
 *   behavior      disableClickMove, optionAsMeta, disableWordWrap
 *                 promptToken (optional, initial configure only): opaque OSC
 *                 133 marker binding for this stream, 1..128 ASCII letters,
 *                 digits, '-' or '_'. Never log, persist, display or forward.
 *                 Later appearance changes do not replace this binding.
 *
 * caret tells where an input method composes: the cursor's cell, and as many
 * more to its right as the running composition takes. The host asks with each
 * frame while the terminal has the keyboard, and lays the composition out there
 * in the configured font and foreground. A plugin that draws the composition
 * itself leaves the slot empty. */
typedef struct LitheTerminalPluginV1 {
    uint32_t size, abi;
    uint64_t features; /* session + optional support + LITHE_TERM_REQUIRE */
    int32_t (*start)(void *instance, const uint8_t *plan, uint32_t len);
    int32_t (*viewport)(void *instance, const LitheViewportV1 *view);
    int32_t (*pump)(void *instance, uint32_t events, uint32_t budget_us);
    int32_t (*begin_close)(void *instance, uint32_t reason);
    const LitheTerminalExtrasV1 *extras; /* optional, plugin-owned */
    int32_t (*configure)(void *instance, const uint8_t *config, uint32_t len); /* optional */
    int32_t (*caret)(void *instance, LitheTerminalCaretV1 *out); /* optional */
} LitheTerminalPluginV1;

/* Write at most out_capacity bytes. A failed bind must release temporary
 * resources itself: the host never calls an unverified table. */
#ifdef __cplusplus
extern "C"
#endif
int32_t lithe_native_terminal_bind_v1(void *instance, const LitheTerminalHostV1 *host,
                                      uint32_t out_capacity, LitheTerminalPluginV1 *out);

/* Native terminal settings view, hosted inside the desktop Settings window.
 * Uses the same viva_plugin_open entry and terminal Viva descriptor, bound
 * via lithe_native_terminal_settings_bind_v1 instead of lithe_native_terminal_bind_v1.
 * All calls run on the UI thread with no reentry. Payloads are UTF-8 JSON
 * objects <= LITHE_TERM_MAX_TEXT bytes. Host tables and byte spans are
 * borrowed for one call only. */
typedef struct LitheTerminalSettingsHostV1 {
    uint32_t size, abi;
    uint64_t binding;
    int32_t (*update)(uint64_t binding, const uint8_t *patch, uint32_t len);
} LitheTerminalSettingsHostV1;

typedef struct LitheTerminalSettingsPluginV1 {
    uint32_t size, abi;
    int32_t (*configure)(void *instance, const uint8_t *config, uint32_t len);
} LitheTerminalSettingsPluginV1;

#ifdef __cplusplus
extern "C"
#endif
int32_t lithe_native_terminal_settings_bind_v1(void *instance,
                                               const LitheTerminalSettingsHostV1 *host,
                                               uint32_t out_capacity,
                                               LitheTerminalSettingsPluginV1 *out);
#endif
