//! Draws what people wrote on GitHub: descriptions, comments and reviews.
const std = @import("std");
const md = @import("markdown.zig");
const ui = @import("ui.zig");
const c = ui.c;
const Str = ui.Str;
const Ui = ui.Ui;
// Each cell is a Markdown view and a surface has 256 of them. Larger tables
// use the one of Viva.
const max_cells = 90;

const Text = struct { source: Str, repo: Str, font: f32 };
/// draw lays a text out in the next place of the current container.
pub fn draw(u: *Ui, key: u32, source: Str, repo: Str, font: f32) void {
    u.call(.column, key, 10, body, Text{ .source = source, .repo = repo, .font = font });
}
fn body(u: *Ui, text: Text) void {
    const blocks = md.split(u.memory(), text.source, text.repo) catch return;
    const pitch = @round(text.font * 1.65);
    var cells: usize = 0;
    for (blocks, 1..) |part, i| {
        const key: u32 = @intCast(i);
        switch (part) {
            .heading => |source| {
                u.layout(.{ .mask = c.VIVA_LAYOUT_PAD_TOP, .pad_top = if (i == 1) 0 else 9 });
                u.call(.column, key, 0, heading, Text{ .source = source, .repo = "", .font = text.font });
            },
            .text => |source| u.rich(key, source, text.font, pitch),
            .code => |code| u.call(.column, key, 0, codeBox, .{ code, text.font }),
            .table => |table| {
                cells += table.cells.len;
                if (cells > max_cells) u.rich(key, table.source, text.font, pitch) else u.call(.column, key, 0, tableBox, .{ table, text.font });
            },
        }
    }
}
fn heading(u: *Ui, text: Text) void {
    u.rich(1, text.source, text.font, @round(text.font * 1.5));
}
fn copyButton(u: *Ui, key: u32, name: Str, value: Str) void {
    if (u.press(key, name, &.{ui.glyph(.copy, 13, ui.tok(ui.muted))}, .{ .height = 22, .width = 22, .pad = 0, .center = true, .radius = 5, .tip = name })) u.copy(value);
}
fn codeBox(u: *Ui, value: struct { md.Code, f32 }) void {
    u.rich(1, value[0].source, value[1], @round(value[1] * 1.5));
    u.layout(.{ .mask = c.VIVA_LAYOUT_PAD_TOP | c.VIVA_LAYOUT_JUSTIFY, .pad_top = 4, .justify = c.VIVA_ALIGN_END });
    u.call(.row, 2, 0, codeCopy, value[0].text);
}
fn codeCopy(u: *Ui, text: Str) void {
    copyButton(u, 1, u.l.copy_code, text);
}
const Row = struct { table: md.Table, row: usize, font: f32, weights: []const f32 };
fn tableBox(u: *Ui, value: struct { md.Table, f32 }) void {
    const table, const font = value;
    const weights = u.memory().alloc(f32, table.columns) catch return;
    @memset(weights, 0);
    for (table.cells, 0..) |cell, i| weights[i % table.columns] = @max(weights[i % table.columns], @as(f32, @floatFromInt(md.plain(cell))));
    // A long column gets more room, but never all that it asks for.
    for (weights) |*weight| weight.* = @sqrt(std.math.clamp(weight.*, 6, 220));
    for (0..table.cells.len / table.columns) |row| {
        u.layout(.{ .mask = c.VIVA_LAYOUT_PAD_TOP | c.VIVA_LAYOUT_PAD_BOTTOM | c.VIVA_LAYOUT_ITEMS, .pad_top = 9, .pad_bottom = 9, .items = c.VIVA_ALIGN_START });
        u.box(.{ .s = u.s, .strips = &.{}, .line = true });
        u.call(.row, @intCast(row + 1), 24, tableRow, Row{ .table = table, .row = row, .font = font, .weights = weights });
    }
    u.layout(.{ .mask = c.VIVA_LAYOUT_PAD_TOP | c.VIVA_LAYOUT_JUSTIFY, .pad_top = 4, .justify = c.VIVA_ALIGN_END });
    u.call(.row, 0xffff, 0, tableCopy, table.source);
}
fn tableCopy(u: *Ui, source: Str) void {
    copyButton(u, 1, u.l.copy_table, source);
}
fn tableRow(u: *Ui, row: Row) void {
    for (row.table.cells[row.row * row.table.columns ..][0..row.table.columns], row.weights, 1..) |cell, weight, key| {
        u.layout(.{ .mask = c.VIVA_LAYOUT_BASIS | c.VIVA_LAYOUT_GROW | c.VIVA_LAYOUT_SHRINK | c.VIVA_LAYOUT_MIN_WIDTH, .grow = weight, .shrink = 1 });
        u.call(.column, @intCast(key), 0, tableCell, .{ cell, row.font, row.row == 0 });
    }
}
fn tableCell(u: *Ui, value: struct { Str, f32, bool }) void {
    const cell, const font, const head = value;
    if (cell.len == 0) return;
    const marked = head and std.mem.indexOf(u8, cell, "**") == null;
    u.rich(1, if (marked) u.fmt("**{s}**", .{cell}) else cell, font, @round(font * 1.65));
}
