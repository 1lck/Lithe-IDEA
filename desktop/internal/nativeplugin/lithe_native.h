#ifndef LITHE_NATIVE_H
#define LITHE_NATIVE_H

#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif

/* Optional extension to viva_plugin_open. All strings are UTF-8. All byte
 * ranges, including surface, locale and result, are read-only and borrowed
 * only until the receiving call returns. Copy to retain; never free them.
 * The plugin owns instance and its code, including complete, through destroy.
 * This is a trusted in-process ABI, not a sandbox. Binding versions affect
 * only this optional desktop extension, not Viva, Core or the plugin protocol.
 * Neither binding exposes a Core handle. The host keeps the verified library
 * mapped until process exit. Release instance resources in stop/destroy;
 * stop must quiesce plugin workers, not rely on library unload. */
enum {
    LITHE_NATIVE_OK = 0,
    LITHE_NATIVE_INVALID = 1,
    LITHE_NATIVE_BUSY = 2,
    LITHE_NATIVE_UNAVAILABLE = 3,
    LITHE_NATIVE_FAILED = 4,
    LITHE_NATIVE_DUPLICATE = 5 /* v2 only */
};

/* Delivered on the UI thread before a subsequent draw. OK carries a JSON
 * value (up to 1 MiB); FAILED carries NULL, 0. No delivery after retirement. */
typedef void (*LitheNativeComplete)(void *instance, uint64_t request_id,
                                    uint32_t status, const uint8_t *result,
                                    uint32_t result_len);

/* Use only the owner and invoke received by this instance, until stop.
 * The host copies function (1..256 bytes) and one JSON value (1..262144
 * bytes) synchronously, then routes it to this plugin's backend. v1 allows
 * one pending request per instance (otherwise BUSY). Non-OK means rejected,
 * no callback. OK schedules one completion unless cancelled explicitly (v2)
 * or by surface teardown. Never wait for it in UI. */
typedef uint32_t (*LitheNativeInvoke)(uint64_t owner, uint64_t request_id,
                                     const char *function, uint32_t function_len,
                                     const uint8_t *params, uint32_t params_len,
                                     LitheNativeComplete complete);

/* Export only if needed. Called once on the UI thread between open and the
 * first draw. surface (toolWindow:<id>,
 * customEditor:<id> or settingRegion:<id>) and locale are
 * NUL-terminated. Nonzero rejects the binding and retires the instance. */
int32_t lithe_native_bind_v1(void *instance, uint64_t owner,
                             const char *surface, const char *locale,
                             LitheNativeInvoke invoke);

/* v2 opt-in. Export both bindings to support older hosts. A v2 host calls
 * only the highest available binding, never retries v1 on v2 rejection.
 * No binding means plain Viva. max_pending is this instance's nativeView.maxPending
 * (1..256, default 64). Both running requests and queued results count toward
 * the limit. Concurrent invokes are allowed.
 * Match by request_id, not order: the UI claims at most one reply per frame,
 * releasing its ID before calling complete. Pending IDs return DUPLICATE;
 * other requests over capacity return BUSY.
 *
 * cancel(owner, request_id) is valid until stop. OK suppresses delivery and
 * signals cancellation, not rollback. An executing request retains its ID
 * and capacity until the backend returns; prefer fresh IDs. UNAVAILABLE means
 * unknown, cancelled, retired or already claimed by the UI. */
typedef uint32_t (*LitheNativeCancel)(uint64_t owner, uint64_t request_id);
int32_t lithe_native_bind_v2(void *instance, uint64_t owner,
                             const char *surface, const char *locale,
                             LitheNativeInvoke invoke, LitheNativeCancel cancel,
                             uint32_t max_pending);

/* Optional desktop presentation hook for editor tabs only. Called once after
 * binding and before first draw. title is the visible, NUL-terminated UTF-8
 * caption, borrowed for this call. Nonzero retires the instance. */
int32_t lithe_native_editor_title(void *instance, const char *title);

/* Required for ui.customEditors, unused otherwise. Called once on the UI thread
 * after binding and before the first draw. document is NUL-terminated UTF-8
 * JSON, {"documentID": "...", "path": "..."}, borrowed for this call; path is
 * relative to the workspace, or null outside it. The text stays with the host:
 * read, change and watch it with the backend's documents and editor methods.
 * Nonzero, or a missing export, retires the instance and the file stays in the
 * text editor. */
int32_t lithe_native_editor_document(void *instance, const char *document);

/* Optional presentation hook for native views with their own find field. Called
 * on the UI thread when the user presses the host's Find shortcut while this
 * view holds the keyboard focus. Return LITHE_NATIVE_OK when the view accepted
 * the request and will reveal its field on a later draw. */
int32_t lithe_native_find(void *instance);

/* Optional hook for notifications sent by this plugin's backend through
 * lithe/host/views/notify. Called on the UI thread before a draw. topic is
 * 1..128 UTF-8 bytes and NUL-terminated (length topic_len); payload is either
 * NULL with payload_len 0 or one compact UTF-8 JSON value up to 4096 bytes.
 * Both buffers are read-only and borrowed only until this call returns. When
 * a view is not drawn, the host coalesces notifications by topic (keeping the
 * latest payload for up to 32 pending topics) and delivers them before the
 * next draw. */
void lithe_native_notify(void *instance, const char *topic, uint32_t topic_len,
                         const uint8_t *payload, uint32_t payload_len);

#ifdef __cplusplus
}
#endif
#endif
