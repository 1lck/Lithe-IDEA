//go:build cgo

/* The trees of a library: the rows without their labels, and what is open and selected. */
#include "process_model.h"

#define NONE UINT32_MAX

typedef struct {
    uint32_t key, parent, flags;
    uint32_t up; /* the index of the parent */
    uint32_t text;
    float height;
    uint64_t label; /* a hash of it */
} Node;

typedef struct {
    uint64_t number;
    Buf nodes, index; /* Entry, by key */
    uint32_t text, selected;
    uint32_t sent; /* the page that has the library's last change, PROC_WAITING until it is sent */
    uint64_t given; /* a hash of the nodes that the library set, 0 once it changed one of them */
    VTreeState seen;
} Tree;
typedef struct { uint32_t key, at; } Entry;

static Tree trees[V_TREE_MAX_TREES];
static uint64_t last;

static uint64_t hash(uint64_t h, const void *data, size_t n) {
    for (const uint8_t *p = data, *end = p + n; p < end; p++) h = (h ^ *p) * 0x100000001b3u;
    return h;
}
#define HASH 0xcbf29ce484222325u

static size_t size_of(const Tree *t) { return t->nodes.n / sizeof(Node); }
static Node *nodes_of(const Tree *t) { return (Node *)t->nodes.p; }

static Tree *find(uint64_t number) {
    for (int i = 0; number && i < V_TREE_MAX_TREES; i++)
        if (trees[i].number == number) return &trees[i];
    return NULL;
}

static int by_key(const void *a, const void *b) {
    uint32_t x = ((const Entry *)a)->key, y = ((const Entry *)b)->key;
    return (x > y) - (x < y);
}

static uint32_t at(const Buf *index, uint32_t key) {
    const Entry want = {key, 0};
    const Entry *e = index->n ? bsearch(&want, index->p, index->n / sizeof *e, sizeof *e, by_key) : NULL;
    return e ? e->at : NONE;
}

static Node *node(const Tree *t, uint32_t key) {
    uint32_t i = at(&t->index, key);
    return i == NONE ? NULL : &nodes_of(t)[i];
}

static bool visible(const Tree *t, const Node *n) {
    while (n->up != NONE)
        if (n = &nodes_of(t)[n->up], !(n->flags & V_TREE_EXPANDED)) return false;
    return true;
}

static bool order(Tree *t, uint32_t op, const void *args, size_t n, const void *more, size_t mn) {
    if (!proc_order(op, t->number, args, n, more, mn)) return false;
    t->sent = PROC_WAITING;
    return true;
}

static void clear(Tree *t) {
    release(&t->nodes);
    release(&t->index);
    *t = (Tree){0};
}

static int32_t create(const VTreeCreate *a, uint64_t *out) {
    if (!out || a->mask & ~V_TREE_CREATE_ALL || (a->mask & 1 && !proc_in_range(a->row_height, 0, V_TREE_MAX_HEIGHT)) ||
        (a->mask & 2 && !proc_in_range(a->indent, 0, V_TREE_MAX_INDENT))) return V_INVALID;
    for (int i = 0; i < V_TREE_MAX_TREES; i++) {
        Tree *t = &trees[i];
        if (t->number) continue;
        if (!proc_order(V_OP_TREE_CREATE, last + 1, a, sizeof *a, NULL, 0)) return V_LIMIT;
        *t = (Tree){.number = ++last, .seen = {.last_row = -1}};
        *out = last;
        return V_OK;
    }
    return V_LIMIT;
}

/* How deep the node is, if it is not in a circle. */
static int32_t check_depth(const Node *all, uint32_t n, uint32_t i) {
    uint32_t steps = 0;
    while ((i = all[i].up) != NONE)
        if (++steps > n) return V_INVALID;
    return steps > V_TREE_MAX_DEPTH ? V_LIMIT : V_OK;
}

/* As in Viva, a node that was there stays as open and as selected as it was. */
static int32_t set_nodes(Tree *t, const VTreeNodes *a) {
    if (a->reserved || a->reserved2 || (a->count && !a->nodes)) return V_INVALID;
    if (a->count > V_TREE_MAX_NODES) return V_LIMIT;
    Buf nodes = {0}, index = {0}, wire = {0};
    uint32_t text = 0, selected = 0, given = 0;
    int32_t rc = V_OK;
    for (uint32_t i = 0; i < a->count && rc == V_OK; i++) {
        const VTreeNode *from = &a->nodes[i];
        if (from->label && from->label->len > V_TREE_MAX_LABEL) rc = V_LIMIT;
        else if (!proc_text_good(from->label, V_TREE_MAX_LABEL) || !from->key || from->key > INT32_MAX || from->reserved || from->flags & ~V_TREE_NODE_ALL ||
                 !proc_utf8(from->label->data, from->label->len) || !proc_in_range(from->height, 0, V_TREE_MAX_HEIGHT)) rc = V_INVALID;
        if (rc != V_OK) break;
        if ((text += from->label->len) > V_TREE_MAX_LABELS) rc = V_LIMIT;
        if (from->flags & V_TREE_SELECTED && (given++, !node(t, from->key))) selected = from->key;
        const ProcTreeNode to = {from->key, from->parent, from->flags, from->label->len, from->height};
        const Node n = {from->key, from->parent, from->flags, NONE, from->label->len, from->height, hash(HASH, from->label->data, from->label->len)};
        const Entry e = {from->key, i};
        put(&wire, &to, sizeof to);
        put(&nodes, &n, sizeof n);
        put(&index, &e, sizeof e);
    }
    if (rc == V_OK && given > 1) rc = V_INVALID;
    if (index.n) qsort(index.p, index.n / sizeof(Entry), sizeof(Entry), by_key);
    Node *all = (Node *)nodes.p;
    for (uint32_t i = 0; i < a->count && rc == V_OK; i++) {
        if (i && ((Entry *)index.p)[i].key == ((Entry *)index.p)[i - 1].key) rc = V_INVALID;
        else if (all[i].parent && (all[i].up = at(&index, all[i].parent)) == NONE) rc = V_INVALID;
    }
    for (uint32_t i = 0; i < a->count && rc == V_OK; i++) rc = check_depth(all, a->count, i);
    if (rc == V_OK) {
        for (uint32_t i = 0; i < a->count; i++) put(&wire, a->nodes[i].label->data, a->nodes[i].label->len);
        uint64_t now = hash(HASH, wire.p, wire.n) | 1;
        VTreeNodes args = *a;
        args.nodes = NULL;
        if (now != t->given && !order(t, V_OP_TREE_SET_NODES, &args, sizeof args, wire.p, wire.n)) rc = V_LIMIT;
        else t->given = now;
    }
    release(&wire);
    if (rc != V_OK) {
        release(&nodes);
        release(&index);
        return rc;
    }
    if (t->selected && at(&index, t->selected) != NONE) selected = t->selected;
    for (uint32_t i = 0; i < a->count; i++) {
        const Node *old = node(t, all[i].key);
        if (old) all[i].flags = (all[i].flags & ~V_TREE_EXPANDED) | (old->flags & V_TREE_EXPANDED);
    }
    release(&t->nodes);
    release(&t->index);
    t->nodes = nodes;
    t->index = index;
    t->text = text;
    t->selected = selected;
    return V_OK;
}

static int32_t update(Tree *t, const VTreeUpdate *a) {
    Node *n = node(t, a->key);
    bool label = a->mask & V_TREE_UPDATE_LABEL, flags = a->mask & V_TREE_UPDATE_FLAGS, height = a->mask & V_TREE_UPDATE_HEIGHT;
    if (a->reserved || a->mask & ~7u || (flags && a->flags & ~V_TREE_NODE_ALL) || (height && !proc_in_range(a->height, 0, V_TREE_MAX_HEIGHT)) || !n) return V_INVALID;
    if (label && a->label && a->label->len > V_TREE_MAX_LABEL) return V_LIMIT;
    if (label && (!proc_text_good(a->label, V_TREE_MAX_LABEL) || !proc_utf8(a->label->data, a->label->len))) return V_INVALID;
    uint32_t text = label ? t->text - n->text + a->label->len : t->text;
    if (text > V_TREE_MAX_LABELS) return V_LIMIT;
    uint64_t named = label ? hash(HASH, a->label->data, a->label->len) : n->label;
    uint32_t now = (n->flags & ~V_TREE_SELECTED) | (t->selected == n->key ? V_TREE_SELECTED : 0), to = flags ? a->flags : now;
    if (named == n->label && to == now && (!height || a->height == n->height)) return V_OK;
    VTreeUpdate args = *a;
    args.label = NULL;
    if (!order(t, V_OP_TREE_UPDATE_NODE, &args, sizeof args, label ? a->label->data : NULL, label ? a->label->len : 0)) return V_LIMIT;
    t->given = 0;
    t->text = text;
    if (label) n->text = a->label->len, n->label = named;
    if (height) n->height = a->height;
    n->flags = to;
    if (to & V_TREE_SELECTED) t->selected = n->key;
    else if (t->selected == n->key) t->selected = 0;
    return V_OK;
}

static int32_t change(Tree *t, uint32_t op, uint32_t how, uint32_t key, uint32_t to) {
    const VTreeRow args = {sizeof args, how, 0, key, to};
    return order(t, op, &args, sizeof args, NULL, 0) ? V_OK : V_LIMIT;
}

static int32_t change_row(Tree *t, uint32_t op, const VTreeRow *a) {
    Node *n = a->key ? node(t, a->key) : NULL;
    if (a->key && !n) return V_INVALID;
    switch (op) {
    case V_OP_TREE_SET_EXPANDED:
        if (!n || a->how || a->to > 1) return V_INVALID;
        if ((n->flags & V_TREE_EXPANDED) == a->to) return V_OK;
        if (change(t, op, 0, a->key, a->to) != V_OK) return V_LIMIT;
        n->flags ^= V_TREE_EXPANDED;
        return V_OK;
    case V_OP_TREE_SELECT:
        if (a->how) return V_INVALID;
        if (t->selected == a->key) return V_OK;
        if (change(t, op, 0, a->key, 0) != V_OK) return V_LIMIT;
        t->selected = a->key;
        return V_OK;
    case V_OP_TREE_FOCUS:
        if (a->to || a->how > 1 || (n ? !visible(t, n) : a->how)) return V_INVALID;
        break;
    default:
        if (a->to || a->how > V_TREE_SCROLL_NEAREST || (n ? !visible(t, n) : a->how != V_TREE_SCROLL_END)) return V_INVALID;
    }
    const VTreeRow args = {sizeof args, a->how, 0, a->key, 0};
    return proc_order(op, t->number, &args, sizeof args, NULL, 0) ? V_OK : V_LIMIT;
}

int32_t proc_tree_call(uint32_t op, const void *args, void *out) {
    static const uint32_t sizes[] = {sizeof(VTreeCreate), sizeof(VImageRelease), sizeof(VTreeNodes), sizeof(VTreeUpdate), sizeof(VTreeRow), sizeof(VTreeRow),
        sizeof(VTreeRow), sizeof(VTreeRow), 0, sizeof(VImageRelease)};
    const VImageRelease *a = args;
    if (a->size < sizes[op - V_OP_TREE_CREATE]) return V_INVALID;
    if (op == V_OP_TREE_CREATE) return create(args, out);
    if (!a->handle) return V_INVALID;
    Tree *t = find(a->handle);
    if (!t) return V_STALE;
    switch (op) {
    case V_OP_TREE_SET_NODES: return set_nodes(t, args);
    case V_OP_TREE_UPDATE_NODE: return update(t, args);
    case V_OP_TREE_RELEASE:
        if (a->reserved) return V_INVALID;
        if (!proc_order(op, t->number, NULL, 0, NULL, 0)) return V_LIMIT;
        clear(t);
        return V_OK;
    case V_OP_TREE_STATE:
        if (a->reserved || !out) return V_INVALID;
        proc_tree_answer(t->number, 0, NULL, out);
        return V_OK;
    }
    return change_row(t, op, args);
}

bool proc_tree_known(uint64_t number) { return find(number); }

void proc_tree_answer(uint64_t number, uint32_t edges, const VTreeState *seen, VTreeState *out) {
    const Tree *t = find(number);
    const Node *focused = node(t, t->seen.focused_key);
    *out = (VTreeState){sizeof *out, edges | (t->seen.flags & V_TREE_HAS_FOCUS), edges & V_TREE_TOGGLED ? seen->toggled_key : 0,
        edges & V_TREE_CHOSEN ? seen->chosen_key : 0, focused ? focused->key : 0, t->selected, t->seen.first_row, t->seen.last_row, 0, (uint32_t)size_of(t)};
    for (size_t i = 0; i < size_of(t); i++) out->visible_rows += visible(t, &nodes_of(t)[i]);
}

void proc_tree_saw(uint64_t number, uint32_t edges, const VTreeState *seen, uint32_t page) {
    Tree *t = find(number);
    if (!t) return;
    bool late = page < t->sent;
    t->seen = *seen;
    Node *toggled = edges & V_TREE_TOGGLED ? node(t, seen->toggled_key) : NULL, *chosen = edges & V_TREE_CHOSEN ? node(t, seen->chosen_key) : NULL;
    if (toggled) {
        toggled->flags ^= V_TREE_EXPANDED;
        if (late) (void)change(t, V_OP_TREE_SET_EXPANDED, 0, toggled->key, toggled->flags & V_TREE_EXPANDED);
    }
    if (chosen) {
        t->selected = chosen->key;
        if (late) (void)change(t, V_OP_TREE_SELECT, 0, chosen->key, 0);
    } else if (!late) {
        t->selected = node(t, seen->selected_key) ? seen->selected_key : 0;
    }
}

void proc_trees_sent(uint32_t page) {
    for (int i = 0; i < V_TREE_MAX_TREES; i++)
        if (trees[i].sent == PROC_WAITING) trees[i].sent = page;
}
