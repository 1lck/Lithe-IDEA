const std = @import("std");
const c = @import("c");
const alloc = std.heap.c_allocator;
const Status = c.VivaStatus;
const Str = []const u8;
const Row = struct {
    name: Str,
    version: Str,
    kind: Str,
    source: Str,
    ecosystem: Str,
    provider: Str,
    locked: Str = "",
    lookup: Str = "",
    reason: Str = "",

    fn available(r: Row) bool {
        if (r.provider.len == 0 or r.reason.len != 0 or r.lookup.len != 64) return false;
        for (r.lookup) |ch| if (!std.ascii.isDigit(ch) and (ch < 'a' or ch > 'f')) return false;
        return true;
    }
};
const Release = struct {
    version: Str = "",
    title: Str = "",
    summary: Str = "",
    recommendation: Str = "",
    url: Str = "",

    fn sourced(r: Release, check: Check) bool {
        if (r.version.len == 0 or (!eq(r.version, check.latest) and !eq(r.version, check.suggested))) return false;
        if (!std.ascii.startsWithIgnoreCase(r.url, "https://")) return false;
        for (r.url) |ch| if (ch <= ' ' or ch == 127 or ch == '\\') return false;
        const uri = std.Uri.parse(r.url) catch return false;
        const host = uri.host orelse return false;
        return host.percent_encoded.len != 0 and uri.user == null and uri.password == null;
    }
};
const Check = struct {
    advice: Str = "",
    release: ?Release = null,
    candidates: []const struct { version: Str, kind: enum { latest, sameMinor }, url: Str } = &.{},
    compatibility: ?struct { version: Str, minimumRuntime: Str, url: Str } = null,
    changes: []const struct { version: Str, kind: enum { breaking, fix, feature, security }, summary: Str, url: Str } = &.{},
    advisories: []const struct { version: Str, title: Str, url: Str } = &.{},
    latest: Str,
    suggested: Str,
    status: enum { current, patch, minor, major, changeRange, withinRange, review, ahead, unknown, offline, notFound, stale, unsupported, unavailable, failed, denied },
    strategy: enum { none, lock, manifest, review, parent },

    fn summary(v: Check, p: *Panel) Str {
        return switch (v.status) {
            .current => p.tr("Up to date", "已是最新版本"),
            .patch => p.tr("Patch update", "补丁更新"),
            .minor => p.tr("Minor update", "小版本更新"),
            .major => p.tr("Major update", "大版本更新"),
            .changeRange => p.tr("Outside declared range", "超出声明范围"),
            .withinRange => p.tr("Within declared range", "在声明范围内"),
            .review => p.tr("Review required", "需要人工复核"),
            .ahead => p.tr("Local version ahead", "本地版本领先"),
            .unknown => p.tr("Unknown version", "版本未知"),
            .offline => p.tr("Network unavailable", "网络不可用"),
            .notFound => p.tr("Package not found", "未找到此包"),
            .stale => p.tr("Manifest changed. Refresh the list.", "清单已变，请刷新列表"),
            .unsupported, .unavailable => p.tr("Check unavailable", "暂不支持查询"),
            .failed => p.tr("Check failed", "查询失败"),
            .denied => p.tr("Permission denied", "权限不足"),
        };
    }
};
const Result = struct {
    parsed: ?std.json.Parsed(Check) = null,
    failed: bool = false,
    fn clear(r: *Result) void {
        if (r.parsed) |v| v.deinit();
        r.* = .{};
    }
};
const Page = struct { rows: []const Row, issue: Str, warnings: []const Str, limited: bool };
const muted = c.VIVA_COLOR_MUTED_FOREGROUND;
const danger = c.VIVA_COLOR_DANGER;
fn str(v: Str) c.VivaStr {
    return .{ .data = v.ptr, .len = @intCast(v.len) };
}
fn eq(a: Str, b: Str) bool {
    return std.mem.eql(u8, a, b);
}

// Draw and completion run on the host UI thread. No global state or workers.
const Tab = enum { overview, history, security };
const Panel = struct {
    tab: Tab = .overview,
    reset_scroll: bool = true,
    sources: bool = false,
    short: bool = false,
    call: c.VivaCall,
    owner: u64,
    generation: u64,
    collapsed: bool = false,
    narrow: bool = false,
    inspecting: bool = false,
    search: enum { hidden, opening, visible, refocus, closing } = .hidden,
    selected: ?usize = null,
    targets: [256]Target = undefined,
    entries: [512]Entry = undefined,
    count: usize = 0,
    matches: usize = 0,
    list_key: u32 = 100,
    zh: bool = false,
    invoke: c.LitheNativeInvoke = null,
    cancel: c.LitheNativeCancel = null,
    seq: u64 = 0,
    pending: u64 = 0,
    confirming: bool = false,
    checking: ?struct { id: u64, index: usize } = null,
    results: [256]Result = @splat(.{}),
    stopped: bool = false,
    page: ?std.json.Parsed(Page) = null,

    fn from(raw: ?*anyopaque) *Panel {
        return @ptrCast(@alignCast(raw.?));
    }
    fn tr(p: *Panel, en: Str, zh: Str) Str {
        return if (p.zh) zh else en;
    }
    fn kind(p: *Panel, v: Str) Str {
        if (!p.zh) return v;
        const names = [_]Str{ "direct", "indirect", "dev", "peer", "optional" };
        const labels = [_]Str{ "直接", "间接", "开发", "同级", "可选" };
        for (names, labels) |name, label| if (eq(v, name)) return label;
        return v;
    }
    fn cancelCheck(p: *Panel) void {
        p.confirming = false;
        const req = p.checking orelse return;
        p.checking = null;
        if (p.cancel) |cancel| _ = cancel(p.owner, req.id);
    }
    fn select(p: *Panel, index: ?usize) void {
        if (p.selected == index) return;
        p.cancelCheck();
        p.selected = index;
        p.overview();
    }
    fn overview(p: *Panel) void {
        p.tab = .overview;
        p.sources = false;
        p.reset_scroll = true;
    }
    fn check(p: *Panel) void {
        const index = p.selected orelse return;
        const r = p.page.?.value.rows[index];
        if (!p.confirming or p.checking != null or !r.available()) return;
        p.confirming = false;
        p.overview();
        p.results[index].clear();
        const name = "dependencies.check";
        var buf: [128]u8 = undefined;
        const args = std.fmt.bufPrint(&buf, "{{\"lookup\":\"{s}\",\"confirmed\":true}}", .{r.lookup}) catch unreachable;
        p.seq += 1;
        p.checking = .{ .id = p.seq, .index = index };
        if (p.invoke.?(p.owner, p.seq, name.ptr, name.len, args.ptr, @intCast(args.len), checked) != c.LITHE_NATIVE_OK) {
            p.checking = null;
            p.results[index].failed = true;
        }
    }
    fn clear(p: *Panel) void {
        p.cancelCheck();
        for (&p.results) |*result| result.clear();
        if (p.page) |page| page.deinit();
        p.page = null;
        p.selected = null;
        p.list_key +%= 1;
        p.pending = 0;
    }
    fn refresh(p: *Panel) void {
        const old = p.pending;
        p.clear(); // Reject even an already claimed result before asking to cancel.
        if (old != 0) _ = p.cancel.?(p.owner, old);
        p.seq += 1;
        const name = "dependencies.list";
        if (p.invoke.?(p.owner, p.seq, name.ptr, name.len, "{}", 2, complete) == c.LITHE_NATIVE_OK) p.pending = p.seq;
    }
    fn filter(p: *Panel, query: Str) void {
        p.count = 0;
        p.matches = 0;
        const rows = (p.page orelse return).value.rows;
        var first: ?usize = null;
        var retained = false;
        // A matching row contributes at most one header and one item.
        var grouped: [256]bool = @splat(false);
        for (rows, 0..) |group, start| {
            if (grouped[start]) continue;
            const headerIndex = p.count;
            for (rows[start..], start..) |r, i| {
                if (grouped[i] or !eq(group.provider, r.provider) or !eq(group.source, r.source) or !eq(group.ecosystem, r.ecosystem)) continue;
                grouped[i] = true;
                if (query.len != 0) {
                    for ([_]Str{ r.name, r.version, r.locked, r.source, r.ecosystem, r.provider }) |field| {
                        if (std.ascii.findIgnoreCase(field, query) != null) break;
                    } else continue;
                }
                if (headerIndex == p.count) {
                    p.entries[headerIndex] = .{ .index = i, .total = 0 };
                    p.count += 1;
                }
                p.entries[headerIndex].total += 1;
                p.entries[p.count] = .{ .index = i };
                p.count += 1;
                p.matches += 1;
                if (first == null) first = i;
                if (p.selected == i) retained = true;
            }
        }
        if (!retained) p.select(first);
    }
};

const Entry = struct { index: usize, total: usize = 0 };
const fg = c.VIVA_COLOR_FOREGROUND;
const accent = c.VIVA_COLOR_INFO;
const Path = []const c.VivaPathCommand;
fn m(x: f32, y: f32) c.VivaPathCommand {
    return .{ .kind = c.VIVA_PATH_MOVE, .x = x, .y = y };
}
fn l(x: f32, y: f32) c.VivaPathCommand {
    return .{ .kind = c.VIVA_PATH_LINE, .x = x, .y = y };
}
fn curve(a: f32, b: f32, d: f32, e: f32, x: f32, y: f32) c.VivaPathCommand {
    return .{ .kind = c.VIVA_PATH_CUBIC, .c1x = a, .c1y = b, .c2x = d, .c2y = e, .x = x, .y = y };
}
const cube = [_]c.VivaPathCommand{ m(10, 1), l(18, 5.5), l(18, 14.5), l(10, 19), l(2, 14.5), l(2, 5.5), l(10, 1), m(2, 5.5), l(10, 10), l(18, 5.5), m(10, 10), l(10, 19), m(6, 3.25), l(14, 7.75) };
const file = [_]c.VivaPathCommand{ m(4, 2), l(11, 2), l(16, 7), l(16, 18), l(4, 18), l(4, 2), m(11, 2), l(11, 7), l(16, 7), m(7, 11), l(13, 11), m(7, 14), l(11, 14) };
const reload = [_]c.VivaPathCommand{ m(17, 8), curve(15, -1, 3, 1, 3, 10), curve(3, 18, 14, 20, 17, 12), m(12, 8), l(17, 8), l(17, 3) };
const split = [_]c.VivaPathCommand{ m(2, 3), l(18, 3), l(18, 17), l(2, 17), l(2, 3), m(12, 3), l(12, 17) };
fn color(token: u32) c.VivaColor {
    return .{ .token = token, .a = 255 };
}
fn paint(ctx: c.VivaCtx, _: u64, _: u64, info: [*c]const c.VivaPaintInfo, raw: ?*anyopaque, path: Path) Status {
    const pi = info.*;
    return c.viva_paint_path(Panel.from(raw).call, ctx, &.{ .size = @sizeOf(c.VivaPaintPathArgs), .command_count = @intCast(path.len), .commands = path.ptr, .fill_rule = c.VIVA_PATH_FILL_NONZERO, .cap = c.VIVA_CAP_ROUND, .join = c.VIVA_JOIN_ROUND, .x = (pi.width - 17) / 2, .y = (pi.height - 17) / 2, .width = 17, .height = 17, .view_box = 20, .view_height = 20, .stroke_width = 1.5, .stroke = color(if (pi.state & c.VIVA_STATE_HOVERED != 0) accent else fg) });
}
fn drawRefresh(ctx: c.VivaCtx, o: u64, g: u64, i: [*c]const c.VivaPaintInfo, r: ?*anyopaque) callconv(.c) Status {
    return paint(ctx, o, g, i, r, &reload);
}
fn drawSplit(ctx: c.VivaCtx, o: u64, g: u64, i: [*c]const c.VivaPaintInfo, r: ?*anyopaque) callconv(.c) Status {
    return paint(ctx, o, g, i, r, &split);
}

const Ui = struct {
    p: *Panel,
    ctx: c.VivaCtx,
    rc: Status = c.VIVA_OK,
    fn layout(u: *Ui, args: c.VivaLayoutArgs) void {
        var a = args;
        a.size = @sizeOf(c.VivaLayoutArgs);
        if (u.rc == 0) u.rc = c.viva_layout(u.p.call, u.ctx, &a);
    }
    fn style(u: *Ui, args: c.VivaStyleArgs) void {
        var a = args;
        a.size = @sizeOf(c.VivaStyleArgs);
        if (u.rc == 0) u.rc = c.viva_style(u.p.call, u.ctx, &a);
    }
    fn flex(u: *Ui, grow: f32) void {
        u.layout(.{ .mask = c.VIVA_LAYOUT_GROW | c.VIVA_LAYOUT_BASIS | c.VIVA_LAYOUT_MIN_WIDTH | c.VIVA_LAYOUT_MIN_HEIGHT | c.VIVA_LAYOUT_CLIP, .grow = grow, .clip = 1 });
    }
    fn label(u: *Ui, v: Str, token: u32, size: f32, weight: f32, lines: i32) void {
        const span = str(v);
        if (u.rc == 0) u.rc = c.viva_paragraph(u.p.call, u.ctx, &.{ .size = @sizeOf(c.VivaParagraphArgs), .mask = c.VIVA_TEXT_MASK_ALL, .text = &span, .max_lines = lines, .font_size = size, .weight = weight, .color = color(token) });
    }
    fn text(u: *Ui, v: Str, token: u32) Status {
        u.label(v, token, 13, 0, 1);
        return u.rc;
    }
    fn icon(u: *Ui, path: Path, sz: f32, token: u32) void {
        u.layout(.{ .mask = c.VIVA_LAYOUT_WIDTH | c.VIVA_LAYOUT_HEIGHT | c.VIVA_LAYOUT_SHRINK, .width = sz, .height = sz });
        u.style(.{ .mask = c.VIVA_STYLE_FOREGROUND, .foreground = color(token) });
        if (u.rc == 0) u.rc = c.viva_icon(u.p.call, u.ctx, &.{ .size = @sizeOf(c.VivaIconArgs), .view_box = 20, .view_height = 20, .stroke = 1.5, .cap = c.VIVA_CAP_ROUND, .join = c.VIVA_JOIN_ROUND, .command_count = @intCast(path.len), .commands = path.ptr });
    }
    fn button(u: *Ui, key: u32, name: Str) bool {
        u.style(.{ .mask = c.VIVA_STYLE_FOREGROUND, .foreground = .{} });
        var hit: u32 = 0;
        if (u.rc == 0) u.rc = c.viva_button_variant(u.p.call, u.ctx, key, c.VIVA_BUTTON_GHOST, name.ptr, @intCast(name.len), &hit);
        return hit != 0;
    }
    fn requestFocus(u: *Ui) void {
        if (u.rc == 0) u.rc = c.viva_focus(u.p.call, u.ctx, &.{ .size = @sizeOf(c.VivaFocusArgs), .mask = c.VIVA_FOCUS_REQUEST, .owner = u.p.owner, .generation = u.p.generation });
    }
    fn tool(u: *Ui, key: u32, name: Str) bool {
        const p = u.p;
        if (u.rc == 0) u.rc = c.viva_tooltip(p.call, u.ctx, c.VIVA_TOOLTIP_SIDE_DEFAULT, name.ptr, @intCast(name.len));
        u.layout(.{ .mask = c.VIVA_LAYOUT_WIDTH | c.VIVA_LAYOUT_HEIGHT | c.VIVA_LAYOUT_SHRINK, .width = 24, .height = 24 });
        if (u.rc == 0) u.rc = c.viva_draw(p.call, u.ctx, &.{ .size = @sizeOf(c.VivaDrawArgs), .on_paint = if (key == 1) drawRefresh else drawSplit, .user = p, .owner = p.owner, .generation = p.generation });
        return u.button(key, name);
    }
};

fn checked(raw: ?*anyopaque, id: u64, status: u32, data: [*c]const u8, len: u32) callconv(.c) void {
    const p = Panel.from(raw);
    const req = p.checking orelse return;
    if (p.stopped or id != req.id or p.selected != req.index) return;
    p.checking = null;
    const result = &p.results[req.index];
    if (status == c.LITHE_NATIVE_OK and data != null and len != 0 and len <= 16384) {
        result.parsed = std.json.parseFromSlice(Check, alloc, data[0..len], .{ .allocate = .alloc_always }) catch null;
    }
    result.failed = result.parsed == null;
}
fn complete(raw: ?*anyopaque, id: u64, status: u32, data: [*c]const u8, len: u32) callconv(.c) void {
    const p = Panel.from(raw);
    if (p.stopped or id == 0 or id != p.pending) return;
    p.pending = 0;
    if (status != c.LITHE_NATIVE_OK or data == null or len == 0 or len > 1024 * 1024) return;
    const page = std.json.parseFromSlice(Page, alloc, data[0..len], .{ .allocate = .alloc_always }) catch return;
    if (page.value.rows.len > 256) return page.deinit();
    p.page = page;
}
fn toolbar(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    const p = Panel.from(raw);
    var u = Ui{ .p = p, .ctx = ctx };
    if (p.search == .closing) {
        // The field is going away. Keep keyboard focus inside the panel even for an empty list.
        u.requestFocus();
        p.search = .hidden;
    }
    if (u.tool(1, p.tr("Refresh", "刷新"))) p.refresh();
    const hidden = if (p.narrow) !p.inspecting else p.collapsed;
    if (u.tool(3, if (hidden) p.tr("Show details", "显示详情") else p.tr("Hide details", "收起详情"))) {
        p.cancelCheck();
        if (p.narrow) p.inspecting = !p.inspecting else p.collapsed = !p.collapsed;
    }
    return u.rc;
}
// The host scopes Find to this native view. A Viva C shortcut would claim the whole page.
export fn lithe_native_find(raw: ?*anyopaque) callconv(.c) i32 {
    const p = Panel.from(raw orelse return c.LITHE_NATIVE_INVALID);
    if (p.stopped or p.invoke == null) return c.LITHE_NATIVE_UNAVAILABLE;
    p.search = switch (p.search) {
        .hidden, .closing, .opening => .opening,
        .visible, .refocus => .refocus,
    };
    if (c.viva_request_redraw(p.call, p.owner, p.generation) != c.VIVA_OK) return c.LITHE_NATIVE_FAILED;
    return c.LITHE_NATIVE_OK;
}
fn cancelSearch(owner: u64, generation: u64, _: [*c]const c.VivaEditEvent, raw: ?*anyopaque) callconv(.c) void {
    const p = Panel.from(raw);
    p.search = .closing;
    _ = c.viva_request_redraw(p.call, owner, generation);
}
fn searchBar(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    const p = Panel.from(raw);
    var u = Ui{ .p = p, .ctx = ctx };
    const hint = str(if (p.narrow) p.tr("Search", "搜索依赖") else p.tr("Search dependencies", "搜索依赖"));
    const empty = str("");
    var input: c.VivaInputState = .{ .size = @sizeOf(c.VivaInputState) };
    u.flex(1);
    if (p.search != .visible) u.requestFocus();
    if (u.rc == 0) u.rc = c.viva_text_field(p.call, ctx, &.{
        .size = @sizeOf(c.VivaTextInputArgs),
        .key = 2,
        .owner = p.owner,
        .generation = p.generation,
        .label = &hint,
        .placeholder = &hint,
        // Viva retains keyed fields across unmounts. Reset only on a fresh open.
        .value = if (p.search == .opening) &empty else null,
        .on_cancel = cancelSearch,
        .cancel_user = p,
    }, &input);
    if (u.rc != 0) return u.rc;
    p.search = .visible;
    p.filter(if (input.value.len == 0) "" else input.value.data[0..input.value.len]);
    const page = (p.page orelse return u.rc).value;
    if (page.rows.len == 0) return u.rc;
    var buf: [64]u8 = undefined;
    if (input.value.len == 0) return u.text(std.fmt.bufPrint(&buf, "{d} {s}", .{ page.rows.len, p.tr(if (page.rows.len == 1) "dependency" else "dependencies", "项依赖") }) catch unreachable, muted);
    return u.text(std.fmt.bufPrint(&buf, "{d} / {d}", .{ p.matches, page.rows.len }) catch unreachable, muted);
}
fn statusMessage(u: *Ui) Status {
    const p = u.p;
    if (p.pending != 0) return u.text(p.tr("Loading dependencies…", "正在加载依赖…"), muted);
    const page = (p.page orelse return u.text(p.tr("Could not load dependencies. Try refreshing.", "加载失败，请刷新重试。"), danger)).value;
    if (eq(page.issue, "noProvider")) return u.text(p.tr("No dependency provider connected", "未接入依赖提供者"), muted);
    if (page.rows.len == 0 and eq(page.issue, "noProject")) return u.text(p.tr("Open a project to view dependencies.", "请先打开项目。"), muted);
    if (page.rows.len == 0 and eq(page.issue, "manifestUnavailable")) return u.text(p.tr("Manifest unavailable", "无法读取依赖清单"), danger);
    if (page.rows.len == 0 and page.issue.len != 0) return u.text(p.tr("Dependencies unavailable", "无法获取依赖"), danger);
    if (page.rows.len == 0) return u.text(p.tr("No dependencies found", "未发现依赖"), muted);
    return u.rc;
}
// Draw callbacks outlive listRow. Keep their targets in the instance, not in the page arena.
const Target = struct { p: *Panel, index: usize };
fn listRow(ctx: c.VivaCtx, raw: ?*anyopaque, index: u32, _: u32) callconv(.c) Status {
    const p = Panel.from(raw);
    const e = &p.entries[index];
    var u = Ui{ .p = p, .ctx = ctx };
    if (e.total != 0) {
        var group = Group{ .p = p, .entry = e.* };
        u.layout(.{ .mask = c.VIVA_LAYOUT_HEIGHT | c.VIVA_LAYOUT_ITEMS | c.VIVA_LAYOUT_PAD_LEFT | c.VIVA_LAYOUT_PAD_RIGHT, .height = 32, .items = c.VIVA_ALIGN_CENTER, .pad_left = 8, .pad_right = 16 });
        if (u.rc != 0) return u.rc;
        return c.viva_row(p.call, ctx, 1, 1, 8, groupHeader, &group);
    }
    const target = &p.targets[e.index];
    target.* = .{ .p = p, .index = e.index };
    u.layout(.{ .mask = c.VIVA_LAYOUT_HEIGHT | c.VIVA_LAYOUT_MIN_WIDTH | c.VIVA_LAYOUT_CLIP | c.VIVA_LAYOUT_GROW | c.VIVA_LAYOUT_SELF, .grow = 1, .self = c.VIVA_ALIGN_STRETCH, .height = 32, .clip = 1 });
    if (u.rc == 0) u.rc = c.viva_draw(p.call, ctx, &.{ .size = @sizeOf(c.VivaDrawArgs), .owner = p.owner, .generation = p.generation, .user = target, .on_paint = paintRow });
    if (u.button(@intCast(10 + e.index), p.page.?.value.rows[e.index].name)) {
        p.select(e.index);
        if (p.narrow) p.inspecting = true;
        u.rc = c.viva_request_redraw(p.call, p.owner, p.generation);
    }
    return u.rc;
}
const Group = struct { p: *Panel, entry: Entry };
fn groupHeader(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    const g: *Group = @ptrCast(@alignCast(raw.?));
    var u = Ui{ .p = g.p, .ctx = ctx };
    u.icon(&file, 16, accent);
    const r = g.p.page.?.value.rows[g.entry.index];
    u.label(r.ecosystem, accent, 13, 0.23, 1);
    u.label(r.source, fg, 13, 0.23, 1);
    u.flex(1);
    u.label(r.provider, muted, 12, 0, 1);
    var buf: [8]u8 = undefined;
    return u.text(std.fmt.bufPrint(&buf, "{d}", .{g.entry.total}) catch unreachable, muted);
}
fn paintRow(ctx: c.VivaCtx, _: u64, _: u64, info: [*c]const c.VivaPaintInfo, raw: ?*anyopaque) callconv(.c) Status {
    const t: *Target = @ptrCast(@alignCast(raw.?));
    const p = t.p;
    const rows = (p.page orelse return c.VIVA_OK).value.rows;
    if (t.index >= rows.len) return c.VIVA_OK;
    const r = rows[t.index];
    const active = p.selected == t.index;
    const w = info.*.width;
    const h = info.*.height;
    if (w < 60) return c.VIVA_OK;
    var rc: Status = c.VIVA_OK;
    if (active) rc = c.viva_paint_rect(p.call, ctx, &.{ .size = @sizeOf(c.VivaPaintRectArgs), .width = w, .height = h, .color = color(c.VIVA_COLOR_ACCENT) });
    if (active and rc == 0) rc = c.viva_paint_rect(p.call, ctx, &.{ .size = @sizeOf(c.VivaPaintRectArgs), .width = 3, .height = h - 8, .y = 4, .color = color(accent) });
    if (rc == 0) rc = c.viva_paint_path(p.call, ctx, &.{ .size = @sizeOf(c.VivaPaintPathArgs), .command_count = cube.len, .commands = &cube, .fill_rule = c.VIVA_PATH_FILL_NONZERO, .cap = c.VIVA_CAP_ROUND, .join = c.VIVA_JOIN_ROUND, .x = 30, .y = (h - 15) / 2, .width = 15, .height = 15, .view_box = 20, .view_height = 20, .stroke_width = 1.2, .stroke = color(if (active) accent else muted) });
    const name = str(r.name);
    var buf: [512]u8 = undefined;
    const upgrade = if (p.results[t.index].parsed) |v| switch (v.value.status) {
        .patch, .minor, .major, .changeRange => true,
        .withinRange => v.value.strategy == .lock,
        else => false,
    } else false;
    const baseline = if (r.locked.len != 0) r.locked else r.version;
    const comparison: Str = if (upgrade) blk: {
        const latest = p.results[t.index].parsed.?.value.latest;
        if (latest.len == 0) break :blk r.version;
        const pair = std.fmt.bufPrint(&buf, "{s} → {s}", .{ baseline, latest }) catch break :blk latest;
        if (@as(f32, @floatFromInt(pair.len)) * 8 + 24 > w * 0.4) {
            break :blk std.fmt.bufPrint(&buf, "↑ {s}", .{latest}) catch latest;
        }
        break :blk pair;
    } else r.version;
    const version = str(comparison);
    const reserve = @min(w * 0.4, @as(f32, @floatFromInt(version.len)) * 8 + 24);
    if (rc == 0) rc = c.viva_paint_text(p.call, ctx, &.{ .size = @sizeOf(c.VivaPaintTextArgs), .@"align" = c.VIVA_ALIGN_START, .x = 54, .width = @max(0, w - 54 - reserve), .height = h, .font_size = 13, .weight = if (active) 0.23 else 0, .text = &name, .color = color(if (active) c.VIVA_COLOR_ACCENT_FOREGROUND else fg) });
    if (rc == 0) rc = c.viva_paint_text(p.call, ctx, &.{ .size = @sizeOf(c.VivaPaintTextArgs), .@"align" = c.VIVA_ALIGN_END, .x = w - reserve, .width = reserve - 16, .height = h, .font_size = 12, .text = &version, .color = color(if (upgrade) accent else if (active) c.VIVA_COLOR_ACCENT_FOREGROUND else muted) });
    return rc;
}
fn emptyBox(_: c.VivaCtx, _: ?*anyopaque) callconv(.c) Status {
    return c.VIVA_OK;
}
fn panes(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    const p = Panel.from(raw);
    var u = Ui{ .p = p, .ctx = ctx };
    if (!p.narrow or !p.inspecting) {
        u.flex(1);
        if (u.rc == 0) u.rc = c.viva_list(p.call, ctx, &.{ .size = @sizeOf(c.VivaListArgs), .key = p.list_key, .row_count = @intCast(p.count), .grow = 1, .row_height = 32, .row_callback = listRow, .user = p });
        if (p.narrow or p.collapsed or u.rc != 0) return u.rc;
        u.layout(.{ .mask = c.VIVA_LAYOUT_WIDTH | c.VIVA_LAYOUT_SHRINK, .width = 1 });
        u.style(.{ .mask = c.VIVA_STYLE_BACKGROUND, .background = color(c.VIVA_COLOR_BORDER) });
        if (u.rc == 0) u.rc = c.viva_column(p.call, ctx, 2, 0, 0, emptyBox, null);
    }
    u.layout(.{ .mask = c.VIVA_LAYOUT_GROW | c.VIVA_LAYOUT_BASIS | c.VIVA_LAYOUT_MIN_WIDTH | c.VIVA_LAYOUT_MIN_HEIGHT | c.VIVA_LAYOUT_CLIP | c.VIVA_LAYOUT_PAD_LEFT | c.VIVA_LAYOUT_PAD_RIGHT, .grow = 1, .clip = 1, .pad_left = if (p.narrow) 4 else 16, .pad_right = 6 });
    if (u.rc != 0) return u.rc;
    return c.viva_column(p.call, ctx, 3, 1, if (p.short) 2 else 6, details, p);
}
fn tabs(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    const p = Panel.from(raw);
    const names = [_]Str{ p.tr("Overview", "概览"), p.tr("History", "更新记录"), p.tr("Security", "安全公告") };
    const active = p.tab;
    for (names, 0..) |name, i| {
        const tab: Tab = @fromBackingInt(@intCast(i));
        var hit: u32 = 0;
        const rc = c.viva_button_variant(p.call, ctx, @intCast(i + 1), if (tab == active) c.VIVA_BUTTON_PRIMARY else c.VIVA_BUTTON_GHOST, name.ptr, @intCast(name.len), &hit);
        if (rc != 0) return rc;
        if (hit != 0 and active != tab) {
            p.tab = tab;
            p.reset_scroll = true;
            const redraw = c.viva_request_redraw(p.call, p.owner, p.generation);
            if (redraw != 0) return redraw;
        }
    }
    return c.VIVA_OK;
}
fn details(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    const p = Panel.from(raw);
    var u = Ui{ .p = p, .ctx = ctx };
    u.layout(.{ .mask = c.VIVA_LAYOUT_ITEMS, .items = c.VIVA_ALIGN_CENTER });
    if (u.rc == 0) u.rc = c.viva_row(p.call, ctx, 1, 0, 8, title, p);
    if (!p.short and u.rc == 0) u.rc = c.viva_row(p.call, ctx, 2, 0, 8, subtitle, p);
    if (u.rc == 0) u.rc = c.viva_row(p.call, ctx, 3, 0, 3, tabs, p);
    if (u.rc == 0) u.rc = c.viva_divider(p.call, ctx);
    u.flex(1);
    const reset = p.reset_scroll;
    p.reset_scroll = false;
    if (u.rc == 0) u.rc = c.viva_scroll(p.call, ctx, &.{ .size = @sizeOf(c.VivaScrollArgs), .key = 4, .flags = if (reset) c.VIVA_SCROLL_FLAG_SCROLLBARS | c.VIVA_SCROLL_FLAG_SET_OFFSET else c.VIVA_SCROLL_FLAG_SCROLLBARS, .grow = 1, .children = content, .user = p }, null);
    const index = p.selected.?;
    if (p.results[index].parsed) |v| if (v.value.status == .stale) return u.rc;
    if (p.page.?.value.rows[index].available() and u.rc == 0) u.rc = c.viva_row(p.call, ctx, 6, 0, 8, actions, p);
    return u.rc;
}
fn content(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    const p = Panel.from(raw);
    var u = Ui{ .p = p, .ctx = ctx };
    u.layout(.{ .mask = c.VIVA_LAYOUT_PAD_RIGHT | c.VIVA_LAYOUT_PAD_TOP | c.VIVA_LAYOUT_PAD_BOTTOM, .pad_right = 12, .pad_top = 4, .pad_bottom = 6 });
    if (u.rc != 0) return u.rc;
    return c.viva_column(p.call, ctx, 1, 0, 6, metadata, p);
}
fn metadata(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    const p = Panel.from(raw);
    var u = Ui{ .p = p, .ctx = ctx };
    const index = p.selected.?;
    const r = p.page.?.value.rows[index];
    const result = p.results[index];
    if (p.confirming) {
        if (p.short) {
            var buf: [16384 + 128]u8 = undefined;
            const prompt = std.fmt.bufPrint(&buf, "{s} {s}", .{ p.tr("Plugin may access network:", "插件可能联网："), r.provider }) catch r.provider;
            u.label(prompt, fg, 13, 0, 0);
            return u.rc;
        }
        u.label(p.tr("This language plugin will handle the query and may access the network:", "以下语言插件将处理查询，可能联网："), fg, 13, 0, 0);
        u.label(r.provider, accent, 13, 0.23, 0);
        return u.rc;
    }
    if (p.short) u.rc = c.viva_row(p.call, ctx, 2, 0, 8, subtitle, p);
    if (p.tab == .overview and u.rc == 0) u.rc = c.viva_row(p.call, ctx, 3, 0, 6, versions, p);
    if (!r.available()) {
        u.label(if (eq(r.reason, "private")) p.tr("Online checks disabled for privacy.", "出于隐私保护，已禁用在线查询。") else p.tr("Update checks unavailable for this dependency.", "此依赖暂不支持更新查询。"), muted, 13, 0, 0);
    } else if (result.parsed) |v| {
        switch (p.tab) {
            .overview => overviewResult(&u, v.value, r.provider),
            .history => history(&u, v.value, r.provider),
            .security => security(&u, v.value),
        }
    } else if (result.failed) {
        u.label(p.tr("Check failed", "查询失败"), danger, 13, 0, 0);
    } else if (p.tab != .overview) {
        u.label(if (p.checking != null) p.tr("Checking…", "正在查询…") else p.tr("Not checked", "尚未查询"), muted, 13, 0, 0);
    }
    return u.rc;
}
fn source(u: *Ui, url: Str) void {
    var buf: [16384 + 128]u8 = undefined;
    u.label(std.fmt.bufPrint(&buf, "{s}  {s}", .{ u.p.tr("Source", "来源"), url }) catch unreachable, muted, 12, 0, 0);
}
// Only exact legacy pairs are translations. Mixed-language provider prose is opaque.
fn localizedAdvice(p: *Panel, text: Str) Str {
    inline for (.{
        .{ "先检查引入该模块的直接依赖。", "Review the direct dependency that pulls in this module." },
        .{ "升级前核对 API 兼容性和最低 Go 版本，并运行测试。", "Check API compatibility and the minimum Go version, then run tests before upgrading." },
    }) |pair| {
        if (eq(text, pair[0] ++ pair[1])) return p.tr(pair[1], pair[0]);
    }
    return text;
}
fn attribution(u: *Ui, provider: Str) void {
    const p = u.p;
    var buf: [16384 + 128]u8 = undefined;
    u.label(std.fmt.bufPrint(&buf, "{s} {s} · {s}", .{ p.tr("Provider:", "提供者："), provider, p.tr("Relayed, not independently verified", "插件转述，未经独立验证") }) catch provider, muted, 12, 0, 0);
}
fn overviewResult(u: *Ui, check: Check, provider: Str) void {
    const p = u.p;
    var buf: [16384 + 128]u8 = undefined;
    if (check.suggested.len != 0 and !eq(check.suggested, check.latest)) {
        u.label(std.fmt.bufPrint(&buf, "{s} · {s}", .{ p.tr("Recommended", "推荐版本"), check.suggested }) catch unreachable, accent, 14, 0.23, 0);
    }
    for (check.candidates) |item| {
        if (item.kind == .sameMinor and !eq(item.version, check.latest) and !eq(item.version, check.suggested))
            u.label(std.fmt.bufPrint(&buf, "{s} · {s}", .{ p.tr("Same minor candidate", "同小版本候选"), item.version }) catch unreachable, fg, 13, 0.23, 0);
    }
    if (check.compatibility) |item| {
        if (!eq(item.version, check.latest)) u.label(std.fmt.bufPrint(&buf, "{s} · {s}", .{ p.tr("Compatibility", "兼容性"), item.version }) catch unreachable, muted, 13, 0.23, 0);
        u.label(std.fmt.bufPrint(&buf, "{s} {s}", .{ p.tr("Minimum runtime:", "最低运行时："), item.minimumRuntime }) catch unreachable, fg, 13, 0, 0);
    }
    if (check.advice.len != 0) {
        u.label(p.tr("Language plugin advice", "语言插件建议"), muted, 13, 0.23, 0);
        u.label(localizedAdvice(p, check.advice), fg, 13, 0, 0);
    }
    var hit: u32 = 0;
    const label = if (p.sources) p.tr("Hide sources", "收起来源") else p.tr("Show sources", "查看来源");
    if (u.rc == 0) u.rc = c.viva_button_variant(p.call, u.ctx, 7, c.VIVA_BUTTON_LINK, label.ptr, @intCast(label.len), &hit);
    if (hit != 0) {
        p.sources = !p.sources;
        u.rc = c.viva_request_redraw(p.call, p.owner, p.generation);
    }
    if (p.sources) {
        attribution(u, provider);
        for (check.candidates, 0..) |item, i| {
            if (i == 0 or !eq(check.candidates[i - 1].url, item.url)) source(u, item.url);
        }
        if (check.compatibility) |item| source(u, item.url);
    }
}
fn history(u: *Ui, check: Check, provider: Str) void {
    const p = u.p;
    var buf: [16384 + 128]u8 = undefined;
    const release = check.release orelse Release{};
    if (release.sourced(check)) {
        u.label(std.fmt.bufPrint(&buf, "{s} · {s}", .{ p.tr("Release notes", "发布说明"), release.version }) catch unreachable, accent, 13, 0.23, 0);
        const row = p.page.?.value.rows[p.selected.?];
        var title_buf: [2050]u8 = undefined;
        const repeated = std.fmt.bufPrint(&title_buf, "{s} {s}", .{ row.name, release.version }) catch "";
        if (release.title.len != 0 and !std.ascii.eqlIgnoreCase(release.title, release.version) and !std.ascii.eqlIgnoreCase(release.title, repeated)) u.label(release.title, fg, 14, 0.23, 0);
        const classified = for (check.changes) |item| {
            if (eq(item.summary, release.summary) and eq(item.version, release.version) and eq(item.url, release.url)) break true;
        } else false;
        if (release.summary.len != 0 and !classified) {
            u.label(p.tr("Maintainer excerpt", "维护者原文"), muted, 12, 0, 0);
            u.label(release.summary, fg, 13, 0, 0);
        }
        if (release.recommendation.len != 0) {
            u.label(p.tr("Maintainer recommendation", "维护者建议"), accent, 13, 0.23, 0);
            u.label(release.recommendation, fg, 13, 0, 0);
        }
        if (check.changes.len == 0 or !eq(check.changes[0].url, release.url)) source(u, release.url);
    } else if (check.changes.len == 0) u.label(p.tr("No official release notes provided", "未提供官方发布说明"), muted, 13, 0, 0);
    if (check.changes.len != 0) u.label(p.tr("Changes · maintainer excerpts", "分类变更 · 维护者原文"), accent, 13, 0.23, 0);
    for (check.changes, 0..) |item, i| {
        const kind = switch (item.kind) {
            .breaking => p.tr("Breaking change", "破坏性变更"),
            .fix => p.tr("Fix", "修复"),
            .feature => p.tr("Feature", "新功能"),
            .security => p.tr("Security", "安全变更"),
        };
        u.label(std.fmt.bufPrint(&buf, "{s} · {s}", .{ kind, item.version }) catch unreachable, muted, 13, 0.23, 0);
        u.label(item.summary, fg, 13, 0, 0);
        if (i + 1 == check.changes.len or !eq(item.url, check.changes[i + 1].url)) source(u, item.url);
    }
    if (release.sourced(check) or check.changes.len != 0) attribution(u, provider);
}
fn security(u: *Ui, check: Check) void {
    const p = u.p;
    var buf: [16384 + 128]u8 = undefined;
    if (check.advisories.len != 0) {
        u.label(p.tr("Official advisories · links only, not a scan", "官方公告 · 仅展示链接，未扫描"), accent, 13, 0.23, 0);
    } else {
        u.label(p.tr("No advisories provided", "未提供安全公告"), fg, 14, 0.23, 0);
        u.label(p.tr("No scan was performed. Risks may still exist.", "未进行安全扫描，仍可能存在风险。"), muted, 13, 0, 0);
    }
    for (check.advisories) |item| {
        u.label(std.fmt.bufPrint(&buf, "{s} · {s}", .{ item.version, item.title }) catch unreachable, fg, 13, 0, 0);
        source(u, item.url);
    }
    for (check.changes) |item| {
        if (item.kind != .security) continue;
        u.label(std.fmt.bufPrint(&buf, "{s} · {s}", .{ p.tr("Security change", "安全变更"), item.version }) catch unreachable, accent, 13, 0.23, 0);
        u.label(item.summary, fg, 13, 0, 0);
        source(u, item.url);
    }
}
fn actions(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    const p = Panel.from(raw);
    var u = Ui{ .p = p, .ctx = ctx };
    const confirm = p.confirming;
    const busy = p.checking != null;
    if (!busy) {
        var hit: u32 = 0;
        const label = if (confirm) p.tr("Confirm query", "确认查询") else p.tr("Check for updates", "检查更新");
        const key: u32 = @intCast(300 + 3 * p.selected.?);
        u.rc = c.viva_button_variant(p.call, ctx, if (confirm) key + 1 else key, c.VIVA_BUTTON_PRIMARY, label.ptr, @intCast(label.len), &hit);
        if (hit != 0) {
            if (confirm) p.check() else p.confirming = true;
            p.reset_scroll = true;
            u.rc = c.viva_request_redraw(p.call, p.owner, p.generation);
        }
    }
    if ((confirm or busy) and u.rc == 0) {
        const label = p.tr("Cancel", "取消");
        var hit: u32 = 0;
        u.rc = c.viva_button_variant(p.call, ctx, 4, c.VIVA_BUTTON_GHOST, label.ptr, @intCast(label.len), &hit);
        if (hit != 0) {
            p.cancelCheck();
            p.reset_scroll = true;
            u.rc = c.viva_request_redraw(p.call, p.owner, p.generation);
        }
    }
    return u.rc;
}
fn subtitle(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    const p = Panel.from(raw);
    var u = Ui{ .p = p, .ctx = ctx };
    const r = p.page.?.value.rows[p.selected.?];
    u.label(p.kind(r.kind), muted, 13, 0, 1);
    u.label("·", muted, 13, 0, 1);
    u.label(r.source, muted, 13, 0, 1);
    u.label("·", muted, 13, 0, 1);
    return u.text(r.ecosystem, muted);
}
fn title(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    const p = Panel.from(raw);
    var u = Ui{ .p = p, .ctx = ctx };
    u.icon(&cube, 24, accent);
    u.flex(1);
    const index = p.selected.?;
    u.label(p.page.?.value.rows[index].name, fg, 17, 0.23, 1);
    if (!p.confirming) {
        if (p.results[index].parsed) |v| u.label(v.value.summary(p), accent, 13, 0.23, 1);
    }
    return u.rc;
}
fn versions(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    const p = Panel.from(raw);
    var u = Ui{ .p = p, .ctx = ctx };
    const index = p.selected.?;
    const r = p.page.?.value.rows[index];
    const result = p.results[index];
    const latest = if (result.parsed) |v| v.value.latest else "";
    const placeholder = if (p.checking != null) p.tr("Checking…", "正在查询…") else if (result.failed or result.parsed != null or !r.available()) "—" else p.tr("Not checked", "尚未查询");
    const labels = [_]Str{ p.tr("Declared version", "声明版本"), p.tr("Locked version", "锁定版本"), p.tr("Latest version", "最新版本") };
    const values = [_]Str{ r.version, r.locked, if (latest.len != 0) latest else placeholder };
    for (labels, values, 0..) |key, v, i| {
        if (i == 1 and v.len == 0) continue;
        if (i == 2 and latest.len != 0) {
            u.layout(.{ .mask = c.VIVA_LAYOUT_PAD_TOP, .pad_top = 18 });
            u.label("→", muted, 16, 0, 1);
        }
        var field = Field{ .p = p, .key = key, .value = v, .highlight = i == 2 and latest.len != 0 };
        u.flex(1);
        if (u.rc == 0) u.rc = c.viva_column(p.call, ctx, @intCast(i + 1), 1, 2, property, &field);
    }
    return u.rc;
}
const Field = struct { p: *Panel, key: Str, value: Str, highlight: bool };
fn property(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    const f: *Field = @ptrCast(@alignCast(raw.?));
    var u = Ui{ .p = f.p, .ctx = ctx };
    u.label(f.key, muted, 12, 0, 0);
    u.label(f.value, if (f.highlight) accent else fg, 14, 0.23, 0);
    return u.rc;
}
fn body(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    const p = Panel.from(raw);
    var u = Ui{ .p = p, .ctx = ctx };
    if (p.search == .hidden) {
        p.filter("");
    } else {
        u.layout(.{ .mask = c.VIVA_LAYOUT_ITEMS | c.VIVA_LAYOUT_SHRINK, .items = c.VIVA_ALIGN_CENTER });
        if (u.rc == 0) u.rc = c.viva_row(p.call, ctx, 2, 0, 12, searchBar, p);
        if (u.rc == 0) u.rc = c.viva_divider(p.call, ctx);
        if (u.rc != 0) return u.rc;
    }
    var rc = statusMessage(&u);
    if (rc != 0) return rc;
    const page = (p.page orelse return rc).value;
    if (page.limited) {
        rc = u.text(p.tr("Showing the first 256 dependencies", "仅显示前 256 项依赖"), c.VIVA_COLOR_WARNING);
        if (rc != 0) return rc;
    }
    if (page.warnings.len != 0) {
        var buf: [512]u8 = undefined;
        const warning = std.fmt.bufPrint(&buf, "{s} ({d}): {s}", .{ p.tr("Manifest warnings", "清单警告"), page.warnings.len, page.warnings[0] }) catch page.warnings[0];
        rc = u.text(warning, c.VIVA_COLOR_WARNING);
        if (rc != c.VIVA_OK) return rc;
    }
    if (page.rows.len != 0 and page.issue.len != 0 and !eq(page.issue, "noProvider") and page.warnings.len == 0) {
        rc = u.text(p.tr("Some manifests could not be read", "部分清单无法读取"), c.VIVA_COLOR_WARNING);
        if (rc != c.VIVA_OK) return rc;
    }
    if (page.rows.len == 0) return rc;
    if (p.matches == 0) return u.text(p.tr("No matching dependencies", "没有匹配的依赖"), muted);
    u.flex(1);
    if (u.rc != 0) return u.rc;
    return c.viva_row(p.call, ctx, 4, 1, 0, panes, p);
}
// Measure the panel itself rather than the window: IDE splits can resize independently.
fn measure(_: c.VivaCtx, owner: u64, generation: u64, info: [*c]const c.VivaPaintInfo, raw: ?*anyopaque) callconv(.c) Status {
    const p = Panel.from(raw);
    const compact = info.*.width < 620;
    const short = info.*.height < 250;
    if (compact == p.narrow and short == p.short) return c.VIVA_OK;
    p.short = short;
    if (compact == p.narrow) return c.viva_request_redraw(p.call, owner, generation);
    if (compact) p.cancelCheck();
    p.narrow = compact;
    p.inspecting = false;
    return c.viva_request_redraw(p.call, owner, generation);
}
fn panelRow(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    const p = Panel.from(raw);
    var u = Ui{ .p = p, .ctx = ctx };
    // Actions form a column at the left edge, as in the Problems tool window.
    u.layout(.{ .mask = c.VIVA_LAYOUT_WIDTH | c.VIVA_LAYOUT_SHRINK | c.VIVA_LAYOUT_PAD_TOP | c.VIVA_LAYOUT_PAD_LEFT | c.VIVA_LAYOUT_PAD_RIGHT | c.VIVA_LAYOUT_PAD_BOTTOM, .width = 32, .shrink = 0, .pad_top = 4, .pad_left = 4, .pad_right = 4, .pad_bottom = 4 });
    if (u.rc == 0) u.rc = c.viva_column(p.call, ctx, 1, 0, 2, toolbar, p);
    u.layout(.{ .mask = c.VIVA_LAYOUT_WIDTH | c.VIVA_LAYOUT_SHRINK, .width = 1, .shrink = 0 });
    u.style(.{ .mask = c.VIVA_STYLE_BACKGROUND, .background = color(c.VIVA_COLOR_BORDER) });
    if (u.rc == 0) u.rc = c.viva_column(p.call, ctx, 2, 0, 0, emptyBox, null);
    u.layout(.{ .mask = c.VIVA_LAYOUT_GROW | c.VIVA_LAYOUT_BASIS | c.VIVA_LAYOUT_MIN_WIDTH | c.VIVA_LAYOUT_MIN_HEIGHT | c.VIVA_LAYOUT_CLIP | c.VIVA_LAYOUT_PAD_TOP | c.VIVA_LAYOUT_PAD_LEFT | c.VIVA_LAYOUT_PAD_RIGHT | c.VIVA_LAYOUT_PAD_BOTTOM, .grow = 1, .clip = 1, .pad_top = 6, .pad_left = 10, .pad_right = 10, .pad_bottom = 6 });
    if (u.rc != 0) return u.rc;
    return c.viva_column(p.call, ctx, 3, 1, 6, body, p);
}
fn draw(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    const p = Panel.from(raw);
    if (p.stopped or p.invoke == null) return c.VIVA_ERR_NOT_ACTIVE;
    if (p.seq == 0) p.refresh();
    var u = Ui{ .p = p, .ctx = ctx };
    u.flex(1);
    if (u.rc == 0) u.rc = c.viva_draw(p.call, ctx, &.{ .size = @sizeOf(c.VivaDrawArgs), .owner = p.owner, .generation = p.generation, .on_paint = measure, .user = p });
    if (u.rc != 0) return u.rc;
    return c.viva_row(p.call, ctx, 1, 1, 0, panelRow, p);
}
fn stop(raw: ?*anyopaque) callconv(.c) Status {
    const p = Panel.from(raw);
    // Lithe retires the bridge and cancels all requests before stop.
    p.stopped = true;
    p.invoke = null;
    p.cancel = null;
    p.clear();
    return c.VIVA_OK;
}
fn destroy(raw: ?*anyopaque) callconv(.c) Status {
    _ = stop(raw);
    alloc.destroy(Panel.from(raw));
    return c.VIVA_OK;
}
const plugin = c.VivaPlugin{ .major = c.VIVA_ABI_MAJOR, .minor = c.VIVA_ABI_MINOR, .size = @sizeOf(c.VivaPlugin), .build_id = c.VIVA_BUILD_ID, .draw = draw, .stop = stop, .destroy = destroy };
export fn viva_plugin_open(call: c.VivaCall, abi: u64, owner: u64, generation: u64, table: [*c][*c]const c.VivaPlugin, instance: [*c]?*anyopaque) callconv(.c) Status {
    if (table == null or instance == null or call == null) return c.VIVA_ERR_INVALID_ARG;
    table.* = null;
    instance.* = null;
    const expected = @as(u64, c.VIVA_ABI_MAJOR) | (@as(u64, c.VIVA_ABI_MINOR) << 16) | (@as(u64, c.VIVA_BUILD_ID) << 32);
    if ((abi & 0xffffffffffff) != expected) return c.VIVA_ERR_INCOMPATIBLE;
    const p = alloc.create(Panel) catch return c.VIVA_ERR_LIMIT;
    p.* = .{ .call = call, .owner = owner, .generation = generation };
    table.* = &plugin;
    instance.* = p;
    return c.VIVA_OK;
}
export fn lithe_native_bind_v2(raw: ?*anyopaque, owner: u64, surface: [*c]const u8, locale: [*c]const u8, invoke: c.LitheNativeInvoke, cancel: c.LitheNativeCancel, max_pending: u32) callconv(.c) i32 {
    if (raw == null or surface == null or locale == null or invoke == null or cancel == null or max_pending == 0 or max_pending > 256) return c.LITHE_NATIVE_INVALID;
    const p = Panel.from(raw);
    if (p.owner != owner or p.stopped or p.invoke != null or !eq(std.mem.span(surface), "toolWindow:dev.lithe.dependencies.window")) return c.LITHE_NATIVE_INVALID;
    p.zh = std.ascii.startsWithIgnoreCase(std.mem.span(locale), "zh");
    p.invoke = invoke;
    p.cancel = cancel;
    return c.LITHE_NATIVE_OK;
}
