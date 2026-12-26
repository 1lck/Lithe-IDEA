#include "viva.h"
#include "lithe_native_terminal.h"
#include <math.h>
#include <stddef.h>
#include <stdlib.h>
#include <string.h>

typedef struct {
    VivaCall call;
    uint64_t owner;
    LitheTerminalStreamV1 stream;
    int32_t (*wake)(uint64_t);
    int32_t (*emit)(uint64_t, const uint8_t *, uint32_t);
    int32_t (*update)(uint64_t, const uint8_t *, uint32_t);
    int bound, settings, started, closing, stopped, visible, rejected, bad_caret;
    uint32_t offset;
    LitheTerminalExtrasV1 extras;
    uint8_t *history;
    uint32_t history_len;
    uint8_t *config;
    uint32_t config_len;
    int bad_text, refuse;
    uint8_t glyph;
} Term;

static int32_t event(Term *t, const char *text) {
    uint8_t buf[64];
    uint32_t n = (uint32_t)strlen(text);
    memcpy(buf, text, n);
    int32_t rc = t->emit(t->owner, buf, n);
    memset(buf, 0, n); /* host must copy before returning */
    return rc;
}

static int32_t prefill(void *ptr, const uint8_t *text, uint32_t len) {
    Term *t = ptr;
    if (!text || !len || len > LITHE_TERM_MAX_TEXT || t->started || t->closing) return LITHE_TERM_INVALID;
    uint32_t n = 1;
    if (t->stream.write && (t->stream.write(t->owner, text, len, &n) != LITHE_TERM_GONE || n))
        return LITHE_TERM_FAILED;
    uint8_t *history = malloc(len);
    if (!history) return LITHE_TERM_FAILED;
    memcpy(history, text, len);
    free(t->history);
    t->history = history;
    t->history_len = len;
    return event(t, "{\"event\":\"prefill\"}");
}

static int32_t output(Term *t, const uint8_t *src, uint32_t len, uint8_t *dst, uint32_t cap, uint32_t *n) {
    if (!t->started || !dst || !cap || cap > LITHE_TERM_MAX_TEXT || !n || *n) return LITHE_TERM_INVALID;
    if (t->bad_text == 1) { *n = UINT32_MAX; return LITHE_TERM_OK; }
    if (t->bad_text == 2) { dst[0] = 0xff; *n = 1; return LITHE_TERM_OK; }
    if (t->bad_text == 3) { dst[0] = 0x1b; *n = 1; return LITHE_TERM_OK; }
    uint32_t pos = len > cap ? len - cap : 0;
    while (pos < len && (src[pos] & 0xc0) == 0x80) pos++;
    *n = len - pos;
    if (*n) memcpy(dst, src + pos, *n);
    return t->refuse ? LITHE_TERM_LATER : LITHE_TERM_OK;
}

static int32_t snapshot(void *ptr, uint8_t *dst, uint32_t cap, uint32_t *n) {
    Term *t = ptr;
    return output(t, t->history, t->history_len, dst, cap, n);
}

static int32_t copy_text(void *ptr, uint8_t *dst, uint32_t cap, uint32_t *n) {
    Term *t = ptr;
    if (t->closing) return LITHE_TERM_GONE;
    return output(t, (const uint8_t *)"selection", 9, dst, cap, n);
}

static int32_t clear_text(void *ptr) {
    Term *t = ptr;
    if (!t->started || t->closing) return LITHE_TERM_GONE;
    t->history_len = 0;
    if (t->glyph) t->glyph = 'C';
    return event(t, "{\"event\":\"clear\"}");
}

static int32_t find_text(void *ptr) {
    Term *t = ptr;
    if (!t->started || t->closing) return LITHE_TERM_GONE;
    if (t->glyph) t->glyph = 'F';
    return event(t, "{\"event\":\"find\"}");
}

#ifdef LEGACY_FIND
VIVA_PLUGIN_EXPORT int32_t lithe_native_find(void *ptr) {
    Term *t = ptr;
    if (event(t, "{\"event\":\"legacy\"}")) return 4;
    return t->refuse ? 3 : 0;
}
#endif

static int32_t viewport(void *ptr, const LitheViewportV1 *v) {
    Term *t = ptr;
    if (t->closing || v->size != sizeof *v || v->abi != 1 || v->scale != 2 ||
        v->origin_x != 12 || v->origin_y != 34 ||
        v->width != 640 || v->height != 240 || v->width_px != 1280 ||
        v->height_px != 480 || v->visible != v->focused) return LITHE_TERM_INVALID;
    t->visible = v->visible;
    if (!t->stream.resize) return LITHE_TERM_OK;
    uint32_t n = 42;
    if (!t->started && (t->stream.write(t->owner, (const uint8_t *)"x", 1, &n) != LITHE_TERM_GONE || n))
        return LITHE_TERM_FAILED;
    if (t->stream.resize(t->owner, 0, 0, 0, 0) != LITHE_TERM_INVALID) return LITHE_TERM_FAILED;
    return t->stream.resize(t->owner, 80, 12, v->width_px, v->height_px);
}

static int32_t caret(void *ptr, LitheTerminalCaretV1 *out) {
    Term *t = ptr;
    if (out->size != sizeof *out || out->abi != 1) return LITHE_TERM_INVALID;
    if (!t->started) return LITHE_TERM_LATER;
    out->x = 24.5f;
    out->y = 44;
    out->width = t->bad_caret ? NAN : 21;
    out->height = 22;
    return LITHE_TERM_OK;
}

static int32_t configure(void *ptr, const uint8_t *config, uint32_t len) {
    static const char reject[] = "{\"reject\":true}";
    Term *t = ptr;
    if (!config || !len || t->closing) return LITHE_TERM_INVALID;
    if (len == sizeof reject - 1 && !memcmp(config, reject, len)) return LITHE_TERM_FAILED;
    return event(t, t->started ? "{\"event\":\"reconfigure\"}" : "{\"event\":\"configure\"}");
}

static int32_t start(void *ptr, const uint8_t *plan, uint32_t n) {
    Term *t = ptr;
    const char *want = t->stream.read ? "{}" : "{\"argv\":[\"a b\"]}";
    if (t->started++ || t->closing || t->visible || n != strlen(want) || memcmp(want, plan, n))
        return LITHE_TERM_INVALID;
    if (t->rejected) return LITHE_TERM_FAILED;
    /* The host must dispatch its bind-time copy, not reread plugin memory. */
    memset(&t->extras, 0, sizeof t->extras);
    if (event(t, "[]") != LITHE_TERM_INVALID || event(t, "{\"bad\":\"\xff\"}") != LITHE_TERM_INVALID ||
        t->emit(t->owner, NULL, 1) != LITHE_TERM_INVALID || t->wake(t->owner)) return LITHE_TERM_FAILED;
    return event(t, "{\"event\":\"ready\"}");
}

static int32_t pump(void *ptr, uint32_t flags, uint32_t budget) {
    Term *t = ptr;
    if ((!t->started && !t->closing) || budget != 2000) return LITHE_TERM_INVALID;
    if (t->glyph) {
        if (!t->stream.read) return LITHE_TERM_OK;
        uint32_t n = 0;
        uint8_t byte;
        int32_t rc = t->stream.read(t->owner, &byte, 1, &n);
        if (rc == LITHE_TERM_LATER && !n) return LITHE_TERM_OK;
        if (rc || n != 1) return LITHE_TERM_FAILED;
        t->glyph = byte; /* No wake on ordinary read progress. */
        return LITHE_TERM_OK;
    }
    if (flags == LITHE_TERM_TICK) return t->wake(t->owner);
    if (!t->stream.read) return LITHE_TERM_UNSUPPORTED;
    static const uint8_t reply[] = {0x1b, 0, 0xff, 'R'};
    uint32_t n = 42;
    if (flags == LITHE_TERM_READABLE) {
        uint8_t data[4];
        if (t->stream.read(t->owner, NULL, 1, &n) != LITHE_TERM_INVALID || n ||
            t->stream.read(t->owner, data, UINT32_MAX, &n) != LITHE_TERM_INVALID || n ||
            t->stream.write(t->owner, data, 1, NULL) != LITHE_TERM_INVALID) return LITHE_TERM_FAILED;
        int32_t rc = t->stream.read(t->owner, data, sizeof data, &n);
        if (t->closing) return rc == LITHE_TERM_EOF && !n ? event(t, "{\"event\":\"drained\"}") : LITHE_TERM_FAILED;
        if (rc || n != 2 || data[0] != 0xff || data[1] != 0) return LITHE_TERM_FAILED;
        rc = t->stream.write(t->owner, reply, sizeof reply, &n);
        return rc == LITHE_TERM_LATER && !n ? LITHE_TERM_OK : LITHE_TERM_FAILED;
    }
    if (flags != LITHE_TERM_WRITABLE || t->offset >= sizeof reply) return LITHE_TERM_INVALID;
    int32_t rc = t->stream.write(t->owner, reply + t->offset, sizeof reply - t->offset, &n);
    if (rc || n != 1) return LITHE_TERM_FAILED;
    t->offset += n;
    return LITHE_TERM_OK;
}

static int32_t begin_close(void *ptr, uint32_t reason) {
    Term *t = ptr;
    uint32_t n = 99;
    if (!t->bound || t->closing++ || (reason && reason != 7)) return LITHE_TERM_INVALID;
    if (t->stream.write && (t->stream.write(t->owner, (const uint8_t *)"x", 1, &n) != LITHE_TERM_GONE || n ||
        t->stream.resize(t->owner, 1, 1, 1, 1) != LITHE_TERM_GONE)) return LITHE_TERM_FAILED;
    /* Cancellation revokes delivery but must not prevent native cleanup. */
    int32_t rc = event(t, "{\"event\":\"closing\"}");
    return rc == LITHE_TERM_GONE ? LITHE_TERM_OK : rc;
}

static VivaStatus draw(VivaCtx ctx, void *ptr) {
    Term *t = ptr;
    if (t->settings) {
#ifdef SETTINGS_EDIT
        uint32_t clicked = 0;
        VivaStatus rc = viva_button_variant(t->call, ctx, 1, VIVA_BUTTON_GHOST, "Set history", 11, &clicked);
        if (rc != VIVA_OK) return rc;
        if (clicked) {
            const char patch[] = "{\"scrollback\":2000}";
            if (t->update(t->owner, (const uint8_t *)patch, sizeof patch - 1) != LITHE_TERM_OK)
                return VIVA_ERR_INTERNAL;
        }
        if (t->config && strstr((const char *)t->config, "\"scrollback\":{\"value\":2000,"))
            return viva_text(t->call, ctx, 2, "Updated", 7);
        return VIVA_OK;
#endif
        if (t->config && t->config_len) {
            return viva_text(t->call, ctx, 1, (const char *)t->config, t->config_len);
        }
        return viva_text(t->call, ctx, 1, "settings", 8);
    }
    if (!t->visible || !t->started || t->closing) return VIVA_ERR_INTERNAL;
    if (t->glyph) return viva_text(t->call, ctx, 1, (const char *)&t->glyph, 1);
    return viva_text(t->call, ctx, 1, "terminal", 8);
}

static VivaStatus stop(void *ptr) {
    Term *t = ptr;
    t->stopped++;
    if (t->settings) {
        if (t->update && t->update(t->owner, (const uint8_t *)"{}", 2) != LITHE_TERM_GONE)
            return VIVA_ERR_INTERNAL;
        return VIVA_OK;
    }
    if (t->closing != t->bound || t->started > 1 || (t->wake &&
        (t->wake(t->owner) != LITHE_TERM_GONE || event(t, "{}") != LITHE_TERM_GONE))) return VIVA_ERR_INTERNAL;
    return VIVA_OK;
}

static VivaStatus destroy(void *ptr) {
    Term *t = ptr;
    int valid = t->stopped == 1;
    free(t->history);
    free(t->config);
    free(t);
    return valid ? VIVA_OK : VIVA_ERR_INTERNAL;
}

/* Export the actual table, not a pointer or a function. The fixture builders
 * derive the suffix from the viva.h they pass to the compiler. */
#define VIVA_TABLE_NAME(sha) lithe_native_terminal_viva_v1_##sha
#define VIVA_TABLE(sha) VIVA_TABLE_NAME(sha)
#ifdef BAD_HEADER
#undef TEST_VIVA_SHA256
#define TEST_VIVA_SHA256 0000000000000000000000000000000000000000000000000000000000000000
#endif
#ifdef OLD_BUILD
#undef VIVA_BUILD_ID
#define VIVA_BUILD_ID 1u
#endif
#ifdef BAD_MAJOR
#undef VIVA_ABI_MAJOR
#define VIVA_ABI_MAJOR 2u
#endif
#ifdef BAD_MINOR
#undef VIVA_ABI_MINOR
#define VIVA_ABI_MINOR 0u
#endif
#ifndef TEST_VIVA_SIZE
#define TEST_VIVA_SIZE sizeof(VivaPlugin)
#endif
#ifndef TEST_VIVA_FEATURES
#define TEST_VIVA_FEATURES 0
#endif
#ifndef TEST_VIVA_DRAW
#define TEST_VIVA_DRAW draw
#endif
#ifdef NO_DESCRIPTOR
static
#else
VIVA_PLUGIN_EXPORT
#endif
const VivaPlugin VIVA_TABLE(TEST_VIVA_SHA256) = {
    VIVA_ABI_MAJOR, VIVA_ABI_MINOR, TEST_VIVA_SIZE, VIVA_BUILD_ID,
    TEST_VIVA_FEATURES, TEST_VIVA_DRAW, stop, destroy
};

VIVA_PLUGIN_EXPORT VivaStatus viva_plugin_open(VivaCall call, uint64_t abi, uint64_t owner,
    uint64_t generation, const VivaPlugin **table, void **instance) {
#ifdef CRASH_ON_OPEN
    *(volatile char *)1 = 0;
#endif
    if ((abi & 0xffff) != VIVA_ABI_MAJOR || ((abi >> 16) & 0xffff) != VIVA_ABI_MINOR ||
        ((abi >> 32) & 0xffff) != VIVA_BUILD_ID) return VIVA_ERR_INCOMPATIBLE;
#ifdef BAD_RETURNED_TABLE
    /* No allocation: capi must not call even destroy on a mismatched table. */
    static const VivaPlugin wrong = {VIVA_ABI_MAJOR, VIVA_ABI_MINOR, sizeof(VivaPlugin), 1,
                                     0, draw, stop, destroy};
    static Term unused;
    *instance = &unused;
    *table = &wrong;
#else
    Term *t = calloc(1, sizeof *t);
    if (!t) return VIVA_ERR_INTERNAL;
    t->owner = owner;
    t->call = call;
    *instance = t;
    *table = &VIVA_TABLE(TEST_VIVA_SHA256);
#endif
    return VIVA_OK;
}

VIVA_PLUGIN_EXPORT int32_t lithe_native_terminal_bind_v1(void *ptr, const LitheTerminalHostV1 *h,
    uint32_t capacity, LitheTerminalPluginV1 *out) {
    Term *t = ptr;
    char selection[256];
    if (!h || h->size != sizeof *h || h->abi != 1 || !h->binding || h->binding != t->owner ||
        !h->wake || !h->emit || h->surface || !h->selection || h->selection_len >= sizeof selection ||
        (h->required & ~h->allowed) || !out || capacity != sizeof *out || h->wake(h->binding) != LITHE_TERM_GONE) return LITHE_TERM_INVALID;
    for (uint32_t i = 0; i < capacity; ++i) if (((uint8_t *)out)[i]) return LITHE_TERM_INVALID;
    memcpy(selection, h->selection, h->selection_len);
    selection[h->selection_len] = 0;
    if (!strstr(selection, "\"surface\":\"canvas\"") || !strstr(selection, "\"provider\":\"test\"")) return LITHE_TERM_INVALID;
    if (h->stream) {
        if (!strstr(selection, "\"session\":\"stream\"") || h->stream->abi != 1 || h->stream->size != sizeof *h->stream ||
            !h->stream->read || !h->stream->write || !h->stream->resize) return LITHE_TERM_INVALID;
        t->stream = *h->stream;
    } else if (!strstr(selection, "\"session\":\"managed\"")) return LITHE_TERM_INVALID;
    t->wake = h->wake;
    t->emit = h->emit;
    *out = (LitheTerminalPluginV1){sizeof *out, 1, h->stream ? LITHE_TERM_STREAM : LITHE_TERM_MANAGED,
                                   start, viewport, pump, begin_close, NULL, configure, caret};
#define VARIANT(x) strstr(selection, "\"variant\":\"" x "\"")
    out->features |= LITHE_TERM_INTERACTIVE | LITHE_TERM_HIDDEN_START;
    if (VARIANT("ops-frame")) t->glyph = '0';
    if (VARIANT("reject")) return LITHE_TERM_FAILED;
    if (VARIANT("short")) out->size = offsetof(LitheTerminalPluginV1, extras) - 1;
    else if (VARIANT("truncated")) out->size--;
    else if (VARIANT("oversize")) out->size++;
    else if (VARIANT("abi")) out->abi++;
    else if (VARIANT("mixed")) out->features = LITHE_TERM_STREAM | LITHE_TERM_MANAGED;
    else if (VARIANT("unknown")) out->features |= LITHE_TERM_REQUIRE(1u << 16) | (1u << 16);
    else if (VARIANT("unadvertised-required")) out->features |= LITHE_TERM_REQUIRE(LITHE_TERM_COPY);
    else if (VARIANT("wrong")) out->features = LITHE_TERM_STREAM;
    else if (VARIANT("extras")) out->extras = &t->extras;
    else if (VARIANT("start")) out->start = NULL;
    else if (VARIANT("viewport")) out->viewport = NULL;
    else if (VARIANT("pump")) out->pump = NULL;
    else if (VARIANT("close")) out->begin_close = NULL;
    else {
        if (VARIANT("prefix")) out->size = offsetof(LitheTerminalPluginV1, extras);
        if (VARIANT("no-configure")) out->configure = NULL;
        if (VARIANT("no-caret")) out->caret = NULL;
        t->bad_caret = VARIANT("bad-caret") != NULL;
        if (VARIANT("extras-prefix")) out->size = offsetof(LitheTerminalPluginV1, configure);
        if (VARIANT("unknown-optional")) out->features |= UINT64_C(1) << 31;
        if (strstr(selection, "\"variant\":\"ops")) {
            const uint32_t ops = LITHE_TERM_FIND | LITHE_TERM_COPY | LITHE_TERM_CLEAR | LITHE_TERM_RETAINED_TEXT;
            out->features |= ops | (1u << 22);
            t->extras = (LitheTerminalExtrasV1){sizeof t->extras, 1, find_text, copy_text, clear_text, snapshot, prefill};
            out->extras = &t->extras;
            if (VARIANT("ops-short")) t->extras.size--;
            else if (VARIANT("ops-long")) t->extras.size++;
            else if (VARIANT("ops-abi")) t->extras.abi++;
            else if (VARIANT("ops-prefix")) out->size = offsetof(LitheTerminalPluginV1, extras);
            else if (VARIANT("ops-null")) out->extras = NULL;
            else if (VARIANT("ops-no-find")) t->extras.find = NULL;
            else if (VARIANT("ops-no-copy")) t->extras.copy = NULL;
            else if (VARIANT("ops-no-clear")) t->extras.clear = NULL;
            else if (VARIANT("ops-no-snapshot")) t->extras.snapshot = NULL;
            else if (VARIANT("ops-no-prefill")) t->extras.prefill = NULL;
            else if (VARIANT("ops-undeclared")) out->features &= ~(uint64_t)LITHE_TERM_COPY;
            else {
                if (VARIANT("ops-policy") && (h->allowed != ops || h->required != LITHE_TERM_COPY)) return LITHE_TERM_INVALID;
                if (VARIANT("ops-needs-copy")) out->features |= LITHE_TERM_REQUIRE(LITHE_TERM_COPY);
                if (VARIANT("ops-long-text")) t->bad_text = 1;
                if (VARIANT("ops-invalid-text")) t->bad_text = 2;
                if (VARIANT("ops-control")) t->bad_text = 3;
                if (VARIANT("ops-refuse")) t->refuse = 1;
                t->bound = 1;
            }
            return LITHE_TERM_OK;
        }
        t->rejected = VARIANT("fail-start") != NULL;
        t->bound = 1;
    }
    return LITHE_TERM_OK;
}

#ifndef NO_SETTINGS
static int32_t settings_configure(void *ptr, const uint8_t *config, uint32_t len) {
    Term *t = ptr;
    if (!t->settings || !config || !len || len > LITHE_TERM_MAX_TEXT) return LITHE_TERM_INVALID;
    uint8_t *copy = malloc(len + 1);
    if (!copy) return LITHE_TERM_FAILED;
    memcpy(copy, config, len);
    copy[len] = 0;
    free(t->config);
    t->config = copy;
    t->config_len = len;
    if (strstr((const char *)copy, "\"reject\":true")) return LITHE_TERM_FAILED;
    if (strstr((const char *)copy, "\"trigger\":true")) {
        const char bad[] = "[]";
        if (t->update(t->owner, (const uint8_t *)bad, sizeof bad - 1) != LITHE_TERM_INVALID)
            return LITHE_TERM_FAILED;
        const char patch[] = "{\"scrollback\":2000}";
        uint8_t buf[32];
        memcpy(buf, patch, sizeof patch - 1);
        int32_t rc = t->update(t->owner, buf, sizeof patch - 1);
        memset(buf, 0, sizeof patch - 1);
        return rc;
    }
    return LITHE_TERM_OK;
}

VIVA_PLUGIN_EXPORT int32_t lithe_native_terminal_settings_bind_v1(void *ptr,
    const LitheTerminalSettingsHostV1 *h, uint32_t capacity, LitheTerminalSettingsPluginV1 *out) {
    Term *t = ptr;
    if (!t || t->bound || t->settings || !h || h->size != sizeof *h || h->abi != LITHE_TERM_ABI ||
        !h->binding || h->binding != t->owner || !h->update || !out || capacity != sizeof *out ||
        h->update(h->binding, (const uint8_t *)"{}", 2) != LITHE_TERM_GONE) return LITHE_TERM_INVALID;
    for (uint32_t i = 0; i < capacity; ++i) if (((uint8_t *)out)[i]) return LITHE_TERM_INVALID;
#ifdef REJECT_SETTINGS_BIND
    return LITHE_TERM_FAILED;
#endif
    t->update = h->update;
    *out = (LitheTerminalSettingsPluginV1){sizeof *out, LITHE_TERM_ABI, settings_configure};
#ifdef BAD_SETTINGS_SIZE
    out->size--;
#elif defined(BAD_SETTINGS_ABI)
    out->abi++;
#elif defined(BAD_SETTINGS_CONFIGURE)
    out->configure = NULL;
#else
    t->settings = 1;
#endif
    return LITHE_TERM_OK;
}
#endif
