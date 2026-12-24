/* A settings page for the tests of a page in its own process. It has one of each control
 * and treats them in the ways plugins do: "Shape" waits for the settings to come back,
 * "Fixed" never takes the user's choice, "Lines" gives its field a value only once. */
#include "viva.h"
#include "lithe_native_terminal.h"
#include <signal.h>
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

typedef struct {
    VivaCall call;
    uint64_t owner, generation;
    int32_t (*update)(uint64_t, const uint8_t *, uint32_t);
    int shape, lines, clicks, help, sync, editing;
    char title[64], typed[64];
} Page;

#define TRY(call) do { VivaStatus rc = call; if (rc != VIVA_OK) return rc; } while (0)
#define ROW(name) static VivaStatus name(VivaCtx ctx, void *user)

static VivaStatus change(Page *p, const char *format, int value) {
    char patch[64];
    int n = snprintf(patch, sizeof patch, format, value);
    return p->update(p->owner, (const uint8_t *)patch, (uint32_t)n) == LITHE_TERM_OK ? VIVA_OK : VIVA_ERR_INTERNAL;
}

static VivaStatus say(Page *p, VivaCtx ctx, const char *format, int value) {
    char text[96];
    VivaStr s = {text, (uint32_t)snprintf(text, sizeof text, format, value), 0};
    VivaParagraphArgs a = {.size = sizeof a, .mask = VIVA_TEXT_FONT_SIZE | VIVA_TEXT_COLOR, .text = &s, .font_size = 13, .color = {200, 60, 20, 255, 0}};
    return viva_paragraph(p->call, ctx, &a);
}

static VivaStatus button(Page *p, VivaCtx ctx, uint32_t key, const char *label, uint32_t *clicked) {
    return viva_button_variant(p->call, ctx, key, VIVA_BUTTON_SECONDARY, label, (uint32_t)strlen(label), clicked);
}

ROW(popover) { return say(user, ctx, "Explained", 0); }

ROW(top) {
    Page *p = user;
    uint32_t add = 0, help = 0;
    TRY(viva_tooltip(p->call, ctx, 0, "Adds one", 8));
    TRY(button(p, ctx, 1, "Add", &add));
    if (add) TRY(change(p, "{\"clicks\":%d}", ++p->clicks));
    TRY(say(p, ctx, "Clicks %d", p->clicks));
    TRY(button(p, ctx, 2, "Help", &help));
    if (help) p->help = 1;
    if (!p->help) return VIVA_OK;
    VivaStr title = {"About", 5, 0};
    VivaPopoverArgs a = {.size = sizeof a, .key = 2, .anchor_key = 2, .flags = VIVA_POPOVER_INSTANT, .open = 1, .width = 160, .title = &title, .body = popover, .user = p};
    uint32_t state = 0;
    TRY(viva_popover(p->call, ctx, &a, &state));
    if (!(state & VIVA_OVERLAY_OPEN)) p->help = 0;
    return VIVA_OK;
}

ROW(choices) {
    Page *p = user;
    VivaStr names[] = {{"Block", 5, 0}, {"Bar", 3, 0}, {"Underline", 9, 0}}, label = {"Shape", 5, 0};
    VivaChoiceArgs a = {.size = sizeof a, .key = 1, .flags = VIVA_CHOICE_SET_VALUE, .value = p->shape, .label = &label, .options = names, .count = 3,
        .owner = p->owner, .generation = p->generation};
    VivaChoiceState s = {.size = sizeof s};
    TRY(viva_select(p->call, ctx, &a, &s));
    if (s.flags & VIVA_CHOICE_CHANGED) TRY(change(p, "{\"shape\":%d}", s.value));
    VivaStr fixed = {"Fixed", 5, 0};
    VivaChoiceArgs b = {.size = sizeof b, .key = 2, .flags = VIVA_CHOICE_SET_VALUE, .value = 1, .label = &fixed, .owner = p->owner, .generation = p->generation};
    VivaChoiceState t = {.size = sizeof t};
    TRY(viva_switch(p->call, ctx, &b, &t));
    if (t.flags & VIVA_CHOICE_CHANGED) TRY(change(p, "{\"fixed\":%d}", !!(t.flags & VIVA_CHOICE_CHECKED)));
    return VIVA_OK;
}

ROW(field) {
    Page *p = user;
    char digits[16];
    VivaStr label = {"Lines", 5, 0}, value = {digits, (uint32_t)snprintf(digits, sizeof digits, "%d", p->lines), 0};
    VivaTextInputArgs a = {.size = sizeof a, .key = 1, .label = &label, .value = p->sync ? &value : NULL, .owner = p->owner, .generation = p->generation};
    VivaInputState s = {.size = sizeof s};
    p->sync = 0;
    VivaLayoutArgs layout = {.size = sizeof layout, .mask = VIVA_LAYOUT_WIDTH, .width = 100};
    TRY(viva_layout(p->call, ctx, &layout));
    TRY(viva_text_field(p->call, ctx, &a, &s));
    if (s.flags & VIVA_INPUT_CHANGED) p->editing = 1;
    if (s.value.len < sizeof p->typed) {
        memcpy(p->typed, s.value.data ? s.value.data : "", s.value.len);
        p->typed[s.value.len] = 0;
    }
    if (p->editing && (s.flags & VIVA_INPUT_SUBMITTED || !(s.flags & VIVA_INPUT_FOCUSED))) {
        p->editing = 0;
        p->sync = 1;
        int lines = atoi(p->typed);
        if (lines > 0 && lines != p->lines) TRY(change(p, "{\"lines\":%d}", p->lines = lines));
    }
    TRY(say(p, ctx, "Typed %d", atoi(p->typed)));
    return say(p, ctx, "Focus %d", !!(s.flags & VIVA_INPUT_FOCUSED));
}

ROW(orders) {
    Page *p = user;
    uint32_t crash = 0, hang = 0;
    TRY(button(p, ctx, 1, "Crash", &crash));
    if (crash) *(volatile char *)1 = 0;
    TRY(button(p, ctx, 2, "Hang", &hang));
    if (hang) for (;;) wait_forever();
#ifdef UNSUPPORTED
    VivaMenuArgs menu = {.size = sizeof menu};
    uint32_t state = 0;
    return viva_menu(p->call, ctx, &menu, &state);
#endif
    return VIVA_OK;
}

ROW(rows) {
    Page *p = user;
    VivaStr title = {p->title, (uint32_t)strlen(p->title), 0};
    TRY(viva_text(p->call, ctx, 0, title.data, title.len));
    TRY(viva_row(p->call, ctx, 1, 0, 8, top, p));
    TRY(viva_divider(p->call, ctx));
    TRY(viva_row(p->call, ctx, 2, 0, 8, choices, p));
    TRY(viva_row(p->call, ctx, 3, 0, 8, field, p));
    VivaStyleArgs style = {.size = sizeof style, .mask = VIVA_STYLE_BACKGROUND | VIVA_STYLE_RADIUS, .background = {230, 230, 250, 255, 0}, .radius = 6};
    TRY(viva_style(p->call, ctx, &style));
    TRY(viva_row(p->call, ctx, 4, 0, 8, orders, p));
    for (int i = 0; i < 12; i++) TRY(say(p, ctx, "Row %d", i));
    return VIVA_OK;
}

static VivaStatus draw(VivaCtx ctx, void *instance) {
    Page *p = instance;
    VivaLayoutArgs layout = {.size = sizeof layout, .mask = VIVA_LAYOUT_GROW | VIVA_LAYOUT_PAD_TOP | VIVA_LAYOUT_PAD_LEFT | VIVA_LAYOUT_ITEMS, .grow = 1,
        .pad_top = 10, .pad_left = 10, .items = VIVA_ALIGN_START};
    TRY(viva_layout(p->call, ctx, &layout));
    VivaScrollArgs scroll = {.size = sizeof scroll, .key = 1, .flags = VIVA_SCROLL_FLAG_SCROLLBARS, .direction = VIVA_SCROLL_DIRECTION_VERTICAL, .grow = 1, .gap = 6,
        .children = rows, .user = p};
    VivaScrollState state = {.size = sizeof state};
    return viva_scroll(p->call, ctx, &scroll, &state);
}

static VivaStatus stop(void *instance) { return VIVA_OK; }
static VivaStatus destroy(void *instance) { free(instance); return VIVA_OK; }

static int number(const char *config, const char *name, int otherwise) {
    const char *at = strstr(config, name);
    return at ? atoi(at + strlen(name)) : otherwise;
}

static int32_t configure(void *instance, const uint8_t *json, uint32_t len) {
    Page *p = instance;
    char *config = calloc(1, (size_t)len + 1);
    if (!config) return LITHE_TERM_FAILED;
    memcpy(config, json, len);
    int lines = number(config, "\"lines\":", 0);
    int32_t rc = strstr(config, "\"reject\"") ? LITHE_TERM_INVALID : LITHE_TERM_OK;
    p->shape = number(config, "\"shape\":", 0);
    if (!p->editing || lines != p->lines) p->sync = 1, p->editing = 0;
    p->lines = lines;
    const char *title = strstr(config, "\"title\":\"");
    if (title) snprintf(p->title, sizeof p->title, "%.*s", (int)strcspn(title + 9, "\""), title + 9);
    free(config);
    return rc;
}

#define TABLE_NAME(sha) lithe_native_terminal_viva_v1_##sha
#define TABLE(sha) TABLE_NAME(sha)
VIVA_PLUGIN_EXPORT const VivaPlugin TABLE(TEST_VIVA_SHA256) = {
    VIVA_ABI_MAJOR, VIVA_ABI_MINOR, sizeof(VivaPlugin), VIVA_BUILD_ID, 0, draw, stop, destroy
};

VIVA_PLUGIN_EXPORT VivaStatus viva_plugin_open(VivaCall call, uint64_t abi, uint64_t owner, uint64_t generation,
                                               const VivaPlugin **table, void **instance) {
    Page *p = calloc(1, sizeof *p);
    if (!p) return VIVA_ERR_INTERNAL;
    p->call = call;
    p->owner = owner;
    p->generation = generation;
    *table = &TABLE(TEST_VIVA_SHA256);
    *instance = p;
    return VIVA_OK;
}

#ifndef NO_SETTINGS
VIVA_PLUGIN_EXPORT int32_t lithe_native_terminal_settings_bind_v1(void *instance, const LitheTerminalSettingsHostV1 *h, uint32_t capacity,
                                                                 LitheTerminalSettingsPluginV1 *out) {
    ((Page *)instance)->update = h->update;
    *out = (LitheTerminalSettingsPluginV1){sizeof *out, LITHE_TERM_ABI, configure};
    return LITHE_TERM_OK;
}
#endif
