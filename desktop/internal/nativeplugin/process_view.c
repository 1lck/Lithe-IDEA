//go:build cgo

/* A view's calls to its backend, for which the desktop answers. A library may make them
 * from any of its threads, and how many it may have at a time is decided here, because
 * it learns that at once. A slow backend says nothing about the library, so a call is no
 * question that the desktop waits for. */
#include "process_view.h"
#include "lithe_native.h"

enum { MAX_CALLS = 256, DEFAULT_CALLS = 64, MAX_FUNCTION = 256, MAX_PARAMS = 256 << 10 };

typedef struct Call {
    uint64_t id;
    LitheNativeComplete complete;
    bool cancelled, answered; /* a cancelled call keeps its place until the backend returned */
    bool save_error; /* unhandled failure flagged by Go while the reply is queued */
    uint32_t status, after; /* the save that precedes this call, if any */
    Buf result;
} Call;

static Call pending[MAX_CALLS]; /* oldest answer first, then those without one */
static uint32_t count, limit, answered;
static uint32_t save;
static bool draining, save_failed;
static bool completing; /* UI thread only, inside a pre-save callback */
static bool open, editor, many; /* many: it was bound as v2 */
static atomic_flag lock = ATOMIC_FLAG_INIT;

static void *view;
static int32_t (*find_hook)(void *);
static void (*notify_hook)(void *, const char *, uint32_t, const uint8_t *, uint32_t);

static void acquire(void) { while (atomic_flag_test_and_set_explicit(&lock, memory_order_acquire)) {} }
static void unlock(void) { atomic_flag_clear_explicit(&lock, memory_order_release); }

static uint32_t find(uint64_t id) {
    uint32_t i = 0;
    while (i < count && pending[i].id != id) i++;
    return i;
}

static Call take(uint32_t i) {
    Call call = pending[i];
    if (draining && call.after != save && (call.cancelled || call.save_error)) save_failed = true;
    if (call.answered) answered--;
    memmove(&pending[i], &pending[i + 1], (--count - i) * sizeof *pending);
    return call;
}

static uint32_t invoke(uint64_t owner, uint64_t id, const char *function, uint32_t n, const uint8_t *params, uint32_t size, LitheNativeComplete complete) {
    if (owner != OWNER) return LITHE_NATIVE_UNAVAILABLE;
    if (!function || !n || n > MAX_FUNCTION || !params || !size || size > MAX_PARAMS || !complete) return LITHE_NATIVE_INVALID;
    uint32_t rc = LITHE_NATIVE_OK, after = 0;
    acquire();
    if (!open) rc = LITHE_NATIVE_UNAVAILABLE;
    else if (many && find(id) < count) rc = LITHE_NATIVE_DUPLICATE;
    else if (count >= limit) rc = LITHE_NATIVE_BUSY;
    else {
        /* Only synchronous calls from a completion inherit its side of Save. */
        if (save && !(proc_ui_thread() && completing)) after = save;
        pending[count++] = (Call){.id = id, .complete = complete, .after = after};
    }
    unlock();
    if (rc != LITHE_NATIVE_OK) return rc;
    uint8_t head[16 + MAX_FUNCTION];
    memcpy(head, &id, 8);
    memcpy(head + 8, &after, 4);
    memcpy(head + 12, &n, 4);
    memcpy(head + 16, function, n);
    proc_message(PROC_INVOKE, 0, head, 16 + n, params, size);
    return LITHE_NATIVE_OK;
}

/* Send outside the lock, after any synchronous invokes from the callback. */
static void completed(void) {
    if (editor) proc_message(PROC_COMPLETED, 0, NULL, 0, NULL, 0);
}

static uint32_t cancel(uint64_t owner, uint64_t id) {
    if (owner != OWNER) return LITHE_NATIVE_UNAVAILABLE;
    Buf result = {0};
    bool running = false;
    acquire();
    uint32_t i = find(id);
    if (!open || i == count || pending[i].cancelled) {
        unlock();
        return LITHE_NATIVE_UNAVAILABLE;
    }
    pending[i].cancelled = true;
    if (pending[i].answered) {
        result = take(i).result;
    } else {
        running = true;
    }
    unlock();
    release(&result);
    if (running) proc_message(PROC_CANCEL, 0, &id, sizeof id, NULL, 0);
    else completed();
    return LITHE_NATIVE_OK;
}

static void answer(uint64_t id, uint32_t status, const uint8_t *result, uint32_t n) {
    acquire();
    uint32_t i = find(id);
    if (i == count || pending[i].answered) {
        unlock();
        return;
    }
    Call call = take(i);
    if (!call.cancelled) {
        call.answered = true;
        call.status = status;
        if (status == LITHE_NATIVE_OK) put(&call.result, result, n);
        else call.save_error = n == 1 && result[0];
        memmove(&pending[answered + 1], &pending[answered], (count++ - answered) * sizeof *pending);
        pending[answered++] = call;
    }
    unlock();
    if (call.cancelled) completed();
}

/* Called between callbacks: a call has given up its ID before its completion
 * can submit another one, so only now can an empty queue mean we are done. */
static void finish_save(void) {
    acquire();
    for (uint32_t i = 0; i < count; i++) {
        if (pending[i].after != save) {
            unlock();
            return;
        }
    }
    draining = false;
    uint32_t result[] = {save, save_failed || proc_failed ? LITHE_NATIVE_FAILED : LITHE_NATIVE_OK};
    unlock();
    proc_message(PROC_EDITOR_READY, 0, result, sizeof result, NULL, 0);
}

/* One reply per drawing. During Save the helper must keep drawing even if
 * the window has stopped taking pages, e.g. when the tab is hidden. */
static int64_t turn(void) {
    acquire();
    Call call = {0};
    if (answered && (draining || proc_page_taken())) call = take(0);
    bool more = answered > 0;
    unlock();
    if (call.complete) {
        proc_page_settle();
        completing = draining && call.after != save;
        call.complete(view, call.id, call.status, call.result.n ? call.result.p : NULL, (uint32_t)call.result.n);
        completing = false;
        release(&call.result);
        completed();
        proc_page_again(0);
    }
    int64_t idle = proc_page_turn();
    if (draining) finish_save();
    return more && (draining || proc_page_taken()) ? 0 : idle;
}

static void handle(const ProcHeader *h, const uint8_t *p) {
    uint64_t id;
    uint32_t status, head = sizeof id + sizeof status;
    switch (h->type) {
    case PROC_SEEN: return proc_page_seen(h, p);
    case PROC_COMPLETE:
        if (h->size < head) proc_exit(64);
        memcpy(&id, p, sizeof id);
        memcpy(&status, p + sizeof id, sizeof status);
        return answer(id, status, p + head, h->size - head);
    case PROC_EDITOR_SAVE:
        if (h->size != sizeof save) proc_exit(64);
        if (h->id) proc_page_turn(); /* dispatch and publish any preceding PROC_SEEN before the boundary */
        acquire();
        memcpy(&save, p, sizeof save);
        draining = save != 0;
        save_failed = false;
        unlock();
        proc_reply(h->id, LITHE_NATIVE_OK, NULL, 0, NULL, 0);
        return;
    case PROC_FIND_VIEW:
        proc_page_settle();
        proc_reply(h->id, find_hook ? find_hook(view) : LITHE_NATIVE_UNAVAILABLE, NULL, 0, NULL, 0);
        proc_page_again(0);
        return;
    case PROC_NOTIFY: {
        uint32_t left = h->size, count = 0;
        if (!left) proc_exit(64);
        while (left) {
            uint32_t lengths[2];
            if (++count > 32 || left < sizeof lengths) proc_exit(64);
            memcpy(lengths, p, sizeof lengths);
            p += sizeof lengths;
            left -= sizeof lengths;
            uint32_t topic_len = lengths[0], payload_len = lengths[1];
            if (!topic_len || topic_len > 128 || payload_len > 4096 || topic_len + payload_len > left) proc_exit(64);
            if (notify_hook) {
                char topic[129];
                memcpy(topic, p, topic_len);
                topic[topic_len] = '\0';
                if (count == 1) proc_page_settle();
                notify_hook(view, topic, topic_len, payload_len ? p + topic_len : NULL, payload_len);
            }
            p += topic_len + payload_len;
            left -= topic_len + payload_len;
        }
        if (notify_hook) proc_page_again(0);
        if (h->id) proc_reply(h->id, LITHE_NATIVE_OK, NULL, 0, NULL, 0);
        return;
    }
    }
    proc_exit(64);
}

static char *string(const uint8_t **p, uint32_t n) {
    char *s = calloc(1, (size_t)n + 1);
    if (!s) proc_exit(70);
    memcpy(s, *p, n);
    *p += n;
    return s;
}

static int32_t open_view(void *library, void *entry, void *instance, const uint8_t *p, uint32_t n, uint64_t *features) {
    uint32_t v[5];
    if (n < sizeof v) return PROC_UPDATED;
    memcpy(v, p, sizeof v);
    if ((uint64_t)v[1] + v[2] + v[3] + v[4] != n - sizeof v) return PROC_UPDATED;
    p += sizeof v;
    char *surface = string(&p, v[1]), *locale = string(&p, v[2]), *title = string(&p, v[3]), *document = string(&p, v[4]);
    int32_t (*bind_v2)(void *, uint64_t, const char *, const char *, LitheNativeInvoke, LitheNativeCancel, uint32_t);
    int32_t (*bind_v1)(void *, uint64_t, const char *, const char *, LitheNativeInvoke);
    int32_t (*title_hook)(void *, const char *);
    int32_t (*document_hook)(void *, const char *);
    *(void **)&bind_v2 = proc_symbol(library, "lithe_native_bind_v2");
    *(void **)&bind_v1 = proc_symbol(library, "lithe_native_bind_v1");
    *(void **)&title_hook = proc_symbol(library, "lithe_native_editor_title");
    *(void **)&document_hook = proc_symbol(library, "lithe_native_editor_document");
    *(void **)&find_hook = proc_symbol(library, "lithe_native_find");
    *(void **)&notify_hook = proc_symbol(library, "lithe_native_notify");
    view = instance;
    uint32_t most = v[0] && v[0] <= MAX_CALLS ? v[0] : DEFAULT_CALLS;
    many = bind_v2;
    editor = v[4] != 0;
    limit = many ? most : 1;
    open = v[0];
    int32_t rc = 0;
    if (bind_v2) rc = bind_v2(instance, OWNER, surface, locale, invoke, cancel, most);
    else if (bind_v1) rc = bind_v1(instance, OWNER, surface, locale, invoke);
    if (rc) return PROC_NOT_BOUND;
    if (*title && title_hook && title_hook(instance, title)) return PROC_NO_TITLE;
    if (*document && (!document_hook || document_hook(instance, document))) return PROC_NO_DOCUMENT;
    free(surface);
    free(locale);
    free(title);
    free(document);
    *features = (find_hook ? PROC_CAN_FIND : 0) | (notify_hook ? PROC_CAN_NOTIFY : 0);
    proc_page_again(0); /* it draws at once, and not only when the desktop does */
    return 0;
}

static void stop(void) {
    acquire();
    open = false;
    unlock();
}

const ProcSurface proc_view = {"viva_plugin_open", open_view, proc_page_call, handle, turn, stop};
