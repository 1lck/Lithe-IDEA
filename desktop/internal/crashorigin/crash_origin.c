#include "crash_origin.h"

#include <stdatomic.h>
#include <string.h>

/* Everything a crash needs is here already: its handler may not allocate or take a lock. */
static struct library {
    struct origin_range code;
    size_t label_size;
    char label[ORIGIN_LABEL];
} libraries[ORIGIN_LIBRARIES];
static atomic_int library_count;
static struct origin_range lithe;

/* A library that is being mapped runs code already, but where it is becomes known later. */
static atomic_uintptr_t loading_thread;
static atomic_intptr_t output = -1;

struct origin_crash {
    const struct library *library;
    uintptr_t address;
};

static bool inside(struct origin_range range, uintptr_t address) { return address >= range.start && address < range.end; }

bool origin_is_lithe(uintptr_t address) { return inside(lithe, address); }

void origin_output(intptr_t file) { atomic_store(&output, file); }

bool origin_loading(const char *label, size_t n) {
    static bool installed;
    int count = atomic_load(&library_count);
    if (atomic_load(&output) == -1 || count == ORIGIN_LIBRARIES || !n || n > ORIGIN_LABEL) return false;
    if (!installed) {
        if (!origin_range(NULL, &lithe)) return false;
        origin_install();
        installed = true;
    }
    memcpy(libraries[count].label, label, n);
    libraries[count].label_size = n;
    atomic_store(&loading_thread, origin_thread());
    return true;
}

void origin_loaded(const char *file) {
    int count = atomic_load(&library_count);
    if (file && origin_range(file, &libraries[count].code)) {
        atomic_store(&library_count, count + 1);
        origin_mapped(libraries[count].code.start);
    }
    atomic_store(&loading_thread, 0);
}

/* The innermost code that belongs to a plugin or to Lithe is what crashed: system libraries
 * only did what they were asked to. */
bool origin_visit(struct origin_crash *crash, uintptr_t address) {
#if defined(__aarch64__)
    address &= 0xffffffffffff; /* system code signs the return addresses it saves */
#endif
    if (origin_is_lithe(address)) return false;
    for (int i = 0; i < atomic_load(&library_count); i++) {
        if (inside(libraries[i].code, address)) {
            *crash = (struct origin_crash){&libraries[i], address - libraries[i].code.start};
            return false;
        }
    }
    return true;
}

static char *put_text(char *at, const char *text) {
    size_t n = strlen(text);
    memcpy(at, text, n);
    return at + n;
}

static char *put_number(char *at, uint64_t n) {
    char digits[20];
    int count = 0;
    do digits[count++] = (char)('0' + n % 10); while (n /= 10);
    while (count) *at++ = digits[--count];
    return at;
}

void origin_record(uint32_t cause, const void *context) {
    static atomic_uintptr_t recorder;
    static atomic_bool done;
    uintptr_t first = 0;
    if (!atomic_compare_exchange_strong(&recorder, &first, origin_thread())) {
        /* Another thread crashed first: do not end the process before that one wrote. If it was
         * this thread, following its calls went wrong, and there is nothing to wait for. */
        while (first != origin_thread() && !atomic_load(&done)) origin_wait();
        return;
    }
    struct origin_crash crash = {NULL, 0};
    if (atomic_load(&loading_thread) == origin_thread()) crash.library = &libraries[atomic_load(&library_count)];
    origin_walk(&crash, context);
    intptr_t file = atomic_load(&output);
    if (crash.library && file != -1) {
        static char line[ORIGIN_LABEL + 96];
        memcpy(line, crash.library->label, crash.library->label_size);
        char *at = line + crash.library->label_size - 1; /* over the closing brace */
        at = put_number(put_text(at, ",\"cause\":"), cause);
        at = put_number(put_text(at, ",\"offset\":"), crash.address);
        at = put_text(at, "}\n");
        origin_write(file, line, (size_t)(at - line));
    }
    atomic_store(&done, true);
}
