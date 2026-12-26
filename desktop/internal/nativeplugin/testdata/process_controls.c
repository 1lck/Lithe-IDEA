/* The controls that a view can have, for the tests to compare them in the desktop's process
 * and in one of their own. The surface names the page, and a line on it says what the
 * library heard. */
#include "viva.h"
#include "lithe_native.h"
#include <stdarg.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

typedef struct Page {
    VivaCall call;
    uint64_t owner, generation;
    VivaStatus (*show)(struct Page *p, VivaCtx ctx);
    char said[200], path[1024];
    uint64_t image, file, tree, token;
    uint32_t menu, inner, count, drawn, version, frames, table_flags, reversed, box;
    int hidden, target, checked;
} Page;

#define TRY(call) do { VivaStatus rc = call; if (rc != VIVA_OK) return rc; } while (0)
#define PART(name) static VivaStatus name(VivaCtx ctx, void *user)
#define SPAN(s) {s, (uint32_t)strlen(s), 0}

static void redraw(Page *p) { (void)viva_request_redraw(p->call, p->owner, p->generation); }

static void say(Page *p, const char *format, ...) {
    va_list args;
    va_start(args, format);
    vsnprintf(p->said, sizeof p->said, format, args);
    va_end(args);
    redraw(p);
}

static VivaStatus text(Page *p, VivaCtx ctx, const char *s) { return viva_text(p->call, ctx, 0, s, (uint32_t)strlen(s)); }

static VivaStatus button(Page *p, VivaCtx ctx, uint32_t key, const char *label, uint32_t *hit) {
    *hit = 0;
    return viva_button_variant(p->call, ctx, key, VIVA_BUTTON_SECONDARY, label, (uint32_t)strlen(label), hit);
}

static VivaStatus sized(Page *p, VivaCtx ctx, float width, float height) {
    VivaLayoutArgs a = {.size = sizeof a, .mask = VIVA_LAYOUT_WIDTH | VIVA_LAYOUT_HEIGHT | VIVA_LAYOUT_SHRINK, .width = width, .height = height};
    return viva_layout(p->call, ctx, &a);
}

static VivaStatus paint_picture(VivaCtx ctx, uint64_t owner, uint64_t generation, const VivaPaintInfo *info, void *user) {
    Page *p = user;
    VivaPaintImageArgs a = {.size = sizeof a, .handle = p->image, .x = 4, .y = 4, .width = info->width - 8, .height = info->height - 8};
    return viva_paint_image(p->call, ctx, &a);
}

static VivaStatus images(Page *p, VivaCtx ctx) {
    uint32_t swap;
    if (!p->file) {
        VivaStr path = SPAN(p->path), none = {"no image at all", 15, 0}, missing = {"/there/is/no/such.png", 21, 0};
        VivaImageRegisterArgs a = {.size = sizeof a, .kind = VIVA_IMAGE_PATH, .data = &path};
        TRY(viva_image_register(p->call, ctx, &a, &p->file));
        unsigned char bytes[4096];
        FILE *file = fopen(p->path, "rb");
        if (!file) return VIVA_ERR_INTERNAL;
        VivaStr picture = {(const char *)bytes, (uint32_t)fread(bytes, 1, sizeof bytes, file), 0};
        fclose(file);
        a = (VivaImageRegisterArgs){.size = sizeof a, .kind = VIVA_IMAGE_BYTES, .data = &picture};
        TRY(viva_image_register(p->call, ctx, &a, &p->image));
        uint64_t bad = 0;
        a = (VivaImageRegisterArgs){.size = sizeof a, .kind = VIVA_IMAGE_BYTES, .data = &none};
        int first = viva_image_register(p->call, ctx, &a, &bad);
        a = (VivaImageRegisterArgs){.size = sizeof a, .kind = VIVA_IMAGE_PATH, .data = &missing};
        say(p, "refused %d %d %d", first, viva_image_register(p->call, ctx, &a, &bad), viva_image(p->call, ctx, 0));
    }
    TRY(button(p, ctx, 1, "Swap", &swap));
    if (swap) {
        TRY(viva_image_release(p->call, ctx, p->file));
        uint64_t old = p->file;
        VivaStr path = SPAN(p->path);
        VivaImageRegisterArgs a = {.size = sizeof a, .kind = VIVA_IMAGE_PATH, .data = &path};
        TRY(viva_image_register(p->call, ctx, &a, &p->file));
        say(p, "released, then %d", viva_image_release(p->call, ctx, old));
    }
    TRY(sized(p, ctx, 60, 60));
    TRY(viva_image(p->call, ctx, p->file));
    VivaDrawArgs draw = {.size = sizeof draw, .on_paint = paint_picture, .user = p, .owner = p->owner, .generation = p->generation};
    TRY(sized(p, ctx, 40, 40));
    TRY(viva_draw(p->call, ctx, &draw));
    TRY(viva_column(p->call, ctx, 5, 0, 0, NULL, NULL));
    TRY(sized(p, ctx, 30, 10));
    VivaStyleArgs style = {.size = sizeof style, .mask = VIVA_STYLE_BACKGROUND, .background = {.token = VIVA_COLOR_PRIMARY}};
    TRY(viva_style(p->call, ctx, &style));
    return viva_slot(p->call, ctx);
}

static VivaStatus item(Page *p, VivaCtx ctx, uint32_t flags, const char *label, VivaChildren submenu) {
    VivaStr s = SPAN(label);
    VivaMenuRowArgs a = {.size = sizeof a, .flags = flags, .label = &s, .submenu = submenu, .user = p};
    uint32_t hit = 0;
    TRY(viva_menu_row(p->call, ctx, &a, &hit));
    if (hit) say(p, "chose %s", label);
    return VIVA_OK;
}

PART(more) {
    TRY(item(user, ctx, 0, "Deep one", NULL));
    return item(user, ctx, VIVA_MENU_ITEM_DESTRUCTIVE, "Deep two", NULL);
}

PART(rows) {
    Page *p = user;
    VivaStr title = SPAN("Things");
    VivaMenuRowArgs a = {.size = sizeof a, .kind = VIVA_MENU_ROW_LABEL, .label = &title}, line = {.size = sizeof line, .kind = VIVA_MENU_ROW_SEPARATOR};
    TRY(viva_menu_row(p->call, ctx, &a, NULL));
    TRY(item(p, ctx, 0, "First", NULL));
    TRY(item(p, ctx, 0, "First", NULL));
    TRY(item(p, ctx, VIVA_MENU_ITEM_CHECKED, "Checked", NULL));
    TRY(viva_menu_row(p->call, ctx, &line, NULL));
    TRY(item(p, ctx, VIVA_MENU_ITEM_DISABLED, "Not now", NULL));
    return item(p, ctx, 0, "More", more);
}

static VivaStatus menus(Page *p, VivaCtx ctx) {
    uint32_t open, state = 0;
    TRY(button(p, ctx, 1, "Open", &open));
    if (open) p->menu = 1;
    VivaMenuArgs a = {.size = sizeof a, .key = 1, .anchor_key = 1, .align = VIVA_ALIGN_START, .open = p->menu, .items = rows, .user = p};
    TRY(viva_menu(p->call, ctx, &a, &state));
    if (state & VIVA_OVERLAY_DISMISSED) p->menu = 0, redraw(p);
    TRY(button(p, ctx, 2, "Target", &open));
    VivaContextMenuArgs c = {.size = sizeof c, .target_key = 2, .items = rows, .user = p};
    return viva_context_menu(p->call, ctx, &c);
}

PART(lines) {
    Page *p = user;
    for (int i = 0; i < 60; i++) {
        char name[32];
        snprintf(name, sizeof name, "line %d", i);
        TRY(viva_key(p->call, ctx, name, (uint32_t)strlen(name)));
        TRY(sized(p, ctx, 100, 20));
        VivaStyleArgs style = {.size = sizeof style, .mask = VIVA_STYLE_BACKGROUND, .background = {.token = i % 5 ? VIVA_COLOR_MUTED : VIVA_COLOR_PRIMARY}};
        TRY(viva_style(p->call, ctx, &style));
        TRY(viva_column(p->call, ctx, 0, 0, 0, NULL, NULL));
    }
    return VIVA_OK;
}

PART(memo) {
    Page *p = user;
    char line[40];
    snprintf(line, sizeof line, "version %u", (unsigned)p->version);
    TRY(text(p, ctx, line));
    return text(p, ctx, "second");
}

static VivaStatus scrolls(Page *p, VivaCtx ctx) {
    uint32_t to, reveal, next;
    TRY(button(p, ctx, 1, "Down", &to));
    TRY(button(p, ctx, 2, "Reveal", &reveal));
    TRY(button(p, ctx, 3, "Next", &next));
    p->version += next;
    TRY(viva_memo(p->call, ctx, 4, 0, 6, p->version, memo, p));
    VivaScrollState state = {.size = sizeof state};
    TRY(sized(p, ctx, 160, 120));
    VivaScrollArgs a = {.size = sizeof a, .key = 9, .flags = VIVA_SCROLL_FLAG_SCROLLBARS, .children = lines, .user = p};
    TRY(viva_scroll(p->call, ctx, &a, &state));
    if (to) {
        VivaScrollToArgs s = {.size = sizeof s, .key = 9, .flags = VIVA_SCROLL_TO_Y, .offset = 250}, other = s, sideways = s;
        TRY(viva_scroll_to(p->call, ctx, &s));
        other.key = 8;
        sideways.flags = VIVA_SCROLL_TO_X;
        say(p, "no area %d, not sideways %d", viva_scroll_to(p->call, ctx, &other), viva_scroll_to(p->call, ctx, &sideways));
    }
    if (reveal) {
        VivaStr key = SPAN("line 55");
        VivaScrollToKeyArgs s = {.size = sizeof s, .key = 9, .target_key = &key};
        uint32_t accepted = 0;
        TRY(viva_scroll_to_key(p->call, ctx, &s, &accepted));
        say(p, "accepted %u", (unsigned)accepted);
    }
    char line[40];
    snprintf(line, sizeof line, "at %.0f", state.offset);
    return text(p, ctx, line);
}

static void focused(uint64_t owner, uint64_t generation, const VivaFocusEvent *event, void *user) {
    say(user, "focus %u: %u", (unsigned)event->key, (unsigned)event->focused);
}

static void later(uint64_t owner, uint64_t generation, uint64_t token, void *user) {
    Page *p = user;
    p->count++;
    say(p, "later %u", (unsigned)p->count);
    if (p->count < 3) (void)viva_after(p->call, owner, generation, later, p, &p->token);
}

static void animated(uint64_t owner, uint64_t generation, uint64_t elapsed, uint64_t duration, void *user) {
    Page *p = user;
    p->box = duration ? (uint32_t)(elapsed * 100 / duration) : 100;
    if (elapsed == duration) say(p, "moved %u", (unsigned)p->box);
}

static VivaStatus events(Page *p, VivaCtx ctx) {
    uint32_t hit, after, cancel, move;
    VivaFocusArgs a = {.size = sizeof a, .on_focus = focused, .user = p, .owner = p->owner, .generation = p->generation};
    TRY(viva_focus(p->call, ctx, &a));
    TRY(button(p, ctx, 1, "One", &hit));
    a.mask = p->target ? VIVA_FOCUS_REQUEST : 0;
    p->target = 0;
    TRY(viva_focus(p->call, ctx, &a));
    TRY(button(p, ctx, 2, "Two", &hit));
    TRY(button(p, ctx, 3, "Focus two", &hit));
    if (hit) p->target = 1, redraw(p);
    TRY(button(p, ctx, 4, "After", &after));
    if (after) p->count = 0, (void)viva_after(p->call, p->owner, p->generation, later, p, &p->token);
    TRY(button(p, ctx, 5, "Cancel", &cancel));
    if (cancel) {
        uint64_t token = 0;
        int first = viva_after(p->call, p->owner, p->generation, later, p, &token), second = viva_cancel_after(p->call, p->owner, p->generation, token);
        say(p, "cancelled %d %d", first, second);
    }
    TRY(button(p, ctx, 6, "Move", &move));
    p->version += move;
    if (p->version) TRY(viva_animate(p->call, ctx, 1, VIVA_ANIMATE_DURATION, p->version, 100000000, animated, p));
    TRY(sized(p, ctx, 20 + (float)p->box, 10));
    VivaStyleArgs style = {.size = sizeof style, .mask = VIVA_STYLE_BACKGROUND, .background = {.token = VIVA_COLOR_PRIMARY}};
    TRY(viva_style(p->call, ctx, &style));
    return viva_column(p->call, ctx, 7, 0, 0, NULL, NULL);
}

static int32_t key_down(uint64_t owner, uint64_t generation, const VivaKeyEvent *event, void *user) {
    if (event->flags & VIVA_KEY_RELEASE) return 0;
    say(user, "key %u '%.*s'", (unsigned)event->key, (int)event->text.len, event->text.data ? event->text.data : "");
    return event->text.len != 1 || event->text.data[0] != 'x'; /* that is for the page */
}

static int32_t pointer(uint64_t owner, uint64_t generation, const VivaPointerEvent *event, void *user) {
    if (event->kind != VIVA_POINTER_DOWN) return 0;
    say(user, "pressed %u at %.0f, %.0f", (unsigned)event->button, event->x, event->y);
    return 1;
}

static int32_t wheel(uint64_t owner, uint64_t generation, const VivaScrollEvent *event, void *user) {
    say(user, "wheel %.0f", event->delta_y);
    return 1;
}

static VivaStatus controls(Page *p, VivaCtx ctx) {
    VivaStr label = SPAN("Pad"), x = SPAN("x");
    uint32_t state = 0, passed = 0;
    VivaControlArgs a = {.size = sizeof a, .key = 1, .role = VIVA_ROLE_BUTTON, .cursor = VIVA_CURSOR_HAND, .label = &label, .on_key = key_down, .key_user = p,
        .on_pointer = pointer, .pointer_user = p, .on_scroll = wheel, .scroll_user = p, .owner = p->owner, .generation = p->generation};
    if (p->target) p->target = 0, a.flags = VIVA_CONTROL_REQUEST_FOCUS;
    TRY(sized(p, ctx, 120, 60));
    VivaStyleArgs style = {.size = sizeof style, .mask = VIVA_STYLE_BACKGROUND, .background = {.token = VIVA_COLOR_MUTED}};
    TRY(viva_style(p->call, ctx, &style));
    TRY(viva_control(p->call, ctx, &a, &state));
    TRY(text(p, ctx, state & VIVA_STATE_FOCUSED ? "focused" : "not focused"));
    TRY(text(p, ctx, state & VIVA_STATE_HOVERED ? "hovered" : "not hovered"));
    VivaShortcutArgs s = {.size = sizeof s, .key = 1, .owner = p->owner, .generation = p->generation, .chord = &x};
    TRY(viva_shortcut(p->call, ctx, &s, &passed));
    if (passed) say(p, "passed on %u", (unsigned)++p->count);
    TRY(button(p, ctx, 3, "Focus pad", &passed));
    if (passed) p->target = 1, redraw(p);
    return VIVA_OK;
}

static int32_t accept(uint64_t owner, uint64_t generation, const VivaDragEvent *event, void *user) { return event->source_id == 7; }

static void drop(uint64_t owner, uint64_t generation, const VivaDragEvent *event, void *user) {
    say(user, "dropped %u on %u: %.*s", (unsigned)event->source_id, (unsigned)event->target_id, (int)event->data.len, event->data.data);
}

static VivaStatus drags(Page *p, VivaCtx ctx) {
    static const char *const names[] = {"Good", "Bad", "Bin"};
    uint32_t hit;
    for (uint32_t i = 0; i < 3; i++) {
        TRY(sized(p, ctx, 100, 40));
        TRY(button(p, ctx, i + 1, names[i], &hit));
    }
    VivaBytes data = {"payload", 7, 0};
    VivaDragSourceArgs a = {.size = sizeof a, .id = 7, .anchor_key = 1, .owner = p->owner, .generation = p->generation, .data = &data};
    TRY(viva_drag_source(p->call, ctx, &a));
    a.id = 8, a.anchor_key = 2;
    TRY(viva_drag_source(p->call, ctx, &a));
    VivaDragTargetArgs t = {.size = sizeof t, .id = 9, .anchor_key = 3, .owner = p->owner, .generation = p->generation, .on_accept = accept, .on_drop = drop, .user = p};
    return viva_drag_target(p->call, ctx, &t);
}

static VivaStatus set_tree(Page *p, VivaCtx ctx, uint32_t files) {
    static char names[32][24];
    static VivaStr labels[32];
    VivaTreeNode nodes[32];
    for (uint32_t i = 0; i < files + 2; i++) {
        snprintf(names[i], sizeof names[i], i < 2 ? "Folder %u" : "File %u", (unsigned)(i < 2 ? i : i - 2));
        labels[i] = (VivaStr)SPAN(names[i]);
        nodes[i] = (VivaTreeNode){.label = &labels[i], .key = i + 1, .parent = i < 2 ? 0 : i % 2 + 1, .flags = i < 2 ? VIVA_TREE_NODE_BRANCH : 0};
    }
    return viva_tree_set_nodes(p->call, ctx, p->tree, nodes, files + 2);
}

static VivaStatus tree(Page *p, VivaCtx ctx) {
    uint32_t add, open, name, pick, focus;
    if (!p->tree) {
        VivaTreeCreateArgs a = {.size = sizeof a, .mask = VIVA_TREE_CREATE_ROW_HEIGHT, .row_height = 24};
        TRY(viva_tree_create(p->call, ctx, &a, &p->tree));
        TRY(set_tree(p, ctx, 6));
        VivaStr circle = SPAN("circle");
        VivaTreeNode bad[] = {{.label = &circle, .key = 1, .parent = 2}, {.label = &circle, .key = 2, .parent = 1}};
        int first = viva_tree_set_nodes(p->call, ctx, p->tree, bad, 2);
        bad[0].parent = 0, bad[1].key = 1;
        int second = viva_tree_set_nodes(p->call, ctx, p->tree, bad, 2);
        say(p, "refused %d %d %d %d", first, second, viva_tree_set_expanded(p->call, ctx, p->tree, 99, 1), viva_tree_focus(p->call, ctx, p->tree, 3, 0));
    }
    TRY(button(p, ctx, 1, "Add", &add));
    if (add) TRY(set_tree(p, ctx, 8));
    TRY(button(p, ctx, 2, "Expand", &open));
    if (open) TRY(viva_tree_set_expanded(p->call, ctx, p->tree, 2, 1));
    TRY(button(p, ctx, 3, "Rename", &name));
    VivaStr label = SPAN("Renamed");
    VivaTreeUpdateNodeArgs u = {.size = sizeof u, .mask = VIVA_TREE_UPDATE_LABEL, .handle = p->tree, .key = 1, .label = &label};
    if (name) TRY(viva_tree_update_node(p->call, ctx, &u));
    TRY(button(p, ctx, 4, "Pick", &pick));
    if (pick) TRY(viva_tree_select(p->call, ctx, p->tree, 2));
    TRY(button(p, ctx, 5, "Focus row", &focus));
    if (focus) TRY(viva_tree_focus(p->call, ctx, p->tree, 1, 1));
    VivaTreeState s = {0}, again = {0};
    TRY(sized(p, ctx, 240, 160));
    TRY(viva_tree_declare(p->call, ctx, 6, p->tree, &s));
    TRY(viva_tree_state(p->call, ctx, p->tree, &again));
    if (s.flags & VIVA_TREE_STATE_TOGGLED) say(p, "toggled %u", (unsigned)s.toggled_key);
    if (s.flags & VIVA_TREE_STATE_CHOSEN) say(p, "chosen %u", (unsigned)s.chosen_key);
    char line[96];
    snprintf(line, sizeof line, "%u of %u, selected %u, focused %u, same %d", (unsigned)s.visible_rows, (unsigned)s.total_nodes, (unsigned)s.selected_key,
             (unsigned)s.focused_key, again.visible_rows == s.visible_rows && again.selected_key == s.selected_key && !again.toggled_key);
    return text(p, ctx, line);
}

static VivaStatus table(Page *p, VivaCtx ctx) {
    static const char *const titles[] = {"Name", "Size"};
    uint32_t reverse, pick, sort, several, clear;
    TRY(button(p, ctx, 1, "Reverse", &reverse));
    p->reversed ^= reverse;
    TRY(button(p, ctx, 2, "Pick", &pick));
    TRY(button(p, ctx, 3, "Sort", &sort));
    TRY(button(p, ctx, 4, "Several", &several));
    if (several) p->table_flags ^= VIVA_TABLE_CHECKBOXES;
    TRY(button(p, ctx, 5, "Clear", &clear));
    VivaTableSelectArgs none = {.size = sizeof none, .key = 20, .mode = VIVA_TABLE_SELECT_CLEAR}, chosen = {.size = sizeof chosen, .key = 20, .mode = VIVA_TABLE_SELECT_ADD, .row_index = 3};
    VivaTableSortArgs by = {.size = sizeof by, .key = 20, .direction = VIVA_TABLE_SORT_DESCENDING, .column_key = 11};
    if (pick) TRY(viva_table_select(p->call, ctx, &chosen));
    if (clear) TRY(viva_table_select(p->call, ctx, &none));
    if (sort) TRY(viva_table_sort(p->call, ctx, &by));
    TRY(sized(p, ctx, 300, 180));
    VivaTableArgs a = {.size = sizeof a, .key = 20, .flags = VIVA_TABLE_STRIPED | p->table_flags, .row_count = 5, .column_count = 2, .row_height = 26};
    TRY(viva_table_begin(p->call, ctx, &a));
    for (uint32_t i = 0; i < 2; i++) {
        VivaStr title = SPAN(titles[i]);
        VivaTableColumnArgs c = {.size = sizeof c, .flags = i ? VIVA_TABLE_COLUMN_SORTABLE : 0, .key = 10 + i, .width = 120, .title = &title};
        TRY(viva_table_column(p->call, ctx, &c));
    }
    for (uint32_t i = 0; i < 5; i++) {
        uint32_t row = p->reversed ? 4 - i : i;
        char name[24], size[24];
        snprintf(name, sizeof name, "Row %u", (unsigned)row);
        snprintf(size, sizeof size, "%u KB", (unsigned)(row * row));
        VivaStr cells[] = {SPAN(name), SPAN(size)};
        VivaTableRowArgs r = {.size = sizeof r, .cell_count = 2, .key = 100 + row, .cells = cells};
        TRY(viva_table_row(p->call, ctx, &r));
    }
    VivaTableOut out = {.size = sizeof out};
    TRY(viva_table_end(p->call, ctx, &out));
    if (out.flags & VIVA_TABLE_OUT_CLICKED_ROW) say(p, "clicked %u in row %d", (unsigned)out.clicked_row_key, (int)out.clicked_row);
    if (out.flags & VIVA_TABLE_OUT_SORT_CHANGED) say(p, "sorted by %u, %u", (unsigned)out.sort_column_key, (unsigned)out.sort_direction);
    uint32_t keys = 0;
    for (uint32_t i = 0; i < 5; i++) {
        VivaTableChosenArgs q = {.size = sizeof q, .key = 20, .row_key = 100 + i};
        uint32_t yes = 0;
        TRY(viva_table_chosen(p->call, ctx, &q, &yes));
        keys |= yes << i;
    }
    char line[96];
    snprintf(line, sizeof line, "%u chosen: %x, %u at %d, sort %u %u", (unsigned)out.selected_count, (unsigned)keys, (unsigned)out.selected_key, (int)out.selected_row,
             (unsigned)out.sort_column_key, (unsigned)out.sort_direction);
    return text(p, ctx, line);
}

static VivaStatus half_table(Page *p, VivaCtx ctx) {
    uint32_t hit;
    VivaTableArgs a = {.size = sizeof a, .key = 20, .row_count = 1, .column_count = 1};
    VivaTableOut out = {.size = sizeof out};
    TRY(sized(p, ctx, 300, 180));
    TRY(viva_table_begin(p->call, ctx, &a));
    int first = viva_table_end(p->call, ctx, &out);
    TRY(button(p, ctx, 1, "After it", &hit));
    if (!p->count++) say(p, "not whole %d", first);
    return VIVA_OK;
}

PART(all) {
    Page *p = user;
    TRY(text(p, ctx, p->said));
    return p->show(p, ctx);
}

static VivaStatus draw(VivaCtx ctx, void *instance) {
    VivaLayoutArgs layout = {.size = sizeof layout, .mask = VIVA_LAYOUT_ITEMS, .items = VIVA_ALIGN_START};
    Page *p = instance;
    TRY(viva_layout(p->call, ctx, &layout));
    return viva_column(p->call, ctx, 1, 1, 6, all, p);
}

static VivaStatus stop(void *instance) { return VIVA_OK; }
static VivaStatus destroy(void *instance) { free(instance); return VIVA_OK; }
static const VivaPlugin plugin = {VIVA_ABI_MAJOR, VIVA_ABI_MINOR, sizeof(VivaPlugin), VIVA_BUILD_ID, VIVA_FEATURE_REDRAW, draw, stop, destroy};

VIVA_PLUGIN_EXPORT VivaStatus viva_plugin_open(VivaCall call, uint64_t abi, uint64_t owner, uint64_t generation, const VivaPlugin **table, void **instance) {
    Page *p = calloc(1, sizeof *p);
    if (!p) return VIVA_ERR_INTERNAL;
    p->call = call;
    p->owner = owner;
    p->generation = generation;
    strcpy(p->said, "ready");
    *table = &plugin;
    *instance = p;
    return VIVA_OK;
}

/* toolWindow:page, and for the images the file as the locale. */
VIVA_PLUGIN_EXPORT int32_t lithe_native_bind_v1(void *instance, uint64_t owner, const char *surface, const char *locale, LitheNativeInvoke invoke) {
    static const struct { const char *name; VivaStatus (*show)(Page *, VivaCtx); } pages[] = {{"images", images}, {"menus", menus}, {"scrolls", scrolls},
        {"events", events}, {"controls", controls}, {"drags", drags}, {"tree", tree}, {"table", table}, {"halfTable", half_table}};
    Page *p = instance;
    snprintf(p->path, sizeof p->path, "%s", locale);
    for (size_t i = 0; i < sizeof pages / sizeof *pages; i++)
        if (!strcmp(strchr(surface, ':') + 1, pages[i].name)) p->show = pages[i].show;
    return !p->show;
}
