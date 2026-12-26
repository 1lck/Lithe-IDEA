//go:build cgo

/* The settings page of a terminal's library: a page and what it configures. */
#include "process_page.h"
#include "terminal_process_local.h"
#include "lithe_native_terminal.h"

static LitheTerminalSettingsPluginV1 settings;
static void *instance;

static void handle(const ProcHeader *h, const uint8_t *p) {
    if (h->type == PROC_SEEN) return proc_page_seen(h, p);
    uint32_t number, n = h->size;
    if (h->type != PROC_CONFIGURE || n < sizeof number) proc_exit(64);
    memcpy(&number, p, sizeof number);
    proc_page_settle();
    int32_t rc = settings.configure(instance, p + sizeof number, n - sizeof number);
    proc_page_again(number);
    proc_reply(h->id, rc, NULL, 0, NULL, 0);
}

static int32_t host_update(uint64_t binding, const uint8_t *patch, uint32_t len) {
    if (binding != OWNER || !instance) return LITHE_TERM_GONE;
    if (!patch || !len || len > LITHE_TERM_MAX_TEXT) return LITHE_TERM_INVALID;
    while (len && strchr(" \t\r\n", patch[len - 1])) len--;
    while (len && strchr(" \t\r\n", *patch)) patch++, len--;
    if (len < 2 || patch[0] != '{' || patch[len - 1] != '}') return LITHE_TERM_INVALID; /* the desktop checks the rest */
    proc_message(PROC_EVENT, 0, patch, len, NULL, 0);
    return LITHE_TERM_OK;
}

static int32_t open_settings(void *library, void *entry, void *plugin, const uint8_t *p, uint32_t n, uint64_t *features) {
    const LitheTerminalSettingsHostV1 host = {sizeof host, LITHE_TERM_ABI, OWNER, host_update};
    int32_t (*bind)(void *, const LitheTerminalSettingsHostV1 *, uint32_t, LitheTerminalSettingsPluginV1 *) = entry;
    LitheTerminalSettingsPluginV1 table = {0};
    if (bind(plugin, &host, sizeof table, &table) != LITHE_TERM_OK) return PROC_REFUSED;
    if (table.size != sizeof table || table.abi != LITHE_TERM_ABI || !table.configure) return PROC_BAD_TABLE;
    settings = table;
    instance = plugin;
    return 0;
}

const ProcSurface proc_terminal_settings = {"lithe_native_terminal_settings_bind_v1", open_settings, proc_page_call, handle, proc_page_turn, NULL};
