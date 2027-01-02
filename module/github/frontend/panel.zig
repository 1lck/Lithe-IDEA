//! The plugin: one surface is the list in the tool window, the page in the
//! editor, or the tab of a single pull request or issue.
const std = @import("std");
const model = @import("model.zig");
const ui = @import("ui.zig");
const sidebar = @import("sidebar.zig");
const page = @import("page.zig");
const dialogs = @import("dialogs.zig");
const c = ui.c;
const Ui = ui.Ui;
const Instance = ui.Instance;
const Status = ui.Status;
const checks_interval = 20 * std.time.ns_per_s;

// Checks on the screen are asked for again while some of them still run.
fn watching(s: *const Instance) bool {
    const m = &s.model;
    return m.editor_number != 0 and m.kind == .pulls and m.pr.tab == .checks and m.pr.running();
}
// What only a paint scope can tell: the theme, the time and the size of texts.
fn observe(ctx: c.VivaCtx, owner: u64, generation: u64, info: [*c]const c.VivaPaintInfo, raw: ?*anyopaque) callconv(.c) Status {
    const s = Instance.from(raw);
    var changed = ui.observe(s, ctx);
    var theme = c.VivaThemeInfo{ .size = @sizeOf(c.VivaThemeInfo) };
    const was_dark = s.dark;
    if (c.viva_theme(s.call, ctx, &.{ .size = @sizeOf(c.VivaThemeArgs) }, &theme) == c.VIVA_OK) {
        s.dark = theme.flags & c.VIVA_THEME_DARK != 0;
        s.hover = ui.rgba(theme.muted.r, theme.muted.g, theme.muted.b, if (s.dark) theme.muted.a / 2 else theme.muted.a);
    }
    if (was_dark != s.dark) changed = true;
    if (info.*.width > 0 and info.*.width != s.width) {
        s.width = info.*.width;
        changed = true;
    }
    const on = s.shown orelse s;
    if (watching(on) and info.*.flags & c.VIVA_PAINT_FLAG_HAS_CLOCK != 0 and info.*.width > 0 and info.*.height > 0 and !s.model.stopped) {
        const now = info.*.now_ns;
        if (on.next_checks == 0) on.next_checks = now +| checks_interval;
        if (now >= on.next_checks) {
            on.checks_due = true;
            on.next_checks = now +| checks_interval;
            changed = true;
        }
        const rc = c.viva_request_frame_in(s.call, ctx, &.{ .size = @sizeOf(c.VivaRequestFrameArgs), .delay_ns = on.next_checks - now });
        if (rc != c.VIVA_OK) return rc;
    } else on.next_checks = 0;
    return if (changed) c.viva_request_redraw(s.call, owner, generation) else c.VIVA_OK;
}
fn prepare(s: *Instance) void {
    const m = &s.model;
    defer s.checks_due = false;
    if (m.account_reset) {
        m.account_reset = false;
        model.retireAll(s);
        s.form = .{};
        s.pressed = null;
        s.next_checks = 0;
        s.review_edit_len = 0;
        s.clear_compose = true;
        s.clear_filter = true;
        for ([_]*bool{ &s.restore_draft, &s.compare_open, &s.create_open, &s.account_open, &s.color_open, &s.review_settings_open, &s.draft_preview, &s.repo_open, &s.logout_confirm, &s.write_open, &s.close_open, &s.menu_open, &s.checkout_open, &s.sort_open, &s.preset_open }) |flag| flag.* = false;
    }
    if (!m.account_known and !m.account_error and m.account_pending == null) return m.account(.status);
    if (s.checks_due and m.account_pending == null and m.acting == null and watching(s)) m.pr.loadChecks(m);
}
// The page decides what its children know about the account.
fn preparePage(u: *Ui) void {
    const s = u.s;
    const m = &s.model;
    if (m.login_len == 0) return;
    if (m.target) |target| {
        m.target = null;
        model.show(s, &target);
    }
    var cursor = s.children;
    while (cursor) |child| : (cursor = child.next) if (child != s.shown) dialogs.showToast(u, &child.model);
    const child = s.shown orelse return;
    child.dark = s.dark;
    child.model.sync_failed = m.sync_failed or m.account_pending != null;
    model.sync(child);
    prepare(child);
}
fn view(u: *Ui, _: void) void {
    const s = u.s;
    const m = &s.model;
    if (m.created) {
        m.created = false;
        s.create_open = false;
    }
    if (m.sent) {
        m.sent = false;
        s.clear_compose = true;
        s.form.set(.body, "");
        s.write_open = false;
    }
    dialogs.showToast(u, m);
    if (m.editor_number == 0 and !m.page_mode) return sidebar.draw(u);
    dialogs.common(u);
    if (!dialogs.signedIn(u)) return;
    if (!m.page_mode) return page.draw(u);
    const child = s.shown orelse {
        u.pad(16, 16);
        return u.call(.column, 1, 0, struct {
            fn run(inner: *Ui, _: void) void {
                inner.text(inner.l.page_empty, 13.5, 0, ui.muted);
            }
        }.run, {});
    };
    u.flex();
    if (u.rc == c.VIVA_OK) u.rc = c.viva_column(s.call, u.ctx, @truncate(100 + child.tag), 0, 0, childView, child);
}
fn childView(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    view(&u, {});
    return u.rc;
}
fn draw(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    const s = u.s;
    const m = &s.model;
    if (m.stopped or m.invoke == null) return c.VIVA_ERR_NOT_ACTIVE;
    // A call without arguments does nothing. The desktop says first that text is
    // measured while painting; the process of its own that there are no arguments.
    // Any other answer counts as the latter, which works everywhere.
    s.apart = s.call.?(ctx, c.VIVA_OP_TEXT_WIDTH, null, null) != c.VIVA_ERR_WRONG_PHASE;
    // Nothing of the previous frame is painted again from here on.
    s.unmeasured = .empty;
    _ = s.frame.reset(.retain_capacity);
    model.release(s);
    model.sync(s);
    prepare(s);
    if (m.page_mode) preparePage(&u);
    u.rc = c.viva_draw(s.call, ctx, &.{ .size = @sizeOf(c.VivaDrawArgs), .on_paint = observe, .user = s, .owner = m.owner, .generation = s.generation });
    u.layout(.{ .mask = c.VIVA_LAYOUT_CLIP | c.VIVA_LAYOUT_GROW | c.VIVA_LAYOUT_MIN_HEIGHT, .clip = 1, .grow = 1 });
    u.call(.column, 1, 0, view, {});
    return u.rc;
}
fn stop(raw: ?*anyopaque) callconv(.c) Status {
    model.stopAll(Instance.from(raw));
    model.detach(Instance.from(raw));
    Instance.from(raw).model.stop();
    return c.VIVA_OK;
}
fn destroy(raw: ?*anyopaque) callconv(.c) Status {
    const s = Instance.from(raw);
    model.stopAll(s);
    model.release(s);
    model.detach(s);
    s.model.stop();
    s.frame.deinit();
    s.widths.deinit(model.alloc);
    model.alloc.destroy(s);
    return c.VIVA_OK;
}
const plugin = c.VivaPlugin{ .major = c.VIVA_ABI_MAJOR, .minor = c.VIVA_ABI_MINOR, .size = @sizeOf(c.VivaPlugin), .build_id = c.VIVA_BUILD_ID, .features = c.VIVA_FEATURE_REDRAW, .draw = draw, .stop = stop, .destroy = destroy };
export fn viva_plugin_open(call: c.VivaCall, abi: u64, owner: u64, generation: u64, table: [*c][*c]const c.VivaPlugin, instance: [*c]?*anyopaque) callconv(.c) Status {
    if (table == null or instance == null or call == null) return c.VIVA_ERR_INVALID_ARG;
    table.* = null;
    instance.* = null;
    const expected = @as(u64, c.VIVA_ABI_MAJOR) | (@as(u64, c.VIVA_ABI_MINOR) << 16) | (@as(u64, c.VIVA_BUILD_ID) << 32);
    if ((abi & 0xffffffffffff) != expected or (abi >> 48) & c.VIVA_FEATURE_REDRAW == 0) return c.VIVA_ERR_INCOMPATIBLE;
    const s = model.alloc.create(Instance) catch return c.VIVA_ERR_LIMIT;
    s.* = .{ .call = call, .model = .{ .owner = owner }, .generation = generation };
    table.* = &plugin;
    instance.* = s;
    return c.VIVA_OK;
}
// The host delivers on this view's UI thread, immediately before drawing.
export fn lithe_native_notify(raw: ?*anyopaque, topic: [*c]const u8, len: u32, _: [*c]const u8, _: u32) callconv(.c) void {
    if (raw == null or topic == null or len == 0 or len > 128) return;
    model.invalidate(Instance.from(raw), topic[0..len]);
}
export fn lithe_native_editor_title(raw: ?*anyopaque, title: [*c]const u8) callconv(.c) i32 {
    if (raw == null or title == null) return c.LITHE_NATIVE_INVALID;
    const m = &Instance.from(raw).model;
    if (m.invoke == null or m.phase != .idle or !m.bindEditor(std.mem.span(title))) return c.LITHE_NATIVE_INVALID;
    return c.LITHE_NATIVE_OK;
}
export fn lithe_native_bind_v2(raw: ?*anyopaque, owner: u64, surface: [*c]const u8, locale: [*c]const u8, invoke: c.LitheNativeInvoke, cancel: c.LitheNativeCancel, max_pending: u32) callconv(.c) i32 {
    if (raw == null or surface == null or locale == null or invoke == null or cancel == null or max_pending == 0 or max_pending > 256) return c.LITHE_NATIVE_INVALID;
    const s = Instance.from(raw);
    if (s.model.owner != owner or s.model.stopped or s.model.invoke != null or !std.mem.eql(u8, std.mem.span(surface), "toolWindow:dev.lithe.github.window")) return c.LITHE_NATIVE_INVALID;
    s.zh = std.ascii.startsWithIgnoreCase(std.mem.span(locale), "zh");
    s.model.invoke = invoke;
    s.model.cancel = cancel;
    model.attach(s);
    return c.LITHE_NATIVE_OK;
}
comptime {
    const entry: c.VivaPluginOpen = &viva_plugin_open;
    const bind: @TypeOf(&c.lithe_native_bind_v2) = &lithe_native_bind_v2;
    _ = entry;
    _ = bind;
}
