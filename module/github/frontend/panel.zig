const std = @import("std");
const model = @import("model.zig");
const tr = @import("i18n.zig");
const c = model.c;
const Str = model.Str;
const Instance = model.Instance;
const Status = c.VivaStatus;
const muted = c.VIVA_COLOR_MUTED_FOREGROUND;
const fg = c.VIVA_COLOR_FOREGROUND;
const ghost = c.VIVA_BUTTON_GHOST;
const primary = c.VIVA_BUTTON_PRIMARY;
const chunk_bytes = 4096;

fn str(value: Str) c.VivaStr {
    return .{ .data = value.ptr, .len = @intCast(value.len) };
}
fn snapshot(input: c.VivaInputState) Str {
    return if (input.value.len == 0) "" else input.value.data[0..input.value.len];
}
fn color(value: Str) u32 {
    for ([_]Str{ "failure", "timed_out", "action_required" }) |name| if (std.ascii.eqlIgnoreCase(value, name)) return c.VIVA_COLOR_DANGER;
    for ([_]Str{ "open", "success" }) |name| if (std.ascii.eqlIgnoreCase(value, name)) return c.VIVA_COLOR_SUCCESS;
    for ([_]Str{ "queued", "pending", "in_progress" }) |name| if (std.ascii.eqlIgnoreCase(value, name)) return c.VIVA_COLOR_WARNING;
    return if (std.ascii.eqlIgnoreCase(value, "unread")) c.VIVA_COLOR_INFO else muted;
}

// Keep layout failures visible to the Viva host. Don't issue more operations
// after the first rejected declaration in a scope.
const Ui = struct {
    s: *Instance,
    ctx: c.VivaCtx,
    l: *const tr.Labels,
    rc: Status = c.VIVA_OK,
    fn init(ctx: c.VivaCtx, raw: ?*anyopaque) Ui {
        const s = Instance.from(raw);
        return .{ .s = s, .ctx = ctx, .l = if (s.zh) &tr.zh else &tr.en };
    }
    fn layout(u: *Ui, args: c.VivaLayoutArgs) void {
        if (u.rc != c.VIVA_OK) return;
        var a = args;
        a.size = @sizeOf(c.VivaLayoutArgs);
        u.rc = c.viva_layout(u.s.call, u.ctx, &a);
    }
    fn flex(u: *Ui) void {
        u.layout(.{ .mask = c.VIVA_LAYOUT_BASIS | c.VIVA_LAYOUT_GROW | c.VIVA_LAYOUT_MIN_WIDTH, .grow = 1 });
    }
    fn text(u: *Ui, value: Str, size: f32, lines: i32, token: u32) void {
        if (u.rc != c.VIVA_OK) return;
        const content = str(value);
        u.rc = c.viva_paragraph(u.s.call, u.ctx, &.{ .size = @sizeOf(c.VivaParagraphArgs), .mask = c.VIVA_TEXT_MASK_ALL, .text = &content, .max_lines = lines, .font_size = size, .weight = if (size >= 15) 0.23 else 0, .color = .{ .token = token } });
    }
    fn tip(u: *Ui, value: Str) void {
        if (u.rc == c.VIVA_OK) u.rc = c.viva_tooltip(u.s.call, u.ctx, c.VIVA_TOOLTIP_SIDE_DEFAULT, value.ptr, @intCast(value.len));
    }
    fn button(u: *Ui, key: u32, label: Str, variant: u32) bool {
        if (u.rc != c.VIVA_OK) return false;
        var hit: u32 = 0;
        u.rc = c.viva_button_variant(u.s.call, u.ctx, key, variant, label.ptr, @intCast(label.len), &hit);
        return u.rc == c.VIVA_OK and hit != 0;
    }
    fn field(u: *Ui, key: u32, name: Str, hint: Str, value: ?Str) c.VivaInputState {
        var input: c.VivaInputState = .{ .size = @sizeOf(c.VivaInputState) };
        if (u.rc != c.VIVA_OK) return input;
        const label = str(name);
        const placeholder = str(hint);
        const initial = str(value orelse "");
        u.rc = c.viva_text_field(u.s.call, u.ctx, &.{ .size = @sizeOf(c.VivaTextInputArgs), .owner = u.s.model.owner, .generation = u.s.generation, .key = key, .label = &label, .placeholder = &placeholder, .value = if (value != null) &initial else null }, &input);
        return input;
    }
    fn row(u: *Ui, key: u32, children: c.VivaChildren) void {
        u.layout(.{ .mask = c.VIVA_LAYOUT_ITEMS, .items = c.VIVA_ALIGN_CENTER });
        if (u.rc == c.VIVA_OK) u.rc = c.viva_row(u.s.call, u.ctx, key, 0, 6, children, u.s);
    }
    fn flow(u: *Ui, key: u32, children: c.VivaChildren) void {
        if (u.rc == c.VIVA_OK) u.rc = c.viva_flow(u.s.call, u.ctx, key, 0, 4, children, u.s);
    }
    fn redraw(u: *Ui) void {
        if (u.rc == c.VIVA_OK) u.rc = c.viva_request_redraw(u.s.call, u.s.model.owner, u.s.generation);
    }
    fn divider(u: *Ui) void {
        if (u.rc == c.VIVA_OK) u.rc = c.viva_divider(u.s.call, u.ctx);
    }
    fn resetFilter(u: *Ui) void {
        u.s.clear_filter = true;
        u.s.model.search("");
    }
    fn resetDetail(u: *Ui) void {
        u.s.copy = .idle;
        u.s.body_start = 0;
    }
    fn metadata(u: *Ui, n: u64, state: Str, author: Str) void {
        var buf: [640]u8 = undefined;
        const author_prefix: Str = if (author.len == 0) "" else "  ·  ";
        const info = std.fmt.bufPrint(&buf, "#{d}  ·  {s}{s}{s}", .{ n, tr.state(state, u.s.zh), author_prefix, author }) catch unreachable;
        u.text(info, 12, 1, color(state));
    }
};

fn repository(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    const m = &u.s.model;
    u.flex();
    u.tip(u.l.help);
    const input = u.field(2, u.l.repo, u.l.hint, null);
    const apply = u.button(3, u.l.apply, c.VIVA_BUTTON_SECONDARY);
    const pending = m.pending != null;
    const cancel = pending and u.button(5, u.l.cancel, c.VIVA_BUTTON_SECONDARY);
    const refresh = !pending and u.button(4, u.l.refresh, ghost);
    if (u.rc != c.VIVA_OK) return u.rc;
    if (cancel) {
        m.cancelPending();
        u.redraw();
    } else if (apply or input.flags & c.VIVA_INPUT_SUBMITTED != 0) {
        u.resetFilter();
        m.load(snapshot(input), m.kind, 1, 0);
        u.redraw();
    } else if (refresh) {
        u.resetDetail();
        if (m.selected) |index| m.open(index) else if (m.phase == .invalid) m.load(snapshot(input), m.kind, 1, 0) else m.load(m.repo(), m.kind, m.page, m.checks_for);
        u.redraw();
    }
    return u.rc;
}
fn tabs(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    const m = &u.s.model;
    for (u.l.tabs, 0..) |name, i| {
        const kind: model.Kind = @fromBackingInt(@intCast(i));
        const active = kind == m.kind and m.checks_for == 0;
        if (u.button(@intCast(i + 10), name, if (active) primary else ghost) and (!active or m.selected != null or m.phase != .ready)) {
            u.resetFilter();
            m.load(m.repo(), kind, 1, 0);
            u.redraw();
        }
    }
    return u.rc;
}
fn pager(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    const m = &u.s.model;
    const has_next = if (m.list) |list| list.value.hasNext and m.page < (if (m.kind == .issues) @as(u32, 50) else 10000) else false;
    var buf: [80]u8 = undefined;
    const page = std.fmt.bufPrint(&buf, "{s} {d}  ·  {d}", .{ u.l.page, m.page, m.count }) catch unreachable;
    const prev = m.page > 1 and u.button(1, u.l.previous, ghost);
    u.flex();
    u.text(page, 12, 1, muted);
    const next = has_next and u.button(2, u.l.next, ghost);
    if (prev or next) {
        m.load(m.repo(), m.kind, if (prev) m.page - 1 else m.page + 1, m.checks_for);
        u.redraw();
    }
    return u.rc;
}
fn listRow(ctx: c.VivaCtx, raw: ?*anyopaque, row: u32, _: u32) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    const m = &u.s.model;
    if (row >= m.count) return c.VIVA_ERR_INVALID_ARG;
    // Viva list rows are horizontal. Give each item a clipped column so
    // even long titles cannot push state and author out of the viewport.
    var data = RowData{ .instance = u.s, .index = m.matches[row] };
    u.layout(.{ .mask = c.VIVA_LAYOUT_MIN_WIDTH | c.VIVA_LAYOUT_CLIP, .clip = 1 });
    if (u.rc != c.VIVA_OK) return u.rc;
    return c.viva_column(u.s.call, ctx, 2, 1, 2, rowContent, &data);
}
const RowData = struct { instance: *Instance, index: usize };
fn rowContent(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    const data: *const RowData = @ptrCast(@alignCast(raw.?));
    var u = Ui.init(ctx, data.instance);
    const m = &u.s.model;
    const index = data.index;
    const item = m.list.?.value.items[index];
    u.layout(.{ .mask = c.VIVA_LAYOUT_SELF | c.VIVA_LAYOUT_CLIP, .self = c.VIVA_ALIGN_START, .clip = 1 });
    u.tip(item.title);
    // Bound the button label; the full title is available on hover and in detail.
    var buf: [128]u8 = undefined;
    const label = shortTitle(item.title, &buf);
    if (u.button(1, label, ghost)) {
        u.resetDetail();
        m.open(index);
        u.redraw();
    }
    u.metadata(item.number, item.state, item.author);
    u.divider();
    return u.rc;
}
fn shortTitle(title: Str, buf: *[128]u8) Str {
    if (title.len <= 120) return title;
    var end: usize = 120;
    while (title[end] & 0xc0 == 0x80) end -= 1;
    return std.fmt.bufPrint(buf, "{s}…", .{title[0..end]}) catch unreachable;
}
fn showList(u: *Ui) void {
    const m = &u.s.model;
    const input = u.field(7, u.l.filter, u.l.filter, if (u.s.clear_filter) "" else null);
    u.s.clear_filter = false;
    if (input.flags & c.VIVA_INPUT_CHANGED != 0) m.search(snapshot(input));
    if (m.count == 0) {
        const empty = if (m.filter_too_long) u.l.too_long else if (m.list.?.value.items.len == 0) u.l.empty[@backingInt(m.kind)] else u.l.no_match;
        u.text(empty, 14, 0, muted);
    } else if (u.rc == c.VIVA_OK) {
        u.rc = c.viva_list(u.s.call, u.ctx, &.{ .size = @sizeOf(c.VivaListArgs), .key = m.list_key, .row_count = @intCast(m.count), .grow = 1, .row_height = 62, .row_callback = listRow, .user = u.s });
    }
    u.row(8, pager);
}
fn actions(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    const m = &u.s.model;
    if (u.button(1, u.l.back, ghost)) {
        m.back();
        u.redraw();
        return u.rc;
    }
    const item = m.list.?.value.items[m.selected.?];
    if (m.kind == .pulls and u.button(2, u.l.checks, c.VIVA_BUTTON_SECONDARY)) {
        u.resetFilter();
        m.load(m.resolved(), .checks, 1, item.number);
        u.redraw();
        return u.rc;
    }
    const url = if (m.detail) |d| d.value.url else item.url;
    const caption = switch (u.s.copy) {
        .idle => u.l.copy,
        .copied => u.l.copied,
        .failed => u.l.copy_failed,
    };
    if (url.len != 0) {
        u.tip(url);
        if (u.button(3, caption, ghost)) {
            const link = str(url);
            const status = c.viva_clipboard_set(u.s.call, ctx, &.{ .size = @sizeOf(c.VivaClipboardArgs), .text = &link });
            u.s.copy = if (status == c.VIVA_OK) .copied else .failed;
            u.redraw();
        }
    }
    return u.rc;
}
// Render bounded slices without discarding any part of a long UTF-8 body.
fn boundary(text: Str, offset: usize) usize {
    var i = @min(offset, text.len);
    while (i < text.len and text[i] & 0xc0 == 0x80) i -= 1;
    return i;
}
fn detailBody(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    const m = &u.s.model;
    const d = m.detail.?.value;
    u.text(d.title, 16, 0, fg);
    u.metadata(m.list.?.value.items[m.selected.?].number, d.state, d.author);
    u.divider();
    const start = boundary(d.body, u.s.body_start);
    const end = boundary(d.body, u.s.body_start + chunk_bytes);
    u.text(if (d.body.len == 0) u.l.no_body else d.body[start..end], 14, 0, fg);
    return u.rc;
}
fn parts(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    const len = u.s.model.detail.?.value.body.len;
    const start = u.s.body_start;
    var buf: [64]u8 = undefined;
    const part = std.fmt.bufPrint(&buf, "{s} {d}/{d}", .{ u.l.part, start / chunk_bytes + 1, (len + chunk_bytes - 1) / chunk_bytes }) catch unreachable;
    const prev = start > 0 and u.button(1, u.l.previous, ghost);
    u.flex();
    u.text(part, 12, 1, muted);
    const next = start + chunk_bytes < len and u.button(2, u.l.next, ghost);
    if (prev or next) {
        u.s.body_start = if (prev) start - chunk_bytes else start + chunk_bytes;
        u.redraw();
    }
    return u.rc;
}
fn body(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    const m = &u.s.model;
    u.row(2, repository);
    u.flow(3, tabs);
    var buf: [256]u8 = undefined;
    const repo = m.resolved();
    const title = if (m.checks_for != 0) std.fmt.bufPrint(&buf, "{s}  ·  PR #{d}", .{ repo, m.checks_for }) catch unreachable else if (m.repo_len == 0 and repo.len != 0) std.fmt.bufPrint(&buf, "{s} ({s})", .{ u.l.automatic, repo }) catch unreachable else repo;
    if (title.len != 0) u.text(title, 13, 1, muted);
    u.divider();
    if (m.selected != null) u.flow(4, actions);
    switch (m.phase) {
        .idle, .loading => u.text(u.l.loading, 14, 1, muted),
        .cancelled => u.text(u.l.cancelled, 14, 0, muted),
        .failed => u.text(u.l.failed, 14, 0, c.VIVA_COLOR_DANGER),
        .busy => u.text(u.l.busy, 14, 0, c.VIVA_COLOR_WARNING),
        .invalid => u.text(u.l.invalid, 14, 0, c.VIVA_COLOR_DANGER),
        .malformed => u.text(u.l.malformed, 14, 0, c.VIVA_COLOR_DANGER),
        .ready => if (m.detail) |d| {
            if (u.rc == c.VIVA_OK) u.rc = c.viva_scroll(u.s.call, ctx, &.{ .size = @sizeOf(c.VivaScrollArgs), .key = @truncate(500 +% m.seq +% u.s.body_start), .flags = c.VIVA_SCROLL_FLAG_SCROLLBARS, .direction = c.VIVA_SCROLL_DIRECTION_VERTICAL, .grow = 1, .gap = 8, .children = detailBody, .user = u.s }, null);
            if (d.value.body.len > chunk_bytes) u.row(9, parts);
        } else showList(&u),
    }
    return u.rc;
}
fn draw(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    const m = &u.s.model;
    if (m.stopped or m.invoke == null) return c.VIVA_ERR_NOT_ACTIVE;
    if (m.phase == .idle) m.load("", .pulls, 1, 0);
    u.layout(.{ .mask = c.VIVA_LAYOUT_PAD_TOP | c.VIVA_LAYOUT_PAD_LEFT | c.VIVA_LAYOUT_PAD_RIGHT | c.VIVA_LAYOUT_PAD_BOTTOM | c.VIVA_LAYOUT_CLIP, .pad_top = 8, .pad_left = 10, .pad_right = 10, .pad_bottom = 8, .clip = 1 });
    if (u.rc != c.VIVA_OK) return u.rc;
    return c.viva_column(u.s.call, ctx, 1, 1, 8, body, raw);
}
fn stop(raw: ?*anyopaque) callconv(.c) Status {
    Instance.from(raw).model.stop();
    return c.VIVA_OK;
}
fn destroy(raw: ?*anyopaque) callconv(.c) Status {
    const s = Instance.from(raw);
    s.model.stop();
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
export fn lithe_native_bind_v2(raw: ?*anyopaque, owner: u64, surface: [*c]const u8, locale: [*c]const u8, invoke: c.LitheNativeInvoke, cancel: c.LitheNativeCancel, max_pending: u32) callconv(.c) i32 {
    if (raw == null or surface == null or locale == null or invoke == null or cancel == null or max_pending == 0 or max_pending > 256) return c.LITHE_NATIVE_INVALID;
    const s = Instance.from(raw);
    if (s.model.owner != owner or s.model.stopped or s.model.invoke != null or !std.mem.eql(u8, std.mem.span(surface), "toolWindow:dev.lithe.github.window")) return c.LITHE_NATIVE_INVALID;
    s.zh = std.ascii.startsWithIgnoreCase(std.mem.span(locale), "zh");
    s.model.invoke = invoke;
    s.model.cancel = cancel;
    return c.LITHE_NATIVE_OK;
}
comptime {
    const entry: c.VivaPluginOpen = &viva_plugin_open;
    const bind: @TypeOf(&c.lithe_native_bind_v2) = &lithe_native_bind_v2;
    _ = entry;
    _ = bind;
}
