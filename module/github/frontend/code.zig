//! The changed files of a pull request: one list of files, folders and the
//! lines of the files that are open.
const std = @import("std");
const model = @import("model.zig");
const reader = @import("reader.zig");
const syntax = @import("syntax.zig");
const ui = @import("ui.zig");
const c = ui.c;
const Str = ui.Str;
const Ui = ui.Ui;
const Piece = ui.Piece;
const tok = ui.tok;
const muted = ui.muted;
const font = ui.code_font;
const line_height = 20;
const edge = 16;
const max_segments = 200;
pub const commit_popover = 11;

pub fn draw(u: *Ui) void {
    const r = &u.s.model.pr;
    u.bar(edge, 6);
    u.call(.row, 1, 4, toolbar, {});
    u.divider();
    if (r.tree) {
        u.pad(edge, 6);
        u.call(.row, 2, 0, search, {});
    }
    if (r.files.data == null) {
        u.pad(edge, 14);
        u.call(.row, 3, 0, waiting, {});
        return;
    }
    if (r.files.failed) retry(u, 4);
    const rows = r.layout();
    if (rows.len == 0) {
        u.pad(edge, 14);
        u.call(.row, 5, 0, nothingHere, {});
        return;
    }
    if (u.rc != c.VIVA_OK) return;
    u.rc = c.viva_list(u.s.call, u.ctx, &.{ .size = @sizeOf(c.VivaListArgs), .key = 6, .row_count = @intCast(rows.len), .grow = 1, .row_height = line_height, .row_callback = listRow, .user = u.s });
    // A folder or a file that was pressed changes the rows once the list is done.
    if (u.s.press_row) |index| {
        u.s.press_row = null;
        const row = rows[index];
        if (row.kind == .folder) r.fold(r.folders.items[row.index].dir) else r.toggle(row.file);
        u.redraw();
    }
    if (u.s.press_viewed) |file| {
        u.s.press_viewed = null;
        r.setViewed(file, !r.patches[file].viewed);
        u.redraw();
    }
}
fn waiting(u: *Ui, _: void) void {
    if (u.s.model.pr.files.failed) retry(u, 1) else u.text(u.l.loading, 13, 1, muted);
}
fn nothingHere(u: *Ui, _: void) void {
    u.text(if (u.s.model.pr.fileItems().len == 0) u.l.empty[@backingInt(model.Kind.files)] else u.l.no_match, 13, 1, muted);
}
fn retry(u: *Ui, key: u32) void {
    if (!u.press(key, u.l.part_failed, &.{ ui.glyph(.refresh, 14, ui.red), ui.label(u.l.part_failed, 13, 0, tok(ui.danger)) }, .{})) return;
    u.s.model.pr.files.failed = false;
    u.redraw();
}
fn search(u: *Ui, _: void) void {
    u.flex();
    const state = u.field(1, u.l.filter_files, u.l.filter_files, if (u.s.reset_search) "" else null);
    u.s.reset_search = false;
    if (state.flags & c.VIVA_INPUT_CHANGED == 0) return;
    u.s.model.pr.search(ui.snapshot(state));
    u.redraw();
}
fn toolbar(u: *Ui, _: void) void {
    const s = u.s;
    const m = &s.model;
    const r = &m.pr;
    const width = s.root().width;
    const sha = r.commit();
    const commits = if (m.detail) |d| d.value.commits else &.{};
    const name = if (sha.len == 0) u.l.all_commits else u.memory().dupe(u8, sha[0..7]) catch "";
    if (u.press(1, name, &.{ .{ .text = name, .font = 13, .weight = ui.medium, .color = tok(ui.fg), .mono = sha.len != 0 }, ui.glyph(.down, 13, tok(muted)) }, .{ .pad = 8 }) and commits.len != 0) {
        s.commit_open = !s.commit_open;
        u.redraw();
    }
    if (s.commit_open and u.popover(commit_popover, 1, .{ .width = 380, .padding = 5, .start = true }, commitMenu)) {
        s.commit_open = false;
        u.redraw();
    }
    const files = r.fileItems().len;
    if (r.files.data != null and width >= 430) {
        const count = u.fmt("{d}{s} · {d} / {d} {s}", .{ files, if (files == 1) u.l.one_file else u.l.many_files, r.viewedCount(), files, u.l.viewed });
        u.line(count, &.{ui.label(count, 12.5, 0, tok(muted))}, .{ .pad = 6 });
    }
    u.spacer();
    if (toggle(u, 2, .pilcrow, u.l.blanks, r.blanks)) r.blanks = !r.blanks;
    u.pad(2, 2);
    u.style(.{ .mask = c.VIVA_STYLE_BACKGROUND | c.VIVA_STYLE_RADIUS, .background = tok(c.VIVA_COLOR_MUTED), .radius = 8 });
    u.call(.row, 3, 0, layoutSwitch, {});
    // Scrolling sideways needs events that a process of its own does not get.
    if (!s.root().apart and toggle(u, 4, .wrap, u.l.wrap_lines, r.wrap)) {
        r.wrap = !r.wrap;
        r.shift = 0;
    }
    const open = r.anyOpen();
    if (toggle(u, 5, if (open) .fold else .unfold, if (open) u.l.collapse_all else u.l.expand_all, false)) r.openAll(!open);
    if (toggle(u, 6, .flask, u.l.hide_tests, r.hide_tests)) {
        r.hide_tests = !r.hide_tests;
        r.rows_ready = false;
    }
    if (toggle(u, 7, .tree, u.l.show_tree, r.tree)) {
        r.tree = !r.tree;
        r.search("");
        s.reset_search = true;
        r.rows_ready = false;
    }
}
fn toggle(u: *Ui, key: u32, icon: ui.Icon, name: Str, on: bool) bool {
    const hit = u.tool(key, icon, name, .{ .named = false, .border = false, .on = on, .color = if (on) null else tok(muted) });
    if (hit) u.redraw();
    return hit;
}
fn layoutSwitch(u: *Ui, _: void) void {
    const r = &u.s.model.pr;
    for ([_]bool{ false, true }, [_]ui.Icon{ .rows, .columns }, [_]Str{ u.l.unified, u.l.side_by_side }, 1..) |split, icon, name, key| {
        const on = r.split == split;
        if (u.press(@intCast(key), name, &.{ui.glyph(icon, 14, tok(if (on) ui.fg else muted))}, .{ .height = 24, .width = 30, .pad = 0, .center = true, .radius = 6, .border = on, .back = if (on) tok(c.VIVA_COLOR_BACKGROUND) else null, .tip = name }) and !on) {
            r.split = split;
            r.rows_ready = false;
            u.redraw();
        }
    }
}
fn commitMenu(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) ui.Status {
    var u = Ui.init(ctx, raw);
    const m = &u.s.model;
    const commits = if (m.detail) |d| d.value.commits else return u.rc;
    u.layout(.{ .mask = c.VIVA_LAYOUT_HEIGHT, .height = @as(f32, @floatFromInt(@min(commits.len + 1, 10))) * 30 });
    if (u.rc != c.VIVA_OK) return u.rc;
    return c.viva_list(u.s.call, ctx, &.{ .size = @sizeOf(c.VivaListArgs), .key = 1, .row_count = @intCast(commits.len + 1), .row_height = 30, .row_callback = commitRow, .user = u.s });
}
fn commitRow(ctx: c.VivaCtx, raw: ?*anyopaque, index: u32, _: u32) callconv(.c) ui.Status {
    var u = Ui.init(ctx, raw);
    const m = &u.s.model;
    const commits = m.detail.?.value.commits;
    // The newest is what one looks for.
    const oid: Str = if (index == 0) "" else commits[commits.len - index].oid;
    const name = if (index == 0) u.l.all_commits else firstLine(commits[commits.len - index].message);
    const on = std.mem.eql(u8, oid, m.pr.commit());
    const pieces = u.list(Piece, &.{ .{ .text = name, .font = 13, .color = tok(ui.fg), .shrink = 1 }, ui.fill, ui.code(oid[0..@min(oid.len, 7)], 11.5, tok(muted)), if (on) ui.glyph(.check, 14, tok(ui.fg)) else ui.gap(14) });
    u.fillRow(.{ .mask = c.VIVA_LAYOUT_HEIGHT, .height = 30 });
    if (u.canvas(1, name, &.{.{ .left = 8, .right = 8, .pieces = pieces }}, .{ .radius = 6 }) and (oid.len == 40 or index == 0)) {
        u.s.commit_open = false;
        u.s.pick_commit = index;
        u.redraw();
    }
    return u.rc;
}
pub fn firstLine(text: Str) Str {
    return text[0 .. std.mem.indexOfScalar(u8, text, '\n') orelse text.len];
}

fn listRow(ctx: c.VivaCtx, raw: ?*anyopaque, index: u32, _: u32) callconv(.c) ui.Status {
    var u = Ui.init(ctx, raw);
    const r = &u.s.model.pr;
    u.s.top_row = @min(u.s.top_row, index);
    if (index >= r.rows.items.len) return c.VIVA_ERR_INVALID_ARG;
    const row = r.rows.items[index];
    switch (row.kind) {
        .folder => folderRow(&u, index, row),
        .file => {
            u.fillRow(.{ .mask = c.VIVA_LAYOUT_HEIGHT | c.VIVA_LAYOUT_ITEMS | c.VIVA_LAYOUT_PAD_RIGHT, .height = 32, .items = c.VIVA_ALIGN_CENTER, .pad_right = edge });
            u.call(.row, 1, 2, fileRow, .{ index, row });
        },
        .line, .pair => lineRow(&u, row),
        .message => {
            u.pad(edge + 24, 6);
            u.call(.row, 1, 0, messageRow, row);
        },
        .end => {
            u.layout(.{ .mask = c.VIVA_LAYOUT_HEIGHT, .height = 10 });
            if (u.rc == c.VIVA_OK) u.rc = c.viva_row(u.s.call, ctx, 1, 0, 0, ui.emptyBox, u.s);
        },
    }
    return u.rc;
}
fn indent(depth: u8) f32 {
    return edge - 6 + @as(f32, @floatFromInt(depth)) * 16;
}
fn folderRow(u: *Ui, index: u32, row: reader.Row) void {
    const r = &u.s.model.pr;
    const folder = r.folders.items[row.index];
    u.fillRow(.{ .mask = c.VIVA_LAYOUT_HEIGHT, .height = 28 });
    const pieces = u.list(Piece, &.{ ui.glyph(if (r.query_len == 0 and r.isFolded(folder.dir)) .right else .down, 13, tok(muted)), ui.gap(4), ui.glyph(.folder, 14, tok(muted)), .{ .text = folder.label, .font = 13, .color = tok(muted), .shrink = 1 } });
    if (u.canvas(1, folder.dir, &.{.{ .left = indent(row.depth) + 6, .right = edge, .pieces = pieces }}, .{ .radius = 0 })) u.s.press_row = index;
}
fn fileIcon(state: Str) Piece {
    if (ui.eq(state, "added")) return ui.glyph(.added, 16, ui.green);
    if (ui.eq(state, "removed")) return ui.glyph(.removed, 16, ui.red);
    if (ui.eq(state, "renamed") or ui.eq(state, "copied")) return ui.glyph(.renamed, 16, ui.purple);
    return ui.glyph(.modified, 16, ui.blue);
}
fn fileRow(u: *Ui, value: struct { u32, reader.Row }) void {
    const index, const row = value;
    const m = &u.s.model;
    const r = &m.pr;
    const it = r.fileItems()[row.file];
    const p = &r.patches[row.file];
    const narrow = u.s.root().width < 520;
    const path = if (r.tree) it.title[if (std.mem.lastIndexOfScalar(u8, it.title, '/')) |i| i + 1 else 0..] else it.title;
    var icon = fileIcon(it.state);
    icon.space = 7;
    if (u.press(1, it.title, &.{
        ui.glyph(if (p.open) .down else .right, 13, tok(muted)),
        ui.gap(6),
        icon,
        .{ .text = path, .font = 13, .color = tok(if (p.viewed) muted else ui.fg), .shrink = 1 },
        if (it.oldPath.len == 0) ui.gap(0) else .{ .text = u.fmt("← {s}", .{it.oldPath}), .font = 12, .shrink = 3 },
    }, .{ .height = 32, .grow = true, .pad = indent(row.depth) + 4, .radius = 0, .variant = c.VIVA_BUTTON_LINK })) u.s.press_row = index;
    if (p.open and !narrow) {
        if (r.sha_len == 0 and !ui.eq(it.state, "removed") and small(u, 2, .out, u.l.open_file)) m.openFile(it.title, firstChange(p));
        if (p.state == .ready and p.lines.len != 0 and small(u, 3, .columns, u.l.open_diff)) m.showDiff(it.title, p.data.?.value.body, m.editor_number);
    }
    const counts = ui.changes(u, it.additions, it.deletions, 12);
    u.line(u.fmt("{s} {s}", .{ counts[0].text, counts[1].text }), &counts, .{ .pad = 6 });
    const tick = u.fmt("{s}: {s}", .{ u.l.viewed, it.title });
    const box = ui.glyph(if (p.viewed) .checked else .box, 16, if (p.viewed) ui.main else ui.frame);
    if (u.press(4, tick, if (narrow) &.{box} else &.{ box, ui.label(u.l.viewed, 12.5, 0, tok(muted)) }, .{ .pad = 5, .height = 26 })) u.s.press_viewed = row.file;
}
fn firstChange(p: *const reader.Patch) i64 {
    for (p.lines) |line| if (line.kind == .added) return line.new;
    return 1;
}
fn small(u: *Ui, key: u32, icon: ui.Icon, name: Str) bool {
    return u.press(key, name, &.{ui.glyph(icon, 14, tok(muted))}, .{ .height = 24, .width = 24, .pad = 0, .center = true, .radius = 5, .tip = name });
}
fn messageRow(u: *Ui, row: reader.Row) void {
    const m = &u.s.model;
    const p = &m.pr.patches[row.file];
    switch (p.state) {
        .none, .loading => u.text(u.l.loading, 12.5, 1, muted),
        .ready => u.text(u.l.no_patch, 12.5, 1, muted),
        .outdated => if (u.press(1, u.l.patch_outdated, &.{ ui.glyph(.refresh, 14, tok(muted)), ui.label(u.l.patch_outdated, 12.5, 0, tok(muted)) }, .{ .pad = 0 })) {
            m.refresh();
            u.redraw();
        },
        .failed => if (u.press(2, u.l.patch_failed, &.{ ui.glyph(.refresh, 14, ui.red), ui.label(u.l.patch_failed, 12.5, 0, ui.red) }, .{ .pad = 0 })) {
            m.pr.retry(m, row.file);
            u.redraw();
        },
    }
}

// What is painted of one line: its text cut to the width, with its colors.
const Segment = struct { text: Str, runs: []const c.VivaTextRun };
const Side = struct { line: ?reader.Line = null, number: Str = "", segments: []const Segment = &.{} };
const LineArt = struct { s: *ui.Instance, sides: []const Side, gutter: f32, cell: f32 };

fn lineRow(u: *Ui, row: reader.Row) void {
    const r = &u.s.model.pr;
    const p = &r.patches[row.file];
    const path = r.fileItems()[row.file].title;
    const root = u.s.root();
    const cell = font * root.cell;
    const width = @max(root.width, 200);
    const last = if (p.lines.len == 0) 1 else @max(p.lines[p.lines.len - 1].old, p.lines[p.lines.len - 1].new, 999);
    const digits: f32 = if (last < 1000) 3 else if (last < 10000) 4 else if (last < 100000) 5 else 7;
    const gutter = edge + digits * cell + 14;
    var sides: [2]Side = .{ .{}, .{} };
    var names: [2]Str = .{ "", "" };
    var lines: [2]?u32 = .{ row.index, null };
    var count: usize = 1;
    if (row.kind == .pair) {
        const pair = p.pairs[row.index];
        lines = .{ pair.left, pair.right };
        // A heading goes over both sides.
        if (pair.left != pair.right or p.lines[pair.left.?].kind == .context) count = 2;
    }
    const room = width / @as(f32, @floatFromInt(count)) - gutter - 12;
    const cap: u32 = @intFromFloat(@max(20, @floor(room / cell)));
    var tall: usize = 1;
    for (sides[0..count], lines[0..count], names[0..count], 0..) |*side, index, *name, i| {
        const line = p.lines[index orelse continue];
        side.line = line;
        const shown = if (line.kind == .removed or (count == 2 and i == 0)) line.old else line.new;
        if (shown != 0) side.number = u.fmt("{d}", .{shown});
        side.segments = segments(u, line, path, cap);
        name.* = line.text;
        tall = @max(tall, side.segments.len);
    }
    const art = u.keep(LineArt{ .s = u.s, .sides = u.list(Side, sides[0..count]), .gutter = gutter, .cell = cell });
    const height = @as(f32, @floatFromInt(tall)) * line_height;
    if (u.rc != c.VIVA_OK) return;
    u.fillRow(.{ .mask = c.VIVA_LAYOUT_HEIGHT | c.VIVA_LAYOUT_CLIP, .height = height, .clip = 1 });
    if (u.rc == c.VIVA_OK) u.rc = c.viva_draw(u.s.call, u.ctx, &.{ .size = @sizeOf(c.VivaDrawArgs), .on_paint = paintLine, .user = @ptrCast(art), .owner = u.s.model.owner, .generation = u.s.generation });
    const name = if (names[1].len == 0) names[0] else if (names[0].len == 0 or ui.eq(names[0], names[1])) names[1] else u.fmt("{s}\n{s}", .{ names[0], names[1] });
    if (wraps(u)) return u.textColor(if (name.len == 0) " " else name, 12, 0, 1, ui.nothing);
    if (u.rc != c.VIVA_OK) return;
    const label = ui.str(if (name.len == 0) " " else name[0..@min(name.len, 512)]);
    const caption = if (std.unicode.utf8ValidateSlice(label.data[0..label.len])) label else ui.str(" ");
    u.rc = c.viva_control(u.s.call, u.ctx, &.{ .size = @sizeOf(c.VivaControlArgs), .key = 1, .label = &caption, .on_scroll = sideways, .scroll_user = u.s, .owner = u.s.model.owner, .generation = u.s.generation }, null);
}
fn wraps(u: *Ui) bool {
    return u.s.model.pr.wrap or u.s.root().apart;
}
fn sideways(owner: u64, generation: u64, event: [*c]const c.VivaScrollEvent, raw: ?*anyopaque) callconv(.c) i32 {
    const s = ui.Instance.from(raw);
    const e = event.*;
    if (@abs(e.delta_x) <= @abs(e.delta_y)) return 0;
    const r = &s.model.pr;
    const end: f32 = @floatFromInt(r.widest());
    const next = std.math.clamp(r.shift + e.delta_x / (font * s.root().cell), 0, @max(0, end - 20));
    if (next != r.shift) {
        r.shift = next;
        _ = c.viva_request_redraw(s.call, owner, generation);
    }
    return 1;
}
fn inkOf(kind: syntax.Kind, dark: bool) ui.Color {
    return switch (kind) {
        .plain => tok(ui.fg),
        .keyword => if (dark) ui.rgba(255, 123, 114, 255) else ui.rgba(207, 34, 46, 255),
        .string => if (dark) ui.rgba(165, 214, 255, 255) else ui.rgba(10, 48, 105, 255),
        .comment => if (dark) ui.rgba(139, 148, 158, 255) else ui.rgba(110, 119, 129, 255),
        .number => if (dark) ui.rgba(121, 192, 255, 255) else ui.rgba(5, 80, 174, 255),
        .call => if (dark) ui.rgba(210, 168, 255, 255) else ui.rgba(130, 80, 223, 255),
    };
}
// Cuts a line into pieces of at most `cap` cells, or takes the visible part of
// one that is not wrapped.
fn segments(u: *Ui, line: reader.Line, path: Str, cap: u32) []const Segment {
    const a = u.memory();
    const r = &u.s.model.pr;
    const plain = line.kind == .hunk or line.kind == .note;
    var buf: [256]syntax.Span = undefined;
    const spans: []const syntax.Span = if (plain) &.{.{ .len = line.text.len, .kind = .comment }} else syntax.spans(line.text, path, &buf);
    const wrap = wraps(u);
    const skip: u32 = if (wrap or plain) 0 else @intFromFloat(r.shift);
    var out: std.ArrayList(Segment) = .empty;
    var text: std.ArrayList(u8) = .empty;
    var runs: std.ArrayList(c.VivaTextRun) = .empty;
    var column: u32 = 0;
    var used: u32 = 0;
    var at: usize = 0;
    var span: usize = 0;
    var span_end: usize = if (spans.len == 0) 0 else spans[0].len;
    while (at < line.text.len) {
        while (at >= span_end and span + 1 < spans.len) {
            span += 1;
            span_end += spans[span].len;
        }
        const len = @min(std.unicode.utf8ByteSequenceLength(line.text[at]) catch 1, line.text.len - at);
        var bytes: Str = line.text[at..][0..len];
        const cells = reader.cellsOf(std.unicode.utf8Decode(bytes) catch ' ');
        at += len;
        used += cells;
        if (used <= skip) continue;
        if (column + cells > cap) {
            if (!wrap or plain or out.items.len + 1 == max_segments) break;
            out.append(a, .{ .text = text.items, .runs = runs.items }) catch return &.{};
            text = .empty;
            runs = .empty;
            column = 0;
        }
        const blank = r.blanks and bytes[0] == ' ' and !plain;
        if (blank) bytes = "·";
        const color = if (blank) tok(c.VIVA_COLOR_BORDER) else inkOf(spans[span].kind, u.s.dark);
        const same = if (runs.items.len == 0) false else std.meta.eql(runs.items[runs.items.len - 1].color, color);
        if (same or runs.items.len == 64) {
            const run = &runs.items[runs.items.len - 1];
            run.bytes += @intCast(bytes.len);
            run.cells += @intCast(cells);
        } else runs.append(a, .{ .column = @intCast(column), .bytes = @intCast(bytes.len), .cells = @intCast(cells), .flags = 0, .color = color }) catch return &.{};
        text.appendSlice(a, bytes) catch return &.{};
        column += cells;
    }
    if (text.items.len != 0) out.append(a, .{ .text = text.items, .runs = runs.items }) catch return &.{};
    return out.items;
}
fn paintLine(ctx: c.VivaCtx, _: u64, _: u64, info: [*c]const c.VivaPaintInfo, raw: ?*anyopaque) callconv(.c) ui.Status {
    const art: *const LineArt = @ptrCast(@alignCast(raw orelse return c.VIVA_ERR_INVALID_ARG));
    var p = ui.Pen{ .s = art.s, .ctx = ctx };
    const width = info.*.width / @as(f32, @floatFromInt(art.sides.len));
    const height = info.*.height;
    for (art.sides, 0..) |*side, i| {
        const x = width * @as(f32, @floatFromInt(i));
        const line = side.line orelse {
            p.rect(x, 0, width, height, 0, ui.rgba(128, 128, 128, 14));
            continue;
        };
        const color: ?ui.Color = switch (line.kind) {
            .added => ui.rgba(46, 160, 67, 255),
            .removed => ui.rgba(248, 81, 73, 255),
            .hunk => ui.rgba(84, 130, 246, 255),
            .context, .note => null,
        };
        if (color) |col| {
            p.rect(x, 0, width, height, 0, ui.withAlpha(col, if (line.kind == .hunk) 18 else 30));
            if (line.kind != .hunk) {
                p.rect(x, 0, art.gutter - 6, height, 0, ui.withAlpha(col, 24));
                p.rect(x, 0, 3, height, 0, col);
            }
        }
        const number = @as(f32, @floatFromInt(side.number.len)) * art.cell;
        p.text(side.number, x + art.gutter - 14 - number, 0, number, line_height, font, 0, true, if (color != null and line.kind != .hunk) color.? else tok(muted));
        for (side.segments, 0..) |segment, k| {
            p.runs(segment.text, segment.runs, x + art.gutter, line_height * @as(f32, @floatFromInt(k)), width - art.gutter, line_height, font, tok(ui.fg));
        }
    }
    if (art.sides.len == 2) p.rect(width, 0, 1, height, 0, tok(c.VIVA_COLOR_BORDER));
    return p.rc;
}
