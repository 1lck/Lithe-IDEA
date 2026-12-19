const std = @import("std");
const model = @import("model.zig");
const tr = @import("i18n.zig");
const c = model.c;
const Str = model.Str;
const Kind = model.Kind;
const Instance = model.Instance;
const Status = c.VivaStatus;
const muted = c.VIVA_COLOR_MUTED_FOREGROUND;
const fg = c.VIVA_COLOR_FOREGROUND;
const ghost = c.VIVA_BUTTON_GHOST;
const primary = c.VIVA_BUTTON_PRIMARY;
const secondary = c.VIVA_BUTTON_SECONDARY;
const chunk_bytes = 4096;
const tab_kinds = [_]Kind{ .pulls, .issues, .inbox, .notifications, .checks };
const merge_dialog = 1;
const create_dialog = 2;

fn str(value: Str) c.VivaStr {
    return .{ .data = value.ptr, .len = @intCast(value.len) };
}
fn snapshot(input: c.VivaInputState) Str {
    return if (input.value.len == 0) "" else input.value.data[0..input.value.len];
}
fn color(value: Str) u32 {
    for ([_]Str{ "failure", "timed_out", "action_required", "removed" }) |name| if (std.ascii.eqlIgnoreCase(value, name)) return c.VIVA_COLOR_DANGER;
    for ([_]Str{ "open", "success", "added" }) |name| if (std.ascii.eqlIgnoreCase(value, name)) return c.VIVA_COLOR_SUCCESS;
    for ([_]Str{ "queued", "pending", "in_progress" }) |name| if (std.ascii.eqlIgnoreCase(value, name)) return c.VIVA_COLOR_WARNING;
    for ([_]Str{ "unread", "merged" }) |name| if (std.ascii.eqlIgnoreCase(value, name)) return c.VIVA_COLOR_INFO;
    return muted;
}
fn patchColor(line: Str) u32 {
    if (std.mem.startsWith(u8, line, "@@")) return c.VIVA_COLOR_INFO;
    if (std.mem.startsWith(u8, line, "+")) return c.VIVA_COLOR_SUCCESS;
    if (std.mem.startsWith(u8, line, "-")) return c.VIVA_COLOR_DANGER;
    return fg;
}
fn eq(a: Str, b: Str) bool {
    return std.mem.eql(u8, a, b);
}
// A pull request that can still be reviewed, checked out or merged.
fn live(state: Str) bool {
    return eq(state, "open") or eq(state, "draft");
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
    fn input(u: *Ui, multiline: bool, key: u32, name: Str, hint: Str, value: ?Str) c.VivaInputState {
        var state: c.VivaInputState = .{ .size = @sizeOf(c.VivaInputState) };
        if (u.rc != c.VIVA_OK) return state;
        const label = str(name);
        const placeholder = str(hint);
        const initial = str(value orelse "");
        const args = c.VivaTextInputArgs{ .size = @sizeOf(c.VivaTextInputArgs), .owner = u.s.model.owner, .generation = u.s.generation, .key = key, .label = &label, .placeholder = &placeholder, .value = if (value != null) &initial else null };
        u.rc = if (multiline) c.viva_text_area(u.s.call, u.ctx, &args, &state) else c.viva_text_field(u.s.call, u.ctx, &args, &state);
        return state;
    }
    fn field(u: *Ui, key: u32, name: Str, hint: Str, value: ?Str) c.VivaInputState {
        return u.input(false, key, name, hint, value);
    }
    fn area(u: *Ui, key: u32, name: Str, value: ?Str) c.VivaInputState {
        u.layout(.{ .mask = c.VIVA_LAYOUT_MIN_HEIGHT, .min_height = 72 });
        return u.input(true, key, name, name, value);
    }
    // Choice controls keep their own value; `set` overrides it for this paint only.
    fn choice(u: *Ui, radio: bool, key: u32, name: Str, options: []const c.VivaStr, set: ?i32) i32 {
        var state: c.VivaChoiceState = .{ .size = @sizeOf(c.VivaChoiceState) };
        if (u.rc != c.VIVA_OK) return -1;
        const label = str(name);
        const args = c.VivaChoiceArgs{ .size = @sizeOf(c.VivaChoiceArgs), .key = key, .flags = if (set != null) c.VIVA_CHOICE_SET_VALUE else 0, .value = set orelse 0, .label = &label, .options = if (options.len == 0) null else options.ptr, .count = @intCast(options.len), .owner = u.s.model.owner, .generation = u.s.generation };
        u.rc = if (radio) c.viva_radio_group(u.s.call, u.ctx, &args, &state) else c.viva_checkbox(u.s.call, u.ctx, &args, &state);
        return state.value;
    }
    fn row(u: *Ui, key: u32, children: c.VivaChildren) void {
        u.layout(.{ .mask = c.VIVA_LAYOUT_ITEMS, .items = c.VIVA_ALIGN_CENTER });
        if (u.rc == c.VIVA_OK) u.rc = c.viva_row(u.s.call, u.ctx, key, 0, 6, children, u.s);
    }
    fn flow(u: *Ui, key: u32, children: c.VivaChildren) void {
        if (u.rc == c.VIVA_OK) u.rc = c.viva_flow(u.s.call, u.ctx, key, 0, 4, children, u.s);
    }
    fn column(u: *Ui, key: u32, children: c.VivaChildren) void {
        if (u.rc == c.VIVA_OK) u.rc = c.viva_column(u.s.call, u.ctx, key, 0, 6, children, u.s);
    }
    fn dialog(u: *Ui, key: u32, title: Str, content: c.VivaChildren, footer: c.VivaChildren) bool {
        if (u.rc != c.VIVA_OK) return false;
        const name = str(title);
        var out: u32 = 0;
        u.rc = c.viva_dialog(u.s.call, u.ctx, &.{ .size = @sizeOf(c.VivaDialogArgs), .key = key, .width = 340, .open = 1, .title = &name, .body = content, .body_user = u.s, .footer = footer, .footer_user = u.s }, &out);
        return u.rc == c.VIVA_OK and out & c.VIVA_OVERLAY_DISMISSED != 0;
    }
    fn redraw(u: *Ui) void {
        if (u.rc == c.VIVA_OK) u.rc = c.viva_request_redraw(u.s.call, u.s.model.owner, u.s.generation);
    }
    fn divider(u: *Ui) void {
        if (u.rc == c.VIVA_OK) u.rc = c.viva_divider(u.s.call, u.ctx);
    }
    fn clearNotice(u: *Ui) void {
        if (u.s.model.notice != .working) u.s.model.notice = .none;
    }
    fn resetFilter(u: *Ui) void {
        u.s.clear_filter = true;
        u.s.model.search("");
        u.clearNotice();
    }
    fn resetDetail(u: *Ui) void {
        u.s.copy = .idle;
        u.s.body_start = 0;
        u.s.clear_compose = true;
        u.clearNotice();
    }
    fn metadata(u: *Ui, n: u64, state: Str, author: Str, repo: Str) void {
        var buf: [800]u8 = undefined;
        const author_prefix: Str = if (author.len == 0) "" else "  ·  ";
        const info = std.fmt.bufPrint(&buf, "{s}#{d}  ·  {s}{s}{s}", .{ repo, n, tr.state(state, u.s.zh), author_prefix, author }) catch unreachable;
        u.text(info, 12, 1, color(state));
    }
};

fn repository(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    const m = &u.s.model;
    u.flex();
    u.tip(u.l.help);
    const input = u.field(2, u.l.repo, u.l.hint, null);
    const apply = u.button(3, u.l.apply, secondary);
    const pending = m.pending != null;
    const cancel = pending and u.button(5, u.l.cancel, secondary);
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
        if (m.selected) |index| m.open(index) else if (m.phase == .invalid) m.load(snapshot(input), m.kind, 1, 0) else m.load(m.repo(), m.kind, m.page, m.parent);
        u.redraw();
    }
    return u.rc;
}
fn tabs(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    const m = &u.s.model;
    for (u.l.tabs, tab_kinds, 0..) |name, kind, i| {
        const active = kind == m.kind and m.parent == 0;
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
    const last: u32 = if (m.kind == .issues or m.kind == .inbox) 50 else 10000;
    const has_next = if (m.list) |list| list.value.hasNext and m.page < last else false;
    var buf: [80]u8 = undefined;
    const page = std.fmt.bufPrint(&buf, "{s} {d}  ·  {d}", .{ u.l.page, m.page, m.count }) catch unreachable;
    const prev = m.page > 1 and u.button(1, u.l.previous, ghost);
    u.flex();
    u.text(page, 12, 1, muted);
    const next = has_next and u.button(2, u.l.next, ghost);
    if (prev or next) {
        m.load(m.repo(), m.kind, if (prev) m.page - 1 else m.page + 1, m.parent);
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
    u.metadata(item.number, item.state, item.author, item.repo);
    u.divider();
    return u.rc;
}
fn shortTitle(title: Str, buf: *[128]u8) Str {
    if (title.len <= 120) return title;
    var end: usize = 120;
    while (title[end] & 0xc0 == 0x80) end -= 1;
    return std.fmt.bufPrint(buf, "{s}…", .{title[0..end]}) catch unreachable;
}
fn listTools(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    if (u.button(1, u.l.new_pr, secondary)) {
        u.s.create_open = true;
        u.s.create_reset = true;
        u.clearNotice();
        u.redraw();
    }
    return u.rc;
}
fn showList(u: *Ui) void {
    const m = &u.s.model;
    if (m.kind == .pulls and m.acting == null) u.flow(6, listTools);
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
    const item = m.item().?;
    const pull = m.detailKind() == .pulls;
    if (pull and u.button(2, u.l.checks, secondary)) {
        u.resetFilter();
        m.load(m.detailRepo(), .checks, 1, item.number);
        u.redraw();
        return u.rc;
    }
    if (pull and u.button(4, u.l.files, secondary)) {
        u.resetFilter();
        m.load(m.detailRepo(), .files, 1, item.number);
        u.redraw();
        return u.rc;
    }
    const state = if (m.detail) |d| d.value.state else item.state;
    if (pull and live(state) and m.acting == null and m.detail != null) {
        if (u.button(5, u.l.checkout, ghost)) {
            m.act(.checkout, "", .merge, &u.s.form);
            u.redraw();
        }
        if (eq(state, "open") and u.button(6, u.l.merge, ghost)) {
            u.s.merge_open = true;
            u.s.merge_reset = true;
            u.clearNotice();
            u.redraw();
        }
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
fn noticeText(u: *Ui, buf: []u8) Str {
    const m = &u.s.model;
    return switch (m.notice) {
        .none => "",
        .working => u.l.working,
        .failed => u.l.act_failed,
        .busy => u.l.act_busy,
        .unknown => u.l.unknown,
        .rejected => if (m.message_len == 0) u.l.rejected else std.fmt.bufPrint(buf, "{s} {s}", .{ u.l.rejected, m.message() }) catch u.l.rejected,
        .done => if (m.action == .create) std.fmt.bufPrint(buf, "{s} #{d}", .{ u.l.done[@backingInt(m.action)], m.notice_number }) catch unreachable else u.l.done[@backingInt(m.action)],
    };
}
fn noticeRow(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    const m = &u.s.model;
    var buf: [800]u8 = undefined;
    const token: u32 = switch (m.notice) {
        .done => c.VIVA_COLOR_SUCCESS,
        .working => muted,
        .busy, .unknown => c.VIVA_COLOR_WARNING,
        else => c.VIVA_COLOR_DANGER,
    };
    u.flex();
    u.text(noticeText(&u, &buf), 13, 0, token);
    if (m.notice == .working and u.button(1, u.l.cancel, ghost)) {
        m.cancelAct();
        u.redraw();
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
    u.metadata(m.item().?.number, d.state, d.author, "");
    if (d.branch.len != 0) u.text(d.branch, 12, 1, muted);
    u.divider();
    const start = boundary(d.body, u.s.body_start);
    const end = boundary(d.body, u.s.body_start + chunk_bytes);
    if (m.kind == .files) {
        if (d.body.len == 0) u.text(u.l.no_patch, 14, 0, muted);
        var lines = std.mem.splitScalar(u8, d.body[start..end], '\n');
        while (lines.next()) |line| u.text(if (line.len == 0) " " else line, 12, 0, patchColor(line));
        return u.rc;
    }
    u.text(if (d.body.len == 0) u.l.no_body else d.body[start..end], 14, 0, fg);
    const kind = m.detailKind();
    if (kind != .pulls and kind != .issues) return u.rc;
    u.divider();
    var buf: [64]u8 = undefined;
    u.text(std.fmt.bufPrint(&buf, "{s} ({d}{s})", .{ u.l.comments, d.comments.len, if (d.moreComments) "+" else "" }) catch unreachable, 13, 1, muted);
    if (d.comments.len == 0) u.text(u.l.no_comments, 13, 0, muted);
    for (d.comments) |comment| {
        var meta: [400]u8 = undefined;
        const date = comment.created[0..@min(comment.created.len, 10)];
        u.text(std.fmt.bufPrint(&meta, "{s}  ·  {s}", .{ comment.author, date }) catch unreachable, 12, 1, muted);
        const cut = boundary(comment.body, chunk_bytes);
        var clipped: [chunk_bytes + 4]u8 = undefined;
        const shown = if (cut < comment.body.len) std.fmt.bufPrint(&clipped, "{s}…", .{comment.body[0..cut]}) catch unreachable else comment.body;
        u.text(if (shown.len == 0) " " else shown, 14, 0, fg);
        u.divider();
    }
    if (d.moreComments) u.text(u.l.more_comments, 12, 0, muted);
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
// Comment on a PR or issue; reviews only on a PR that is still open.
fn composer(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    const m = &u.s.model;
    const input = u.area(1, u.l.compose, if (u.s.clear_compose) "" else null);
    u.s.clear_compose = false;
    if (m.acting != null) return u.rc;
    u.flow(2, composerButtons);
    if (u.rc != c.VIVA_OK) return u.rc;
    const text = snapshot(input);
    const pressed = u.s.pressed orelse return u.rc;
    u.s.pressed = null;
    // Comments and change requests need text; an approval may be empty.
    if (pressed != .approve and model.blank(text)) return u.rc;
    m.act(pressed, text, .merge, &u.s.form);
    u.redraw();
    return u.rc;
}
fn composerButtons(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    const m = &u.s.model;
    const state = m.detail.?.value.state;
    if (u.button(1, u.l.comment, secondary)) u.s.pressed = .comment;
    if (m.detailKind() == .pulls and live(state)) {
        if (u.button(2, u.l.approve, ghost)) u.s.pressed = .approve;
        if (u.button(3, u.l.request_changes, ghost)) u.s.pressed = .request_changes;
    }
    return u.rc;
}
fn mergeBody(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    const item = u.s.model.item() orelse return u.rc;
    var buf: [256]u8 = undefined;
    var title: [128]u8 = undefined;
    u.text(std.fmt.bufPrint(&buf, "#{d}  {s}", .{ item.number, shortTitle(item.title, &title) }) catch unreachable, 13, 2, fg);
    var options: [3]c.VivaStr = undefined;
    for (u.l.merge_methods, &options) |name, *option| option.* = str(name);
    const set: ?i32 = if (u.s.merge_reset) @backingInt(u.s.merge_method) else null;
    u.s.merge_reset = false;
    u.layout(.{ .mask = c.VIVA_LAYOUT_ITEMS, .items = c.VIVA_ALIGN_START });
    const value = u.choice(true, 1, u.l.merge_title, &options, set);
    if (value >= 0 and value < 3) u.s.merge_method = @fromBackingInt(@intCast(value));
    return u.rc;
}
fn mergeFooter(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    if (u.button(1, u.l.cancel, ghost)) {
        u.s.merge_open = false;
        u.redraw();
    }
    if (u.button(2, u.l.confirm_merge, primary)) {
        u.s.merge_open = false;
        u.s.model.act(.merge, "", u.s.merge_method, &u.s.form);
        u.redraw();
    }
    return u.rc;
}
fn createBody(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    const f = &u.s.form;
    const reset: ?Str = if (u.s.create_reset) "" else null;
    f.set(.title, snapshot(u.field(1, u.l.title, u.l.title, reset)));
    f.set(.head, snapshot(u.field(2, u.l.head, u.l.head_hint, reset)));
    f.set(.base, snapshot(u.field(3, u.l.base, u.l.base_hint, reset)));
    f.set(.body, snapshot(u.area(4, u.l.description, reset)));
    const draft = u.choice(false, 5, u.l.draft, &.{}, if (u.s.create_reset) 0 else null);
    f.draft = draft == 1;
    u.s.create_reset = false;
    if (u.s.model.action == .create and u.s.model.notice != .none) {
        var buf: [800]u8 = undefined;
        u.text(noticeText(&u, &buf), 13, 0, if (u.s.model.notice == .working) muted else c.VIVA_COLOR_DANGER);
    }
    return u.rc;
}
fn createFooter(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    const f = &u.s.form;
    if (u.button(1, u.l.cancel, ghost)) {
        u.s.create_open = false;
        u.redraw();
    }
    const ready = f.title().len != 0 and f.head().len != 0 and u.s.model.acting == null;
    if (ready and u.button(2, u.l.create, primary)) {
        u.s.model.act(.create, "", .merge, f);
        u.redraw();
    }
    return u.rc;
}
fn body(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    const m = &u.s.model;
    if (m.created) {
        m.created = false;
        u.s.create_open = false;
    }
    if (m.sent) {
        m.sent = false;
        u.s.clear_compose = true;
    }
    u.row(2, repository);
    u.flow(3, tabs);
    var buf: [256]u8 = undefined;
    const repo = m.resolved();
    const title = if (m.kind == .files) std.fmt.bufPrint(&buf, "{s}  ·  PR #{d}  ·  {s}", .{ repo, m.parent, u.l.files }) catch unreachable else if (m.parent != 0) std.fmt.bufPrint(&buf, "{s}  ·  PR #{d}", .{ repo, m.parent }) catch unreachable else if (m.repo_len == 0 and repo.len != 0) std.fmt.bufPrint(&buf, "{s} ({s})", .{ u.l.automatic, repo }) catch unreachable else repo;
    if (title.len != 0) u.text(title, 13, 1, muted);
    u.divider();
    if (m.selected != null) u.flow(4, actions);
    if (m.notice != .none) u.row(5, noticeRow);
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
            const kind = m.detailKind();
            if (m.kind != .files and (kind == .pulls or kind == .issues)) u.column(10, composer);
        } else showList(&u),
    }
    if (u.s.merge_open and m.selected != null and u.dialog(merge_dialog, u.l.merge_title, mergeBody, mergeFooter)) u.s.merge_open = false;
    if (u.s.create_open and u.dialog(create_dialog, u.l.new_pr, createBody, createFooter)) u.s.create_open = false;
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
