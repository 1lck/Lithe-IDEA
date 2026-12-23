//go:build cgo && !terminal_purego && !purego

#include "_cgo_export.h"

/* cgo exports cannot express const. Keep the plugin-facing signatures exact;
 * Emit and Write only borrow these bytes for reading. */
static int32_t terminal_emit(uint64_t binding, const uint8_t *event, uint32_t len) {
    return goLitheTerminalEmit(binding, (uint8_t *)event, len);
}

static int32_t terminal_write(uint64_t binding, const uint8_t *src, uint32_t len, uint32_t *n) {
    return goLitheTerminalWrite(binding, (uint8_t *)src, len, n);
}

TerminalBindResult lithe_go_terminal_bind(uintptr_t fn, uintptr_t instance, uint64_t binding,
    const uint8_t *selection, uint32_t len, int stream, uint32_t allowed, uint32_t required) {
    const LitheTerminalStreamV1 io = {
        .size = sizeof io, .abi = LITHE_TERM_ABI,
        .read = goLitheTerminalRead, .write = terminal_write, .resize = goLitheTerminalResize,
    };
    const LitheTerminalHostV1 host = {
        .size = sizeof host, .abi = LITHE_TERM_ABI, .binding = binding,
        .selection = selection, .selection_len = len, .stream = stream ? &io : NULL,
        .wake = goLitheTerminalWake, .emit = terminal_emit,
        .allowed = allowed, .required = required,
    };
    TerminalBindResult result = {0};
    __typeof__(&lithe_native_terminal_bind_v1) bind = (__typeof__(bind))fn;
    result.status = bind((void *)instance, &host, sizeof result.plugin, &result.plugin);
    return result;
}

/* Derive each call signature from the ABI rather than calling through a
 * generic word-sized trampoline. Start/prefill, find/clear and copy/snapshot
 * respectively have identical signatures. */
#define TERMINAL_FN(table, member) ((__typeof__(((table *)0)->member))fn)

int32_t lithe_go_terminal_input(uintptr_t fn, uintptr_t instance, const uint8_t *data, uint32_t len) {
    return TERMINAL_FN(LitheTerminalPluginV1, start)((void *)instance, data, len);
}

int32_t lithe_go_terminal_viewport(uintptr_t fn, uintptr_t instance, LitheViewportV1 view) {
    return TERMINAL_FN(LitheTerminalPluginV1, viewport)((void *)instance, &view);
}

int32_t lithe_go_terminal_pump(uintptr_t fn, uintptr_t instance, uint32_t events, uint32_t budget_us) {
    return TERMINAL_FN(LitheTerminalPluginV1, pump)((void *)instance, events, budget_us);
}

int32_t lithe_go_terminal_caret(uintptr_t fn, uintptr_t instance, LitheTerminalCaretV1 *out) {
    return TERMINAL_FN(LitheTerminalPluginV1, caret)((void *)instance, out);
}

int32_t lithe_go_terminal_begin_close(uintptr_t fn, uintptr_t instance, uint32_t reason) {
    return TERMINAL_FN(LitheTerminalPluginV1, begin_close)((void *)instance, reason);
}

int32_t lithe_go_terminal_action(uintptr_t fn, uintptr_t instance) {
    return TERMINAL_FN(LitheTerminalExtrasV1, find)((void *)instance);
}

TerminalOutputResult lithe_go_terminal_output(uintptr_t fn, uintptr_t instance, uint8_t *dst, uint32_t capacity) {
    TerminalOutputResult result = {0};
    result.status = TERMINAL_FN(LitheTerminalExtrasV1, copy)((void *)instance, dst, capacity, &result.count);
    return result;
}

static int32_t terminal_settings_update(uint64_t binding, const uint8_t *patch, uint32_t len) {
    return goLitheTerminalSettingsUpdate(binding, (uint8_t *)patch, len);
}

TerminalSettingsBindResult lithe_go_terminal_settings_bind(uintptr_t fn, uintptr_t instance, uint64_t binding) {
    const LitheTerminalSettingsHostV1 host = {
        .size = sizeof host, .abi = LITHE_TERM_ABI, .binding = binding,
        .update = terminal_settings_update,
    };
    TerminalSettingsBindResult result = {0};
    __typeof__(&lithe_native_terminal_settings_bind_v1) bind = (__typeof__(bind))fn;
    result.status = bind((void *)instance, &host, sizeof result.plugin, &result.plugin);
    return result;
}

int32_t lithe_go_terminal_settings_configure(uintptr_t fn, uintptr_t instance, const uint8_t *data, uint32_t len) {
    return TERMINAL_FN(LitheTerminalSettingsPluginV1, configure)((void *)instance, data, len);
}
