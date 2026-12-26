/* Load the shipping library exactly once. A Go c-shared runtime must not be unloaded. */
#include <motty_abi/viva.h>
#include <motty_abi/lithe_native_terminal.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#ifdef _WIN32
#include <windows.h>
#define symbol(name) GetProcAddress(lib, name)
#else
#include <dlfcn.h>
#define symbol(name) dlsym(lib, name)
#endif

#define CHECK(expr) do { if (!(expr)) { \
    fprintf(stderr, "probe:%d: %s\n", __LINE__, #expr); exit(1); \
} } while (0)

typedef int32_t (*Bind)(void *, const LitheTerminalHostV1 *, uint32_t, LitheTerminalPluginV1 *);
typedef int32_t (*BindSettings)(void *, const LitheTerminalSettingsHostV1 *, uint32_t, LitheTerminalSettingsPluginV1 *);
static _Thread_local int ui_thread;
static VivaDrawArgs draw;
static VivaTextCallback insert;
static void *text_user;
static int ready, resized, painted, grounds, cursors, frames, received, sent, settings_drawn, settings_updates;

static int same_color(VivaColor color, uint8_t r, uint8_t g, uint8_t b) {
    return !color.token && color.r == r && color.g == g && color.b == b && color.a == 255;
}

static VivaStatus VIVA_CALL dispatch(VivaCtx ctx, uint32_t op, const void *args, void *out) {
    CHECK(ui_thread && ctx == 1);
    switch (op) {
    case VIVA_OP_DRAW:
        draw = *(const VivaDrawArgs *)args;
        CHECK(draw.size == sizeof draw && draw.owner == 42 && draw.generation == 7);
        break;
    case VIVA_OP_CONTROL: {
        const VivaControlArgs *control = args;
        CHECK(control->size == sizeof *control && control->role == VIVA_ROLE_TERMINAL);
        CHECK(control->on_key && control->on_text && control->on_pointer && control->on_scroll);
        CHECK(control->text_flags == (VIVA_CONTROL_TEXT_NAVIGATION_KEYS | VIVA_CONTROL_TEXT_ALT_SENDS_ESCAPE));
        insert = control->on_text;
        text_user = control->text_user;
        *(uint32_t *)out = 0;
        break;
    }
    case VIVA_OP_MONO_CELL_SIZE:
        ((VivaMonoCellSize *)out)->width = 10;
        ((VivaMonoCellSize *)out)->height = 18;
        break;
    case VIVA_OP_PAINT_GRID: {
        const VivaPaintGridArgs *grid = args;
        CHECK(grid->size == sizeof *grid && grid->line_count && grid->lines);
        CHECK(grid->font_size == 15 && grid->cell_width == 10 && grid->mono_face == 3);
        CHECK(grid->lines[0].x == 14 && grid->lines[0].run_count);
        CHECK(same_color(grid->lines[0].runs[0].color, 0x1f, 0x23, 0x28));
        painted++;
        break;
    }
    case VIVA_OP_PAINT_RECT: {
        const VivaPaintRectArgs *rect = args;
        CHECK(rect->size == sizeof *rect);
        grounds += same_color(rect->color, 0xff, 0xff, 0xff) && rect->width == 828;
        cursors += same_color(rect->color, 0x09, 0x69, 0xda);
        break;
    }
    case VIVA_OP_REQUEST_FRAME_IN: {
        const VivaRequestFrameArgs *frame = args;
        CHECK(frame->size == sizeof *frame && frame->delay_ns > 0);
        frames++;
        break;
    }
    case VIVA_OP_LAYOUT:
    case VIVA_OP_STYLE:
    case VIVA_OP_TOOLTIP:
        break;
    case VIVA_OP_PARAGRAPH:
        settings_drawn++;
        break;
    case VIVA_OP_SCROLL: {
        const VivaScrollArgs *sc = args;
        CHECK(sc->size == sizeof *sc && sc->children);
        return sc->children(ctx, sc->user);
    }
    case VIVA_OP_COLUMN:
    case VIVA_OP_ROW: {
        const VivaBoxArgs *b = args;
        CHECK(b->size == sizeof *b && b->children);
        return b->children(ctx, b->user);
    }
    case VIVA_OP_SELECT:
    case VIVA_OP_SWITCH: {
        const VivaChoiceArgs *ch = args;
        VivaChoiceState *st = out;
        CHECK(ch->size == sizeof *ch && st && st->size == sizeof *st);
        st->flags = 0;
        st->value = ch->value;
        break;
    }
    case VIVA_OP_TEXT_FIELD: {
        const VivaTextInputArgs *ta = args;
        VivaInputState *st = out;
        CHECK(ta->size == sizeof *ta && st && st->size == sizeof *st);
        st->flags = 0;
        st->value = (VivaStr){0};
        break;
    }
    case VIVA_OP_BUTTON_VARIANT: {
        const VivaButtonVariantArgs *bt = args;
        CHECK(bt->size == sizeof *bt && out);
        *(uint32_t *)out = bt->key == 45 ? 1u : 0u;
        break;
    }
    default:
        return VIVA_ERR_INVALID_ARG;
    }
    return VIVA_OK;
}

static int32_t wake(uint64_t id) {
    CHECK(ui_thread && id == 42);
    return LITHE_TERM_OK;
}
static int32_t emit(uint64_t id, const uint8_t *data, uint32_t len) {
    const char event[] = "{\"event\":\"ready\"}";
    CHECK(ui_thread && id == 42 && len == sizeof event - 1 && !memcmp(data, event, len));
    ready++;
    return LITHE_TERM_OK;
}
static int32_t pull(uint64_t id, uint8_t *data, uint32_t cap, uint32_t *n) {
    CHECK(ui_thread && id == 42 && cap >= 5 && ready);
    *n = 0;
    if (received++) return LITHE_TERM_LATER;
    memcpy(data, "motty", 5);
    *n = 5;
    return LITHE_TERM_OK;
}
static int32_t push(uint64_t id, const uint8_t *data, uint32_t len, uint32_t *n) {
    CHECK(ui_thread && id == 42 && ready && len == 2 && !memcmp(data, "hi", 2));
    *n = len;
    sent++;
    return LITHE_TERM_OK;
}
static int32_t resize_grid(uint64_t id, uint32_t cols, uint32_t rows, uint32_t w, uint32_t h) {
    CHECK(ui_thread && id == 42 && cols == 80 && rows == 24 && w == 800 && h == 528);
    resized++;
    return LITHE_TERM_OK;
}
static int32_t settings_update(uint64_t id, const uint8_t *patch, uint32_t len) {
    CHECK(ui_thread && id == 43 && patch && len > 0);
    CHECK(strstr((const char *)patch, "scrollback") != NULL);
    settings_updates++;
    return LITHE_TERM_OK;
}

int main(int argc, char **argv) {
    CHECK(argc == 2);
    ui_thread = 1;
#ifdef _WIN32
    HMODULE lib = LoadLibraryA(argv[1]);
    if (!lib) fprintf(stderr, "LoadLibrary: %lu\n", GetLastError());
#else
    void *lib = dlopen(argv[1], RTLD_NOW | RTLD_LOCAL);
    if (!lib) fprintf(stderr, "%s\n", dlerror());
#endif
    CHECK(lib);
    VivaPluginOpen open_plugin = (VivaPluginOpen)symbol("viva_plugin_open");
    Bind bind_terminal = (Bind)symbol("lithe_native_terminal_bind_v1");
    CHECK(open_plugin && bind_terminal && !symbol("lithe_native_bind_v2"));
    const VivaPlugin *plugin = NULL;
    void *p = NULL;
    CHECK(open_plugin(dispatch, VIVA_HOST_ABI(1, 1, 1, 0), 42, 7, &plugin, &p) == VIVA_ERR_INCOMPATIBLE);
    CHECK(!p && !plugin);
    CHECK(open_plugin(dispatch, VIVA_HOST_ABI(1, 1, 2, 0), 42, 7, &plugin, &p) == VIVA_OK);
    CHECK(p && plugin && plugin->size == sizeof *plugin && plugin->major == 1 &&
          plugin->minor == 1 && plugin->build_id == 2 && plugin->draw && plugin->stop && plugin->destroy);
    const uint8_t selection[] = "{\"provider\":\"dev.lithe.terminal.motty\",\"variant\":\"canvas\",\"session\":\"stream\",\"surface\":\"canvas\"}";
    const uint32_t features = LITHE_TERM_INTERACTIVE | LITHE_TERM_HIDDEN_START |
                              LITHE_TERM_CLEAR | LITHE_TERM_RETAINED_TEXT | LITHE_TERM_COPY;
    LitheTerminalStreamV1 stream = {sizeof stream, 1, pull, push, resize_grid};
    LitheTerminalHostV1 host = {.size=sizeof host, .abi=1, .binding=42, .selection=selection,
        .selection_len=sizeof selection - 1, .stream=&stream, .wake=wake, .emit=emit,
        .allowed=features, .required=features | LITHE_TERM_FIND};
    LitheTerminalPluginV1 term = {0};
    CHECK(bind_terminal(p, &host, sizeof term, &term) == LITHE_TERM_UNSUPPORTED);
    host.required = features;
    CHECK(bind_terminal(p, &host, sizeof term - 1, &term) == LITHE_TERM_INVALID);
    CHECK(bind_terminal(p, &host, sizeof term, &term) == LITHE_TERM_OK);
    CHECK(term.size == sizeof term && term.abi == 1 && term.features == (features | LITHE_TERM_STREAM));
    CHECK(term.start && term.viewport && term.pump && term.begin_close && term.extras);
    const LitheTerminalExtrasV1 *x = term.extras;
    CHECK(x->abi == 1 && x->size == sizeof *x && x->snapshot && x->prefill && x->clear && x->copy && !x->find);
    CHECK(x->prefill(p, (const uint8_t *)"saved", 5) == 0 && !sent);
    CHECK(term.start(p, (const uint8_t *)"{}", 2) == 0 && ready == 1);
    CHECK(term.pump(p, LITHE_TERM_READABLE, 100000) == 0 && received);
    const uint8_t look[] = "{\"colors\":{\"background\":\"#ffffff\",\"foreground\":\"#1f2328\",\"cursor\":\"#0969da\"},"
        "\"font\":{\"face\":3,\"size\":15,\"cellWidth\":10,\"cellHeight\":22},\"behavior\":{\"optionAsMeta\":true}}";
    CHECK(term.configure && term.configure(p, (const uint8_t *)"[", 1) == LITHE_TERM_INVALID);
    CHECK(term.configure(p, look, sizeof look - 1) == LITHE_TERM_OK && !resized);
    LitheTerminalCaretV1 caret = {0};
    CHECK(term.caret && term.caret(p, &caret) == LITHE_TERM_INVALID);
    caret = (LitheTerminalCaretV1){.size=sizeof caret, .abi=1};
    CHECK(term.caret(p, &caret) == LITHE_TERM_OK && caret.width == 10 && caret.height == 22);
    /* 80 x 24 cells of 10 x 22 inside the margins of 14 and 8. */
    LitheViewportV1 view = {sizeof view, 828, 544, 1, 1, 828, 544, 1, 1, 0, 0};
    CHECK(term.viewport(p, &view) == 0 && resized == 1);
    CHECK(plugin->draw(1, p) == VIVA_OK && draw.on_paint && insert);
    VivaPaintInfo info = {.size=sizeof info, .width=828, .height=544, .opacity=1, .now_ns=1234,
        .flags=VIVA_PAINT_FLAG_HAS_CLOCK};
    CHECK(draw.on_paint(1, 42, 7, &info, draw.user) == VIVA_OK && painted);
    CHECK(grounds && cursors && frames == 1);
    VivaTextEvent event = {.size=sizeof event, .kind=VIVA_TEXT_EVENT_INSERT, .text={"hi", 2, 0}};
    VivaTextState state = {.size=sizeof state};
    CHECK(insert(42, 7, &event, &state, text_user) == VIVA_OK && sent == 1);
    uint8_t data[512] = {0};
    uint32_t n = 0;
    CHECK(x->copy(p, data, sizeof data - 1, &n) == 0 && n == 0);
    CHECK(x->snapshot(p, data, sizeof data - 1, &n) == 0 && n < sizeof data);
    CHECK(strstr((char *)data, "saved") && strstr((char *)data, "motty"));
    CHECK(x->clear(p) == 0 && term.begin_close(p, 0) == 0);
    CHECK(plugin->stop(p) == VIVA_OK && plugin->destroy(p) == VIVA_OK);

    BindSettings bind_settings = (BindSettings)symbol("lithe_native_terminal_settings_bind_v1");
    CHECK(bind_settings);
    const VivaPlugin *sp = NULL;
    void *si = NULL;
    CHECK(open_plugin(dispatch, VIVA_HOST_ABI(1, 1, 2, 0), 43, 9, &sp, &si) == VIVA_OK);
    LitheTerminalSettingsHostV1 sh = {.size = sizeof sh, .abi = 1, .binding = 43, .update = settings_update};
    LitheTerminalSettingsPluginV1 splug = {0};
    CHECK(bind_settings(si, &sh, sizeof splug, &splug) == LITHE_TERM_OK);
    CHECK(splug.size == sizeof splug && splug.abi == 1 && splug.configure);
    const uint8_t cfg[] = "{\"title\":\"Terminal\",\"badge\":\"Motty\",\"shellsLoaded\":true,\"scrollback\":{\"value\":1000,\"min\":100,\"max\":5000,\"default\":10000,\"step\":500}}";
    CHECK(splug.configure(si, cfg, sizeof cfg - 1) == LITHE_TERM_OK);
    CHECK(sp->draw(1, si) == VIVA_OK && settings_drawn > 0 && settings_updates == 1);
    CHECK(sp->stop(si) == VIVA_OK && sp->destroy(si) == VIVA_OK);

    puts("PASS viva_plugin_open, lithe_native_terminal_bind_v1, lithe_native_terminal_settings_bind_v1");
    return 0;
}
