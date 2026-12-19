#include "viva.h"
#include "lithe_native.h"
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#ifdef _WIN32
#include <windows.h>
#define THREAD_ID GetCurrentThreadId()
typedef DWORD Thread;
#else
#include <pthread.h>
#define THREAD_ID pthread_self()
typedef pthread_t Thread;
#endif

typedef struct {
    VivaCall call;
    Thread ui;
    uint64_t owner;
    LitheNativeInvoke invoke;
#ifdef MULTI
    LitheNativeCancel cancel;
    uint32_t max_pending;
    char capacity[16];
    int cancel_first;
    int received;
#endif
    const char *text;
    int stopped;
} Panel;

#ifndef PLAIN
static void done(void *ptr, uint64_t id, uint32_t status, const uint8_t *p, uint32_t n) {
    Panel *s = ptr;
    s->text = s->ui == THREAD_ID && id == 42 && status == LITHE_NATIVE_OK &&
              n == 4 && !memcmp(p, "true", 4) ? "delivered" : "bad reply";
}

VIVA_PLUGIN_EXPORT int32_t lithe_native_bind_v1(void *ptr, uint64_t owner,
    const char *surface, const char *locale, LitheNativeInvoke invoke) {
    Panel *s = ptr;
    if (s->ui != THREAD_ID || s->owner != owner || strcmp(locale, "zh-CN")) return 10;
    if (!strcmp(surface, "settingRegion:test")) {
        s->text = "settings";
        return 0;
    }
    if (strcmp(surface, "toolWindow:test")) return 11;
    s->invoke = invoke;
    s->text = "ready";
    return 0;
}
#endif

#ifdef MULTI
#define FIRST_ID UINT64_C(0x100000001)
#define SECOND_ID UINT64_C(0x200000001)

static void multi_done(void *ptr, uint64_t id, uint32_t status, const uint8_t *p, uint32_t n) {
    Panel *s = ptr;
    int first = s->received++ == 0;
    s->text = "bad multi reply";
    if (s->ui != THREAD_ID || status != LITHE_NATIVE_OK || n != 1 ||
        id != (first ? SECOND_ID : FIRST_ID) || *p != (first ? '2' : '1') ||
        s->cancel(s->owner, id) != LITHE_NATIVE_UNAVAILABLE) return;
    if (s->cancel_first) {
        if (first && s->cancel(s->owner, FIRST_ID) == LITHE_NATIVE_OK)
            s->text = "cancelled";
    } else {
        s->text = first ? "second" : "both";
    }
}

VIVA_PLUGIN_EXPORT int32_t lithe_native_bind_v2(void *ptr, uint64_t owner,
    const char *surface, const char *locale, LitheNativeInvoke invoke,
    LitheNativeCancel cancel, uint32_t max_pending) {
    Panel *s = ptr;
    if (s->ui != THREAD_ID || s->owner != owner || strcmp(locale, "zh-CN") ||
        !max_pending || max_pending > 256 || !cancel || !invoke) return 20;
    s->cancel = cancel;
    s->invoke = invoke;
    s->max_pending = max_pending;
    if (!strcmp(surface, "toolWindow:capacity") || !strcmp(surface, "settingRegion:capacity")) {
        s->text = "capacity";
        return 0;
    }
    s->cancel_first = !strcmp(surface, "toolWindow:cancel");
    if (max_pending != 2 || (!s->cancel_first && strcmp(surface, "toolWindow:test"))) return 21;
    s->text = "multi";
    return 0;
}

static uint32_t submit(Panel *s, uint64_t id, uint8_t value) {
    return s->invoke(s->owner, id, "test", 4, &value, 1, multi_done);
}
#endif

static VivaStatus draw(VivaCtx ctx, void *ptr) {
    Panel *s = ptr;
#ifdef MULTI
    if (!strcmp(s->text, "capacity")) {
        uint32_t id = 1;
        for (; id <= s->max_pending; ++id) {
            if (submit(s, id, '1') != LITHE_NATIVE_OK) break;
        }
        snprintf(s->capacity, sizeof(s->capacity), "full:%u", (unsigned)s->max_pending);
        s->text = id == s->max_pending + 1 &&
                  submit(s, 1, '2') == LITHE_NATIVE_DUPLICATE &&
                  submit(s, id, '3') == LITHE_NATIVE_BUSY ? s->capacity : "bad capacity";
    }
    if (!strcmp(s->text, "multi")) {
        s->text = submit(s, FIRST_ID, '1') == LITHE_NATIVE_OK &&
                  submit(s, FIRST_ID, '3') == LITHE_NATIVE_DUPLICATE &&
                  submit(s, SECOND_ID, '2') == LITHE_NATIVE_OK &&
                  submit(s, 3, '3') == LITHE_NATIVE_BUSY ? "parallel" : "bad multi request";
    }
#endif
#ifndef PLAIN
    if (!strcmp(s->text, "ready")) {
        uint8_t json[] = "{}";
        char name[] = "test";
        uint32_t a = s->invoke(s->owner, 42, name, 4, json, 2, done);
        uint32_t b = s->invoke(s->owner, 43, name, 4, json, 2, done);
        memset(json, 0, sizeof(json));
        memset(name, 0, sizeof(name));
        s->text = a == LITHE_NATIVE_OK && b == LITHE_NATIVE_BUSY ? "waiting" : "bad request";
    }
#endif
    return viva_text(s->call, ctx, 1, s->text, (uint32_t)strlen(s->text));
}

static VivaStatus stop(void *ptr) {
    Panel *s = ptr;
    s->stopped++;
    return s->ui == THREAD_ID ? VIVA_OK : VIVA_ERR_INTERNAL;
}

static VivaStatus destroy(void *ptr) {
    Panel *s = ptr;
    int valid = s->stopped == 1 && s->ui == THREAD_ID;
    free(s);
    return valid ? VIVA_OK : VIVA_ERR_INTERNAL;
}

static const VivaPlugin plugin = {
    VIVA_ABI_MAJOR, VIVA_ABI_MINOR, sizeof(VivaPlugin), VIVA_BUILD_ID,
    0, draw, stop, destroy
};

VIVA_PLUGIN_EXPORT VivaStatus viva_plugin_open(VivaCall call, uint64_t abi, uint64_t owner,
    uint64_t generation, const VivaPlugin **table, void **instance) {
#ifdef BAD_ABI
    static const VivaPlugin incompatible = { .major = VIVA_ABI_MAJOR + 1 };
    static Panel unused;
    *table = &incompatible;
    *instance = &unused;
    return VIVA_OK;
#else
    Panel *s = calloc(1, sizeof(Panel));
    if (!s) return VIVA_ERR_INTERNAL;
    s->call = call;
    s->ui = THREAD_ID;
    s->owner = owner;
#ifdef BENCHMARK_IMAGE
    s->text = BENCHMARK_IMAGE;
#else
    s->text = "plain";
#endif
    *table = &plugin;
    *instance = s;
    return VIVA_OK;
#endif
}
