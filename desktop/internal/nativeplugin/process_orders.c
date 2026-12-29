//go:build cgo

/* What a library changes with Viva apart from its declaration: images, trees, and what is
 * chosen in a table. Its process keeps its own account of that and has it done here in the
 * same order. Something that cannot be done is left out, as the page shows without it. */
#include "process_replay.h"

typedef struct { uint64_t number, handle; uint32_t process; bool tree; } Handle;
typedef struct { uint64_t number; Buf data; } NewImage;

static bool is_table(uint32_t op) { return op >= V_OP_TABLE_SELECT && op <= V_OP_TABLE_FOCUS; }
static bool is_release(uint32_t op) { return op == V_OP_IMAGE_RELEASE || op == V_OP_TREE_RELEASE; }

/* The size of what an order always has. */
static size_t order_size(uint32_t op) {
    switch (op) {
    case V_OP_SCROLL: return sizeof(uint32_t) + 2 * sizeof(float);
    case V_OP_TEXT_FIELD: return 2 * sizeof(uint32_t);
    case V_OP_TREE_CREATE: return sizeof(VTreeCreate);
    case V_OP_TREE_SET_NODES: return sizeof(VTreeNodes);
    case V_OP_TREE_UPDATE_NODE: return sizeof(VTreeUpdate);
    case V_OP_TREE_SET_EXPANDED: case V_OP_TREE_SELECT: case V_OP_TREE_FOCUS: case V_OP_TREE_SCROLL_TO: return sizeof(VTreeRow);
    case V_OP_TABLE_SELECT: case V_OP_TABLE_SORT: case V_OP_TABLE_FOCUS: return sizeof(VTableAct);
    case V_OP_FOCUS: case V_OP_CLIPBOARD_SET: case V_OP_SCROLL_TO_KEY: case V_OP_IMAGE_REGISTER: case V_OP_IMAGE_RELEASE: case V_OP_TREE_RELEASE: return 0;
    }
    return SIZE_MAX;
}

static bool nodes_valid(Walk rest) {
    VTreeNodes args;
    if (!take(&rest, &args, sizeof args) || args.count > V_TREE_MAX_NODES || rest.n < args.count * sizeof(ProcTreeNode)) return false;
    size_t labels = rest.n - args.count * sizeof(ProcTreeNode);
    for (uint32_t i = 0; i < args.count; i++) {
        ProcTreeNode node;
        (void)take(&rest, &node, sizeof node);
        if (node.text > labels) return false;
        labels -= node.text;
    }
    return !labels;
}

bool proc_orders_valid(const uint8_t *p, size_t n) {
    Walk orders = {.p = p, .n = n}, inner;
    ProcNode node;
    while (orders.n) {
        if (!take_node(&orders, &node, &inner)) return false;
        size_t size = order_size(node.op);
        if (node.size < size) return false;
        size_t more = node.size - size, limit = 0;
        if (node.op == V_OP_TREE_SET_NODES) {
            if (!nodes_valid(inner)) return false;
            continue;
        }
        if (node.op == V_OP_CLIPBOARD_SET || node.op == V_OP_SCROLL_TO_KEY) limit = PROC_MAX_TEXT;
        if (node.op == V_OP_TREE_UPDATE_NODE) limit = V_TREE_MAX_LABEL;
        if (more > limit) return false;
    }
    return true;
}

static Handle *handle_of(const Page *page, uint64_t number, bool tree) {
    Handle *all = (Handle *)page->handles.p;
    for (size_t i = 0; i < page->handles.n / sizeof *all; i++)
        if (all[i].number == number && all[i].tree == tree && all[i].process == page->shown) return &all[i];
    return NULL;
}

uint64_t proc_handle(const Page *page, uint64_t number, bool tree) {
    const Handle *h = handle_of(page, number, tree);
    return h ? h->handle : 0;
}

static void drop(Page *page, uint64_t ctx, Handle *h) {
    const VImageRelease args = {sizeof args, 0, h->handle};
    (void)page->call(ctx, h->tree ? V_OP_TREE_RELEASE : V_OP_IMAGE_RELEASE, &args, NULL);
    page->handles.n -= sizeof *h;
    *h = *(Handle *)(page->handles.p + page->handles.n);
}

static void finish(const Walk *inner) { /* the order is not done again */
    const uint32_t none = 0;
    memcpy((uint8_t *)inner->p - sizeof(ProcNode) + offsetof(ProcNode, op), &none, sizeof none);
}

/* The page may still show in this frame what is released, so that comes last, unless Viva
 * has no room for something new. */
static void releases(Page *page, uint64_t ctx) {
    Walk orders = {page, page->orders.p, page->orders.n}, inner;
    ProcNode order;
    while (take_node(&orders, &order, &inner)) {
        if (!is_release(order.op)) continue;
        Handle *h = handle_of(page, order.id, order.op == V_OP_TREE_RELEASE);
        if (h) drop(page, ctx, h);
        finish(&inner);
    }
}

static void create(Page *page, uint64_t ctx, uint32_t op, const void *args, uint64_t number) {
    Handle h = {.number = number, .process = page->shown, .tree = op == V_OP_TREE_CREATE};
    int32_t rc = page->call(ctx, op, args, &h.handle);
    if (rc == V_LIMIT) {
        releases(page, ctx);
        rc = page->call(ctx, op, args, &h.handle);
    }
    if (rc == V_OK) put(&page->handles, &h, sizeof h);
}

void proc_page_image(uintptr_t instance, uint64_t number, const uint8_t *data, size_t n) {
    NewImage image = {.number = number};
    put(&image.data, data, n);
    put(&((Page *)instance)->images, &image, sizeof image);
}

static void register_image(Page *page, uint64_t ctx, uint64_t number) {
    NewImage *all = (NewImage *)page->images.p, *end = all + page->images.n / sizeof *all, *image = all;
    while (image < end && image->number != number) image++;
    if (image == end) return;
    const VStr data = {(const char *)image->data.p, (uint32_t)image->data.n, 0};
    const VImageRegister args = {sizeof args, V_IMAGE_BYTES, &data};
    create(page, ctx, V_OP_IMAGE_REGISTER, &args, number);
    release(&image->data);
    memmove(image, image + 1, (size_t)(end - image - 1) * sizeof *image);
    page->images.n -= sizeof *image;
}

static void set_nodes(Page *page, uint64_t ctx, VTreeNodes *args, Walk rest) {
    VStr *labels = calloc(args->count + 1, sizeof *labels);
    VTreeNode *nodes = calloc(args->count + 1, sizeof *nodes);
    if (!labels || !nodes) abort();
    const uint8_t *label = rest.p + args->count * sizeof(ProcTreeNode);
    for (uint32_t i = 0; i < args->count; i++) {
        ProcTreeNode n;
        (void)take(&rest, &n, sizeof n);
        labels[i] = (VStr){(const char *)label, n.text, 0};
        nodes[i] = (VTreeNode){&labels[i], n.key, n.parent, n.flags, 0, n.height};
        label += n.text;
    }
    args->nodes = nodes;
    (void)page->call(ctx, V_OP_TREE_SET_NODES, args, NULL);
    free(labels);
    free(nodes);
}

static void change_tree(Page *page, uint64_t ctx, const ProcNode *order, Walk rest) {
    union { VTreeCreate create; VTreeNodes nodes; VTreeUpdate update; VTreeRow row; } args = {0};
    size_t size = order_size(order->op);
    (void)take(&rest, &args, size);
    args.row.size = (uint32_t)size;
    if (order->op == V_OP_TREE_CREATE) return create(page, ctx, order->op, &args, order->id);
    args.row.handle = proc_handle(page, order->id, true);
    if (!args.row.handle) return;
    page->moved = page->moved || (order->op != V_OP_TREE_FOCUS && order->op != V_OP_TREE_SCROLL_TO);
    if (order->op == V_OP_TREE_SET_NODES) return set_nodes(page, ctx, &args.nodes, rest);
    const VStr label = {(const char *)rest.p, (uint32_t)rest.n, 0};
    if (order->op == V_OP_TREE_UPDATE_NODE) args.update.label = &label;
    (void)page->call(ctx, order->op, &args, NULL);
}

static bool change_table(Page *page, uint64_t ctx, const ProcNode *order, Walk rest) {
    VTableAct args;
    (void)take(&rest, &args, sizeof args);
    args.size = sizeof args;
    if (page->call(ctx, order->op, &args, NULL) != V_OK) return false;
    page->moved = page->moved || order->op != V_OP_TABLE_FOCUS;
    return true;
}

void proc_orders_begin(Page *page, uint64_t ctx) {
    for (size_t i = page->handles.n / sizeof(Handle); i-- > 0;) {
        Handle *h = (Handle *)page->handles.p + i;
        if (h->process != page->shown) drop(page, ctx, h); /* the page of another process is gone */
    }
    Walk orders = {page, page->orders.p, page->orders.n}, inner;
    ProcNode order;
    while (take_node(&orders, &order, &inner)) {
        if (order.op == V_OP_CLIPBOARD_SET) {
            const VStr text = {(const char *)inner.p, (uint32_t)inner.n, 0};
            const VKey copy = {sizeof copy, 0, &text};
            (void)page->call(ctx, order.op, &copy, NULL);
        } else if (order.op == V_OP_IMAGE_REGISTER) {
            register_image(page, ctx, order.id);
        } else if (order.op >= V_OP_TREE_CREATE && order.op <= V_OP_TREE_SCROLL_TO && !is_release(order.op)) {
            change_tree(page, ctx, &order, inner);
        } else if (is_table(order.op) && change_table(page, ctx, &order, inner)) {
            finish(&inner);
        }
    }
}

/* A table or a row that only this page has can be changed now, and shows it in the next frame. */
void proc_orders_end(Page *page, uint64_t ctx) {
    if (!page->orders.n) return;
    bool again = false;
    Walk orders = {page, page->orders.p, page->orders.n}, inner;
    ProcNode order;
    while (take_node(&orders, &order, &inner))
        if (is_table(order.op)) again = change_table(page, ctx, &order, inner) || again;
    releases(page, ctx);
    page->orders.n = 0;
    if (!again) return;
    const VRedraw next = {sizeof next, 0, page->owner, page->generation};
    (void)page->call(0, V_OP_REDRAW, &next, NULL);
}

void proc_orders_free(Page *page) {
    NewImage *all = (NewImage *)page->images.p;
    for (size_t i = 0; i < page->images.n / sizeof *all; i++) release(&all[i].data);
    page->images.n = 0;
}
