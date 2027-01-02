/* A tool window for the tests of a view in its own process. It is made the way the panels
 * of plugins are: icon buttons and rows it paints itself, a list, a field it clears on
 * Escape, a dialog, a shortcut, and calls to its backend whose answers it shows. */
#include "viva.h"
#include "lithe_native.h"
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#ifdef _WIN32
#include <windows.h>
#define wait_forever() Sleep(INFINITE)
#else
#include <unistd.h>
#define wait_forever() pause()
#endif

enum { ROWS = 2000 };

struct Panel;
typedef struct { struct Panel *p; uint32_t row; } Target;
typedef struct Panel {
    VivaCall call;
    uint64_t owner, generation, request;
    LitheNativeInvoke invoke;
    LitheNativeCancel cancel;
    int selected, dialog, focus, jump, clear, spin, submitted, chords, narrow, watch, late, follow;
#ifdef EDITOR_INPUT
    int queued;
#endif
    int64_t next;
    uint32_t color, answers, notices, drawn_notices;
    char title[128], answer[160], notice[160], filter[64], link[64];
    Target rows[ROWS];
} Panel;

#define TRY(call) do { VivaStatus rc = call; if (rc != VIVA_OK) return rc; } while (0)
#define PART(name) static VivaStatus name(VivaCtx ctx, void *user)
#define SPAN(s) {s, (uint32_t)strlen(s), 0}

static void redraw(Panel *p) { (void)viva_request_redraw(p->call, p->owner, p->generation); }

static VivaStatus say(Panel *p, VivaCtx ctx, const char *text) {
    VivaStr s = SPAN(text);
    VivaParagraphArgs a = {.size = sizeof a, .mask = VIVA_TEXT_FONT_SIZE | VIVA_TEXT_COLOR | VIVA_TEXT_MAX_LINES, .text = &s, .max_lines = 1, .font_size = 12,
        .color = {.token = VIVA_COLOR_MUTED_FOREGROUND}};
    return viva_paragraph(p->call, ctx, &a);
}

static VivaStatus button(Panel *p, VivaCtx ctx, uint32_t key, const char *label, int *clicked) {
    uint32_t hit = 0;
    TRY(viva_button_variant(p->call, ctx, key, VIVA_BUTTON_GHOST, label, (uint32_t)strlen(label), &hit));
    if (hit && clicked) *clicked = 1;
    return VIVA_OK;
}

static VivaStatus paint_tool(VivaCtx ctx, uint64_t owner, uint64_t generation, const VivaPaintInfo *info, void *user) {
    Panel *p = user;
    static const VivaPathCommand arrow[] = {{VIVA_PATH_MOVE, 4, 10}, {VIVA_PATH_CUBIC, 16, 10, 4, 2, 16, 2}, {VIVA_PATH_LINE, 12, 14}, {VIVA_PATH_CLOSE}};
    int hovered = info->state & VIVA_STATE_HOVERED;
    if (hovered) {
        VivaPaintRoundedArgs a = {.size = sizeof a, .width = info->width, .height = info->height, .radius = 5, .color = {.token = VIVA_COLOR_ACCENT}};
        TRY(viva_paint_rounded(p->call, ctx, &a));
    }
    VivaPaintPathArgs a = {.size = sizeof a, .command_count = 4, .commands = arrow, .cap = VIVA_CAP_ROUND, .join = VIVA_JOIN_ROUND, .x = 3, .y = 3, .width = 18,
        .height = 18, .view_box = 20, .view_height = 20, .stroke_width = 1.5f, .stroke = {.token = hovered ? VIVA_COLOR_PRIMARY : VIVA_COLOR_FOREGROUND}};
    return viva_paint_path(p->call, ctx, &a);
}

static VivaStatus paint_row(VivaCtx ctx, uint64_t owner, uint64_t generation, const VivaPaintInfo *info, void *user) {
    const Target *t = user;
    Panel *p = t->p;
    int active = p->selected == (int)t->row;
    if (active) {
        VivaPaintRectArgs a = {.size = sizeof a, .width = info->width, .height = info->height, .color = {.token = VIVA_COLOR_ACCENT}};
        TRY(viva_paint_rect(p->call, ctx, &a));
    }
    char name[64];
    VivaStr s = {name, (uint32_t)snprintf(name, sizeof name, "%s package %u, %.0f wide", info->state & VIVA_STATE_HOVERED ? ">" : "-", (unsigned)t->row, info->width), 0};
    VivaPaintTextArgs b = {.size = sizeof b, .align = VIVA_ALIGN_START, .x = 8, .width = info->width - 16, .height = info->height, .font_size = 12,
        .weight = active ? 0.23f : 0, .text = &s, .color = {.token = active ? VIVA_COLOR_ACCENT_FOREGROUND : VIVA_COLOR_FOREGROUND}};
    return viva_paint_text(p->call, ctx, &b);
}

/* Mixes a color of the theme by itself, and moves for five frames after a click. Looks
 * for something new every ten seconds. */
static VivaStatus paint_bar(VivaCtx ctx, uint64_t owner, uint64_t generation, const VivaPaintInfo *info, void *user) {
    Panel *p = user;
    VivaThemeArgs args = {.size = sizeof args};
    VivaThemeInfo theme = {.size = sizeof theme};
    TRY(viva_theme(p->call, ctx, &args, &theme));
    VivaColor c = theme.primary;
    c.a = 120;
    if (p->spin > 0 && p->spin < 6) {
        p->spin++;
        VivaRequestFrameArgs next = {.size = sizeof next, .delay_ns = 20000000};
        TRY(viva_request_frame_in(p->call, ctx, &next));
    }
    if (p->watch) {
        if (!p->next) p->next = info->now_ns + 10000000000;
        if (info->now_ns >= p->next) p->late = 1, p->next = info->now_ns + 10000000000, redraw(p);
        VivaRequestFrameArgs next = {.size = sizeof next, .delay_ns = p->next - info->now_ns};
        TRY(viva_request_frame_in(p->call, ctx, &next));
    }
    VivaPaintClipArgs clip = {.size = sizeof clip, .flags = VIVA_CLIP_ROUNDED, .width = info->width, .height = info->height, .radius = 4};
    TRY(viva_paint_clip(p->call, ctx, &clip));
    VivaPaintRectArgs a = {.size = sizeof a, .width = info->width * (float)(p->spin + 1) / 8, .height = info->height, .color = c};
    TRY(viva_paint_rect(p->call, ctx, &a));
    return viva_paint_unclip(p->call, ctx, &clip);
}

static VivaStatus painted(Panel *p, VivaCtx ctx, VivaStatus (*paint)(VivaCtx, uint64_t, uint64_t, const VivaPaintInfo *, void *), void *user) {
    VivaDrawArgs a = {.size = sizeof a, .on_paint = paint, .user = user, .owner = p->owner, .generation = p->generation};
    return viva_draw(p->call, ctx, &a);
}

static void call(Panel *p, uint64_t id, const char *function, const char *params);

static void done(void *instance, uint64_t id, uint32_t status, const uint8_t *result, uint32_t n) {
    Panel *p = instance;
    if (id == p->request) p->request = 0;
    snprintf(p->answer, sizeof p->answer, "answer %u to %u: %u %.*s", (unsigned)++p->answers, (unsigned)id, (unsigned)status, (int)n, result ? (const char *)result : "");
#ifdef EDITOR_RETRY
    if (id == 100 && status == LITHE_NATIVE_FAILED) call(p, 102, "slow", "[2]");
#endif
#ifdef EDITOR_INPUT
    if (id == 100 && p->queued) {
        p->queued = 0;
        call(p, 102, "slow", "[2]");
    }
#endif
    redraw(p);
}

static void call(Panel *p, uint64_t id, const char *function, const char *params) {
    uint32_t rc = p->invoke ? p->invoke(p->owner, id, function, (uint32_t)strlen(function), (const uint8_t *)params, (uint32_t)strlen(params), done) : LITHE_NATIVE_UNAVAILABLE;
    if (rc) snprintf(p->answer, sizeof p->answer, "refused %u: %u", (unsigned)id, (unsigned)rc);
    else p->request = id;
}

static void edited(uint64_t owner, uint64_t generation, const VivaEditEvent *event, void *user) {
    Panel *p = user;
    if (event->action == VIVA_EDIT_CANCEL) p->clear = 1;
    else p->submitted++, snprintf(p->answer, sizeof p->answer, "submitted %.*s", (int)event->value.len, event->value.data);
#ifdef EDITOR_SUBMIT
    if (event->action == VIVA_EDIT_SUBMIT && event->value.len == 4 && !memcmp(event->value.data, "edit", 4))
        call(p, 100, "slow", "[]");
#endif
    redraw(p);
}

PART(tools) {
    Panel *p = user;
    int reload = 0, ask = 0, copy = 0;
    TRY(viva_tooltip(p->call, ctx, VIVA_TOOLTIP_SIDE_DEFAULT, "Reload", 6));
    VivaLayoutArgs layout = {.size = sizeof layout, .mask = VIVA_LAYOUT_WIDTH | VIVA_LAYOUT_HEIGHT | VIVA_LAYOUT_SHRINK, .width = 24, .height = 24};
    TRY(viva_layout(p->call, ctx, &layout));
    TRY(painted(p, ctx, paint_tool, p));
    TRY(button(p, ctx, 1, "Reload", &reload));
    if (reload) call(p, ++p->color, "list", "{\"page\":1}");
    TRY(button(p, ctx, 2, "Dialog", &ask));
    if (ask) p->dialog = 1;
    TRY(button(p, ctx, 3, "Copy", &copy));
    if (copy) {
        VivaStr text = SPAN("copied 中文");
        VivaClipboardArgs a = {.size = sizeof a, .text = &text};
        TRY(viva_clipboard_set(p->call, ctx, &a));
    }
    int find = 0, jump = 0, spin = 0;
    TRY(button(p, ctx, 4, "Jump", &jump));
    TRY(button(p, ctx, 5, "Spin", &spin));
    TRY(button(p, ctx, 6, "Focus", &find));
    TRY(button(p, ctx, 7, "Follow", &p->follow));
    if (find) p->focus = 1, redraw(p);
    if (jump) p->jump = 1, redraw(p);
    if (spin) p->spin = 1, redraw(p);
    VivaStr s = {"s", 1, 0};
    VivaShortcutArgs a = {.size = sizeof a, .key = 1, .flags = VIVA_SHORTCUT_PRIMARY, .owner = p->owner, .generation = p->generation, .chord = &s};
    uint32_t pressed = 0;
    TRY(viva_shortcut(p->call, ctx, &a, &pressed));
    if (pressed) p->chords++, snprintf(p->answer, sizeof p->answer, "shortcut %d", p->chords);
    return VIVA_OK;
}

PART(orders) {
    Panel *p = user;
    static const VivaPathCommand cube[] = {{VIVA_PATH_MOVE, 3, 3}, {VIVA_PATH_LINE, 17, 3}, {VIVA_PATH_LINE, 17, 17}, {VIVA_PATH_LINE, 3, 17}, {VIVA_PATH_CLOSE}};
    VivaLayoutArgs layout = {.size = sizeof layout, .mask = VIVA_LAYOUT_WIDTH | VIVA_LAYOUT_HEIGHT, .width = 16, .height = 16};
    TRY(viva_layout(p->call, ctx, &layout));
    VivaIconArgs icon = {.size = sizeof icon, .view_box = 20, .view_height = 20, .stroke = 1.5f, .command_count = 5, .commands = cube};
    TRY(viva_icon(p->call, ctx, &icon));
    int slow = 0, stop = 0, again = 0, bad = 0, crash = 0, hang = 0;
    TRY(button(p, ctx, 1, "Slow", &slow));
    if (slow) call(p, 100, "slow", "[]");
    TRY(button(p, ctx, 2, "Again", &again));
    if (again) call(p, 100, "slow", "[]");
    TRY(button(p, ctx, 3, "Stop", &stop));
    if (stop && p->cancel) snprintf(p->answer, sizeof p->answer, "cancelled: %u", (unsigned)p->cancel(p->owner, 100));
    TRY(button(p, ctx, 4, "Fail", &bad));
    if (bad) call(p, 101, "fail", "[]");
    TRY(button(p, ctx, 5, "Crash", &crash));
    if (crash) *(volatile char *)1 = 0;
    TRY(button(p, ctx, 6, "Hang", &hang));
    if (hang) for (;;) wait_forever();
    TRY(button(p, ctx, 7, "Watch", &p->watch));
    if (p->late) p->late = 0, call(p, 102, "tick", "[]");
    if (p->follow && p->request != 103) call(p, 103, "follow", "[]");
#ifdef UNSUPPORTED
    if (p->answers) {
        VivaCustomLayoutArgs layout = {.size = sizeof layout};
        return viva_custom_layout(p->call, ctx, &layout);
    }
#endif
    return VIVA_OK;
}

PART(search) {
    Panel *p = user;
    VivaStr label = {"Filter", 6, 0}, hint = {"Find a package", 14, 0}, none = {"", 0, 0};
    VivaTextInputArgs a = {.size = sizeof a, .key = 1, .label = &label, .placeholder = &hint, .value = p->clear ? &none : NULL,
        .on_submit = edited, .submit_user = p, .on_cancel = edited, .cancel_user = p, .owner = p->owner, .generation = p->generation};
    VivaInputState s = {.size = sizeof s};
    p->clear = 0;
    if (p->focus) {
        p->focus = 0;
        VivaFocusArgs focus = {.size = sizeof focus, .mask = VIVA_FOCUS_REQUEST, .owner = p->owner, .generation = p->generation};
        TRY(viva_focus(p->call, ctx, &focus));
    }
    VivaLayoutArgs layout = {.size = sizeof layout, .mask = VIVA_LAYOUT_WIDTH, .width = 150};
    TRY(viva_layout(p->call, ctx, &layout));
    TRY(viva_text_field(p->call, ctx, &a, &s));
#ifdef EDITOR_INPUT
    if ((s.flags & VIVA_INPUT_CHANGED) && !(s.flags & VIVA_INPUT_COMPOSING)) {
#ifdef CRASH_BEFORE_INVOKE
        if (s.value.len == 1) *(volatile char *)1 = 0;
#endif
        if (s.value.len == 1) call(p, 100, "slow", "[]");
        if (s.value.len == 2) p->queued = 1;
        if (s.value.len == 3) call(p, 101, "fail", "[]");
    }
#endif
    snprintf(p->filter, sizeof p->filter, "%.*s%s", (int)s.value.len, s.value.data ? s.value.data : "", s.flags & VIVA_INPUT_FOCUSED ? "|" : "");
    TRY(say(p, ctx, p->filter));
    VivaLayoutArgs bar = {.size = sizeof bar, .mask = VIVA_LAYOUT_GROW | VIVA_LAYOUT_HEIGHT, .grow = 1, .height = 12};
    TRY(viva_layout(p->call, ctx, &bar));
    TRY(painted(p, ctx, paint_bar, p));
    return viva_column(p->call, ctx, 3, 0, 0, NULL, NULL);
}

static VivaStatus row(VivaCtx ctx, void *user, uint32_t index, uint32_t key) {
    Panel *p = user;
    Target *t = &p->rows[index];
    *t = (Target){p, index};
    char name[32];
    snprintf(name, sizeof name, "Package %u", (unsigned)index);
    VivaLayoutArgs layout = {.size = sizeof layout, .mask = VIVA_LAYOUT_HEIGHT | VIVA_LAYOUT_GROW | VIVA_LAYOUT_CLIP, .grow = 1, .height = 24, .clip = 1};
    TRY(viva_layout(p->call, ctx, &layout));
    TRY(painted(p, ctx, paint_row, t));
    VivaStyleArgs style = {.size = sizeof style, .mask = VIVA_STYLE_FOREGROUND};
    TRY(viva_style(p->call, ctx, &style));
    int hit = 0;
    TRY(button(p, ctx, 10, name, &hit));
    if (hit) p->selected = (int)index, redraw(p);
    return VIVA_OK;
}

PART(notes) {
    Panel *p = user;
    VivaStr text = SPAN("### Notes\n\nSome *text* and [a link](https://example.com/a).\n\n- one\n- two\n\n`code`");
    VivaMarkdownArgs a = {.size = sizeof a, .key = 1, .font_size = 12, .source = &text};
    VivaMarkdownState s = {.size = sizeof s};
    TRY(viva_markdown(p->call, ctx, &a, &s));
    if (s.flags & VIVA_MARKDOWN_LINK_CLICKED) snprintf(p->link, sizeof p->link, "%.*s", (int)s.clicked_link.len, s.clicked_link.data);
    TRY(say(p, ctx, p->link));
    for (int i = 0; i < 20; i++) {
        char line[32];
        snprintf(line, sizeof line, "Line %d", i);
        TRY(say(p, ctx, line));
    }
    return VIVA_OK;
}

PART(panes) {
    Panel *p = user;
    VivaListArgs list = {.size = sizeof list, .key = 1, .row_count = ROWS, .grow = 1, .row_height = 24, .row_callback = row, .user = p};
    TRY(viva_list(p->call, ctx, &list));
    if (p->narrow) return say(p, ctx, "narrow");
    VivaLayoutArgs layout = {.size = sizeof layout, .mask = VIVA_LAYOUT_WIDTH, .width = 170};
    TRY(viva_layout(p->call, ctx, &layout));
    VivaScrollArgs a = {.size = sizeof a, .key = 2, .flags = VIVA_SCROLL_FLAG_SCROLLBARS | (p->jump ? VIVA_SCROLL_FLAG_SET_OFFSET : 0),
        .direction = VIVA_SCROLL_DIRECTION_VERTICAL, .gap = 4, .offset = 60, .children = notes, .user = p};
    p->jump = 0;
    return viva_scroll(p->call, ctx, &a, NULL);
}

PART(question) {
    Panel *p = user;
    VivaStr label = {"Reason", 6, 0};
    VivaTextInputArgs a = {.size = sizeof a, .key = 1, .label = &label, .owner = p->owner, .generation = p->generation};
    VivaInputState s = {.size = sizeof s};
    TRY(say(p, ctx, "Really remove it?"));
    return viva_text_field(p->call, ctx, &a, &s);
}

PART(choice) {
    Panel *p = user;
    int yes = 0, no = 0;
    TRY(button(p, ctx, 1, "Keep", &no));
    TRY(button(p, ctx, 2, "Remove", &yes));
    if (yes || no) p->dialog = 0, redraw(p);
    if (yes) snprintf(p->answer, sizeof p->answer, "removed");
    return VIVA_OK;
}

PART(all) {
    Panel *p = user;
    TRY(say(p, ctx, p->title));
    TRY(viva_row(p->call, ctx, 1, 0, 4, tools, p));
    TRY(viva_row(p->call, ctx, 2, 0, 4, orders, p));
    TRY(viva_row(p->call, ctx, 3, 0, 6, search, p));
    /* A fast follow reply must not overwrite the notification under test. */
    if (p->notices) TRY(say(p, ctx, p->notice));
    TRY(say(p, ctx, p->answer));
    TRY(viva_divider(p->call, ctx));
    TRY(viva_row(p->call, ctx, 4, 1, 6, panes, p));
    if (!p->dialog) return VIVA_OK;
    VivaStr title = {"Remove", 6, 0}, more = {"It cannot be undone.", 20, 0};
    VivaDialogArgs a = {.size = sizeof a, .key = 1, .width = 280, .open = 1, .title = &title, .description = &more, .body = question, .body_user = p,
        .footer = choice, .footer_user = p};
    uint32_t state = 0;
    TRY(viva_dialog(p->call, ctx, &a, &state));
    if (state & VIVA_OVERLAY_DISMISSED) p->dialog = 0, redraw(p);
    return VIVA_OK;
}

/* Finds out how wide the whole panel is, to lay it out accordingly. */
static VivaStatus measure(VivaCtx ctx, uint64_t owner, uint64_t generation, const VivaPaintInfo *info, void *user) {
    Panel *p = user;
    int narrow = info->width < 440;
    if (narrow != p->narrow) p->narrow = narrow, redraw(p);
    return VIVA_OK;
}

static VivaStatus draw(VivaCtx ctx, void *instance) {
    Panel *p = instance;
#ifdef FAIL_DRAW_ON_NOTIFY
    if (p->notices) return VIVA_ERR_INTERNAL;
#endif
    p->drawn_notices = p->notices;
    TRY(painted(p, ctx, measure, p));
    VivaLayoutArgs layout = {.size = sizeof layout, .mask = VIVA_LAYOUT_GROW | VIVA_LAYOUT_PAD_TOP | VIVA_LAYOUT_PAD_LEFT, .grow = 1, .pad_top = 6, .pad_left = 6};
    TRY(viva_layout(p->call, ctx, &layout));
    return viva_column(p->call, ctx, 1, 1, 6, all, p);
}

static VivaStatus stop(void *instance) { return VIVA_OK; }
static VivaStatus destroy(void *instance) { free(instance); return VIVA_OK; }
static const VivaPlugin plugin = {VIVA_ABI_MAJOR, VIVA_ABI_MINOR, sizeof(VivaPlugin), VIVA_BUILD_ID, VIVA_FEATURE_REDRAW, draw, stop, destroy};

#ifndef NO_ENTRY
VIVA_PLUGIN_EXPORT VivaStatus viva_plugin_open(VivaCall call, uint64_t abi, uint64_t owner, uint64_t generation, const VivaPlugin **table, void **instance) {
    if (!(abi >> 48 & VIVA_FEATURE_REDRAW)) return VIVA_ERR_INTERNAL;
#ifdef TEST_DECLARED_DEPENDENCY
    extern int lithe_process_dependency(void);
    if (lithe_process_dependency() != 42) return VIVA_ERR_INTERNAL;
#endif
#ifdef CRASH_OPEN
    *(volatile char *)1 = 0;
#endif
#ifdef REFUSE_OPEN
    return VIVA_ERR_LIMIT;
#endif
    Panel *p = calloc(1, sizeof *p);
    if (!p) return VIVA_ERR_INTERNAL;
    p->call = call;
    p->owner = owner;
    p->generation = generation;
    p->selected = -1;
    *table = &plugin;
    *instance = p;
    return VIVA_OK;
}
#endif

VIVA_PLUGIN_EXPORT int32_t lithe_native_bind_v1(void *instance, uint64_t owner, const char *surface, const char *locale, LitheNativeInvoke invoke) {
    Panel *p = instance;
    if (p->owner != owner || !strcmp(surface, "toolWindow:refused")) return 7;
    p->invoke = invoke;
    snprintf(p->title, sizeof p->title, "%s, %s", surface, locale);
    return 0;
}

#ifndef ONE_CALL
VIVA_PLUGIN_EXPORT int32_t lithe_native_bind_v2(void *instance, uint64_t owner, const char *surface, const char *locale, LitheNativeInvoke invoke,
                                                LitheNativeCancel cancel, uint32_t max_pending) {
    int32_t rc = lithe_native_bind_v1(instance, owner, surface, locale, invoke);
    Panel *p = instance;
    p->cancel = cancel;
    size_t n = strlen(p->title);
    snprintf(p->title + n, sizeof p->title - n, ", %u calls", (unsigned)max_pending);
    return rc;
}
#endif

VIVA_PLUGIN_EXPORT int32_t lithe_native_editor_title(void *instance, const char *title) {
    Panel *p = instance;
    size_t n = strlen(p->title);
    snprintf(p->title + n, sizeof p->title - n, ", %s", title);
    return !strcmp(title, "refused");
}

#ifndef NO_DOCUMENT
VIVA_PLUGIN_EXPORT int32_t lithe_native_editor_document(void *instance, const char *document) {
    Panel *p = instance;
    size_t n = strlen(p->title);
    snprintf(p->title + n, sizeof p->title - n, ", %s", document);
    return strstr(document, "refused") != NULL;
}
#endif

#ifndef NO_FIND
VIVA_PLUGIN_EXPORT int32_t lithe_native_find(void *instance) {
    Panel *p = instance;
    p->focus = 1;
    redraw(p);
    return LITHE_NATIVE_OK;
}
#endif

#ifndef NO_NOTIFY
VIVA_PLUGIN_EXPORT void lithe_native_notify(void *instance, const char *topic, uint32_t topic_len,
                                            const uint8_t *payload, uint32_t payload_len) {
    Panel *p = instance;
    p->notices++;
    snprintf(p->notice, sizeof p->notice, "notify %u %.*s: %.*s", (unsigned)p->notices,
             (int)topic_len, topic ? topic : "", (int)payload_len, payload ? (const char *)payload : "");
    if (topic_len == 7 && !memcmp(topic, "refresh", 7)) {
        size_t used = strlen(p->notice);
        snprintf(p->notice + used, sizeof p->notice - used, " after draw %u", (unsigned)p->drawn_notices);
        call(p, 200 + p->notices, "follow", "[]");
    }
    redraw(p);
}
#endif
