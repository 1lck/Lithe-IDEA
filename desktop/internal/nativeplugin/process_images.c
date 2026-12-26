//go:build cgo

/* The images of a library. Their bytes go to the desktop at once and are not kept here. */
#include "process_model.h"

enum { MAX_PATH_BYTES = 4096 };

static uint64_t live[PROC_MAX_IMAGES], last;
static uint32_t count;
static size_t sent; /* bytes since the last page */

static uint32_t find(uint64_t number) {
    uint32_t i = 0;
    while (i < count && live[i] != number) i++;
    return i;
}

bool proc_image_known(uint64_t number) { return find(number) < count; }
void proc_images_sent(void) { sent = 0; }

/* The library has to hear at once of what is no image. The desktop finds out the rest. */
static bool is_image(const uint8_t *p, size_t n) {
    return n > 8 && (!memcmp(p, "\x89PNG", 4) || !memcmp(p, "\xff\xd8\xff", 3) || !memcmp(p, "GIF8", 4));
}

static int32_t send(const void *data, size_t n, uint64_t *out) {
    if (n > PROC_MAX_IMAGE) return V_LIMIT;
    if (!is_image(data, n)) return V_INVALID;
    if (count == PROC_MAX_IMAGES || sent + n > PROC_MAX_NEW_IMAGES || !proc_order(V_OP_IMAGE_REGISTER, last + 1, NULL, 0, NULL, 0)) return V_LIMIT;
    sent += n;
    live[count++] = *out = ++last;
    proc_message(PROC_PAGE_IMAGE, 0, out, sizeof *out, data, n);
    return V_OK;
}

static int32_t send_file(const VStr *path, uint64_t *out) {
    char name[MAX_PATH_BYTES + 1];
    if (path->len > MAX_PATH_BYTES) return V_LIMIT;
    memcpy(name, path->data, path->len);
    name[path->len] = 0;
    Buf data = {0};
    int32_t rc = strlen(name) != path->len || !proc_file(name, PROC_MAX_IMAGE + 1, &data) ? V_INVALID : send(data.p, data.n, out);
    release(&data);
    return rc;
}

int32_t proc_image_call(uint32_t op, const void *args, void *out) {
    if (op == V_OP_IMAGE_REGISTER) {
        const VImageRegister *a = args;
        if (a->size < sizeof *a || a->kind > V_IMAGE_PATH || !out || !a->data || !a->data->len || !a->data->data) return V_INVALID;
        return a->kind == V_IMAGE_PATH ? send_file(a->data, out) : send(a->data->data, a->data->len, out);
    }
    const VImageRelease *a = args;
    if (a->size < sizeof *a || !a->handle) return V_INVALID;
    uint32_t i = find(a->handle);
    if (i == count) return V_STALE;
    if (!proc_order(op, a->handle, NULL, 0, NULL, 0)) return V_LIMIT;
    live[i] = live[--count];
    return V_OK;
}
