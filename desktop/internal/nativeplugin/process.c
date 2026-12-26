//go:build cgo

/* One plugin library alone in a process. proc_main takes the process over before Go
 * starts, so it costs neither a Go runtime nor a second executable to sign and ship.
 * Everything runs on the main thread, which is the UI thread the library's contract
 * asks for; only proc_again and proc_message may be called from others, and by the library
 * a redraw and V_OP_AFTER. */
#include "process_local.h"

atomic_bool proc_bound, proc_woken;
bool proc_failed;
uint64_t proc_phase;

static const ProcSurface *const *surfaces, *surface;
static const VPlugin *viva;
static void *instance;
static Buf incoming, replies;

void proc_message(uint32_t type, int32_t status, const void *a, size_t an, const void *b, size_t bn) {
    ProcHeader h = {type, (uint32_t)(an + bn), 0, status};
    const ProcPart parts[PROC_PARTS] = {{&h, sizeof h}, {a, an}, {b, bn}};
    proc_send(parts, bn ? 3 : an ? 2 : 1);
}

void proc_reply(uint32_t id, int32_t status, const void *a, size_t an, const void *b, size_t bn) {
    if (!id) return;
    ProcHeader h = {PROC_REPLY, (uint32_t)(an + bn), id, status};
    put(&replies, &h, sizeof h);
    put(&replies, a, an);
    put(&replies, b, bn);
}

void proc_fail(const char *what, int32_t status) {
    if (!proc_failed) proc_message(PROC_FAILED, status, what, strlen(what), NULL, 0);
    proc_failed = true;
}

bool proc_again(void) {
    if (!atomic_load(&proc_bound)) return false;
    if (!atomic_exchange(&proc_woken, true) && !proc_ui_thread()) proc_wake();
    return true;
}

/* What the library asked to be called back for after a drawing, from any thread. */
enum { MAX_DEFERRED = 4096 };
typedef struct { uint64_t token; VOnAfter call; void *user; } Deferred;
static Buf deferred; /* by token */
static uint64_t last_token;
static bool over;
static atomic_flag lock = ATOMIC_FLAG_INIT;

static void acquire(void) { while (atomic_flag_test_and_set_explicit(&lock, memory_order_acquire)) {} }
static void unlock(void) { atomic_flag_clear_explicit(&lock, memory_order_release); }

static void forget(size_t i) {
    Deferred *all = (Deferred *)deferred.p;
    deferred.n -= sizeof *all;
    memmove(&all[i], &all[i + 1], deferred.n - i * sizeof *all);
}

static int32_t after(const VAfter *a, uint64_t *token) {
    if (!a || a->size < sizeof *a || a->reserved || !a->callback || !token) return V_INVALID;
    if (a->owner != OWNER || a->generation != GENERATION) return V_STALE;
    Deferred d = {.user = a->user};
    memcpy(&d.call, &a->callback, sizeof d.call);
    int32_t rc = V_OK;
    acquire();
    if (over) rc = V_STALE;
    else if (deferred.n >= MAX_DEFERRED * sizeof d) rc = V_LIMIT;
    else *token = d.token = ++last_token, put(&deferred, &d, sizeof d);
    unlock();
    if (rc == V_OK) (void)proc_again();
    return rc;
}

static int32_t cancel_after(const VCancelAfter *a) {
    if (!a || a->size < sizeof *a || a->reserved) return V_INVALID;
    if (a->owner != OWNER || a->generation != GENERATION) return V_STALE;
    acquire();
    const Deferred *all = (const Deferred *)deferred.p;
    for (size_t i = 0; i < deferred.n / sizeof *all; i++)
        if (all[i].token == a->token) {
            forget(i);
            break;
        }
    unlock();
    return V_OK;
}

/* Those that are added meanwhile wait for the next drawing. */
static void run_deferred(void) {
    acquire();
    uint64_t last = last_token;
    while (deferred.n && ((const Deferred *)deferred.p)->token <= last) {
        const Deferred d = *(const Deferred *)deferred.p;
        forget(0);
        unlock();
        d.call(OWNER, GENERATION, d.token, d.user);
        acquire();
    }
    unlock();
}

int32_t proc_draw(void) {
    proc_phase = PROC_DECLARE;
    int32_t rc = viva->draw(PROC_DECLARE, instance);
    proc_phase = 0;
    if (rc == V_OK) run_deferred();
    return rc;
}

/* The VivaCall the library gets. */
static int32_t host_call(uint64_t ctx, uint32_t op, const void *args, void *out) {
    if (op == V_OP_REDRAW && args) return ((const VRedraw *)args)->owner == OWNER && proc_again() ? V_OK : V_STALE;
    if (op == V_OP_AFTER) return after(args, out);
    if (op == V_OP_CANCEL_AFTER) return cancel_after(args);
    if (!proc_ui_thread()) return V_WRONG_THREAD;
    if (!proc_phase || ctx != proc_phase) return V_STALE;
    return args ? surface->call(ctx, op, args, out) : V_INVALID;
}

static bool descriptor_valid(const VPlugin *p, uint64_t features) {
    return p && p->major == V_MAJOR && p->minor == V_MINOR && p->size == sizeof *p && p->build == V_BUILD && !(p->features & ~features) &&
        p->draw && p->stop && p->destroy;
}

/* A surface with a contract of its own names a descriptor, which says before any of its
 * code runs that the library was built for this Viva. */
static bool library_valid(const VPlugin *descriptor, VOpen open, void *bind) {
    return descriptor && !((uintptr_t)descriptor % _Alignof(VPlugin)) && proc_same_image(descriptor, (const char *)(descriptor + 1) - 1) &&
        proc_same_image(descriptor, (void *)open) && proc_same_image(descriptor, bind) && descriptor_valid(descriptor, 0);
}

static const ProcSurface *surface_of(const char *entry) {
    for (const ProcSurface *const *s = surfaces; *s; s++)
        if (!strcmp((*s)->entry, entry)) return *s;
    return NULL;
}

static char *string_of(const uint8_t *p, uint32_t n) {
    char *t = malloc((size_t)n + 1);
    if (!t) proc_exit(70);
    memcpy(t, p, n);
    t[n] = 0;
    return t;
}

static int32_t open_library(const uint8_t *p, uint32_t n, uint64_t *features) {
    uint32_t v[4]; /* version and the lengths of the path, the descriptor symbol and the entry point */
    if (n < sizeof v) return PROC_UPDATED;
    memcpy(v, p, sizeof v);
    if (v[0] != PROC_VERSION || (uint64_t)v[1] + v[2] + v[3] > n - sizeof v) return PROC_UPDATED;
    p += sizeof v;
    char *path = string_of(p, v[1]), *symbol = string_of(p + v[1], v[2]), *entry = string_of(p + v[1] + v[2], v[3]);
    uint32_t used = v[1] + v[2] + v[3];
    surface = surface_of(entry);
    if (!surface) return PROC_UPDATED;
    void *library = proc_load(path);
    if (!library) return PROC_NOT_LOADED;
    VOpen open = (VOpen)proc_symbol(library, "viva_plugin_open");
    void *bind = proc_symbol(library, entry);
    if (!open || !bind) return PROC_NO_ENTRY;
    if (*symbol && !library_valid(proc_symbol(library, symbol), open, bind)) return PROC_OTHER_VIVA;
    uint64_t allowed = *symbol ? 0 : V_FEATURE_REDRAW;
    free(path);
    free(symbol);
    free(entry);
    uint64_t abi = V_MAJOR | (uint64_t)V_MINOR << 16 | (uint64_t)V_BUILD << 32 | (uint64_t)V_FEATURE_REDRAW << 48;
    if (open(host_call, abi, OWNER, GENERATION, &viva, &instance) != V_OK || !instance || !descriptor_valid(viva, allowed)) return PROC_REFUSED;
    int32_t rc = surface->open(library, bind, instance, p + used, n - (uint32_t)sizeof v - used, features);
    if (!rc) atomic_store(&proc_bound, true);
    return rc;
}

static void handle(const ProcHeader *h, const uint8_t *p) {
    if (atomic_load(&proc_bound) && h->type != PROC_OPEN) return surface->handle(h, p);
    uint64_t features = 0;
    int32_t rc = surface || h->type != PROC_OPEN ? PROC_REFUSED : open_library(p, h->size, &features);
    proc_reply(h->id, rc, &features, sizeof features, NULL, 0);
}

static void quit(void) {
    proc_exit_soon(); /* a library that does not stop must not outlive its surface */
    if (atomic_load(&proc_bound)) {
        if (surface->stop) surface->stop();
        atomic_store(&proc_bound, false);
    }
    acquire();
    over = true;
    unlock();
    if (viva && instance) {
        (void)viva->stop(instance);
        (void)viva->destroy(instance);
    }
    proc_exit(0);
}

/* Handles everything that arrived, so that a key typed into a flood of output waits
 * for one short turn at most. */
static void receive(void) {
    for (;;) {
        reserve(&incoming, 16 << 10);
        ptrdiff_t n = proc_receive(incoming.p + incoming.n, incoming.cap - incoming.n);
        if (n < 0) quit();
        if (!n) break;
        incoming.n += (size_t)n;
        size_t at = 0;
        ProcHeader h;
        while (incoming.n - at >= sizeof h) {
            memcpy(&h, incoming.p + at, sizeof h);
            if (h.size > PROC_MAX_MESSAGE) proc_exit(64);
            if (incoming.n - at - sizeof h < h.size) {
                reserve(&incoming, h.size);
                break;
            }
            handle(&h, incoming.p + at + sizeof h);
            at += sizeof h + h.size;
        }
        memmove(incoming.p, incoming.p + at, incoming.n -= at);
    }
    trim(&incoming);
}

void proc_run(const ProcSurface *const *known) {
    surfaces = known;
    for (;;) {
        receive();
        /* Work left over from this turn runs at once, but only after new input. */
        int64_t idle = atomic_load(&proc_bound) ? surface->turn() : -1;
        if (replies.n) {
            const ProcPart part = {replies.p, replies.n};
            proc_send(&part, 1);
            replies.n = 0;
            trim(&replies);
        }
        proc_wait(idle);
    }
}
