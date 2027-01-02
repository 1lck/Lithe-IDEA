//! Building blocks of the panel: one wrapper over the Viva calls, and controls
//! that draw themselves from a few pieces of text and icons.
const std = @import("std");
const model = @import("model.zig");
const tr = @import("i18n.zig");
const icons = @import("icons.zig");
pub const colors = @import("colors");
pub const c = model.c;
pub const Str = model.Str;
pub const Icon = icons.Icon;
pub const Instance = model.Instance;
pub const Status = c.VivaStatus;
pub const Color = c.VivaColor;
pub const muted = c.VIVA_COLOR_MUTED_FOREGROUND;
pub const fg = c.VIVA_COLOR_FOREGROUND;
pub const ghost = c.VIVA_BUTTON_GHOST;
pub const primary = c.VIVA_BUTTON_PRIMARY;
pub const secondary = c.VIVA_BUTTON_SECONDARY;
pub const danger = c.VIVA_COLOR_DANGER;
/// code_font is the size of the lines of a file.
pub const code_font = 12;
pub const medium = 0.15;
pub const semibold = 0.23;

pub fn rgba(r: u8, g: u8, b: u8, a: u8) Color {
    return .{ .r = r, .g = g, .b = b, .a = a, .token = c.VIVA_COLOR_LITERAL };
}
pub fn tok(token: u32) Color {
    return .{ .r = 0, .g = 0, .b = 0, .a = 255, .token = token };
}
pub fn withAlpha(col: Color, a: u8) Color {
    if (col.token != c.VIVA_COLOR_LITERAL and col.token < first_ink) return tok(c.VIVA_COLOR_HOVER);
    var out = col;
    out.a = a;
    return out;
}
pub const nothing = rgba(0, 0, 0, 0);
// Colors with a light and a dark variant, looked up when they are used.
const first_ink = 1000;
pub const red = tok(first_ink);
pub const green = tok(first_ink + 1);
pub const amber = tok(first_ink + 2);
pub const blue = tok(first_ink + 3);
pub const purple = tok(first_ink + 4);
/// main is the surface of the button that matters most.
pub const main = tok(first_ink + 5);
/// faint is quieter than muted, for headings and what comes second.
pub const faint = tok(first_ink + 6);
/// frame is the outline of a checkbox.
pub const frame = tok(first_ink + 7);
const inks = [_][2]Color{
    .{ rgba(232, 32, 44, 255), rgba(255, 100, 103, 255) },
    .{ rgba(0, 122, 85, 255), rgba(0, 200, 140, 255) },
    .{ rgba(187, 77, 0, 255), rgba(245, 170, 40, 255) },
    .{ rgba(66, 93, 177, 255), rgba(130, 155, 240, 255) },
    .{ rgba(130, 80, 223, 255), rgba(171, 125, 248, 255) },
    .{ rgba(25, 78, 216, 255), rgba(43, 91, 230, 255) },
    .{ rgba(140, 140, 148, 255), rgba(125, 125, 133, 255) },
    .{ rgba(205, 205, 210, 255), rgba(85, 85, 92, 255) },
};
fn ink(s: *const Instance, color: Color) Color {
    if (color.token < first_ink) return color;
    var out = inks[color.token - first_ink][@intFromBool(s.dark)];
    out.a = color.a;
    return out;
}

pub fn str(value: Str) c.VivaStr {
    return .{ .data = value.ptr, .len = @intCast(value.len) };
}
pub fn snapshot(input: c.VivaInputState) Str {
    return if (input.value.len == 0) "" else input.value.data[0..input.value.len];
}
pub fn eq(a: Str, b: Str) bool {
    return std.mem.eql(u8, a, b);
}
pub fn any(value: Str, names: []const Str) bool {
    for (names) |name| if (std.ascii.eqlIgnoreCase(value, name)) return true;
    return false;
}
// A pull request that can still be reviewed, checked out or merged.
pub fn live(state: Str) bool {
    return eq(state, "open") or eq(state, "draft");
}
pub fn stateColor(value: Str) Color {
    if (any(value, &.{ "failure", "error", "timed_out", "action_required", "startup_failure", "removed", "closed" })) return red;
    if (any(value, &.{ "open", "success", "added", "available" })) return green;
    if (model.isRunning(value)) return amber;
    if (any(value, &.{"merged"})) return purple;
    return tok(muted);
}
pub fn stateIcon(state: Str, pull: bool) Icon {
    if (!pull) return .issue;
    return if (eq(state, "draft")) .draft else if (eq(state, "merged")) .merged else if (eq(state, "closed")) .closed else .pull;
}

/// Piece is one part of a line that a control draws.
pub const Piece = struct {
    kind: enum { text, icon, avatar, gap, fill, rule } = .text,
    text: Str = "",
    font: f32 = 12,
    weight: f32 = 0,
    mono: bool = false,
    color: Color = tok(muted),
    // While the pointer is over the control.
    hot: ?Color = null,
    icon: Icon = .pull,
    size: f32 = 14,
    image: u64 = 0,
    // How much of a lack of space it takes, and the least it keeps.
    shrink: f32 = 0,
    min: f32 = 0,
    chip: ?Color = null,
    // Left out, the last one first, when not even the least of all fits.
    optional: bool = false,
    space: f32 = 6,
};
pub fn gap(size: f32) Piece {
    return .{ .kind = .gap, .size = size, .space = 0 };
}
pub const fill = Piece{ .kind = .fill, .space = 0 };
/// rule is a hairline through the room that is left.
pub const rule = Piece{ .kind = .rule };
pub fn glyph(icon: Icon, size: f32, color: Color) Piece {
    return .{ .kind = .icon, .icon = icon, .size = size, .color = color };
}
pub fn label(text: Str, font: f32, weight: f32, color: Color) Piece {
    return .{ .text = text, .font = font, .weight = weight, .color = color };
}
pub fn code(text: Str, font: f32, color: Color) Piece {
    return .{ .text = text, .font = font, .mono = true, .color = color };
}
/// Strip is one line of a control.
pub const Strip = struct { y: f32 = 0, height: f32 = 0, left: f32 = 0, right: f32 = 0, center: bool = false, pieces: []const Piece };
pub const Art = struct {
    s: *Instance,
    strips: []const Strip,
    // A hairline along the bottom.
    line: bool = false,
    fill: ?Color = null,
    // What the control itself has behind its pieces.
    under: ?Color = null,
    radius: f32 = 0,
};
/// Pen draws inside one paint callback.
pub const Pen = struct {
    s: *Instance,
    ctx: c.VivaCtx,
    rc: Status = c.VIVA_OK,
    // What lies behind what is drawn. An image cannot be cut to a circle, so
    // its corners are painted over.
    back: Color = tok(c.VIVA_COLOR_BACKGROUND),
    over: ?Color = null,

    pub fn width(p: *Pen, value: Str, font: f32, weight: f32, mono: bool) f32 {
        if (value.len == 0) return 0;
        if (p.s.root().apart) return guess(p.s, value, font, weight, mono);
        if (mono) return p.cell(font) * @as(f32, @floatFromInt(@import("reader.zig").cellCount(value)));
        const content = str(value);
        var out: f32 = 0;
        _ = c.viva_text_width(p.s.call, p.ctx, &.{ .size = @sizeOf(c.VivaTextWidthArgs), .text = &content, .style = .{ .font_size = font, .weight = weight } }, &out);
        return out;
    }
    /// cell is how far apart the characters of fixed-pitch text are painted.
    fn cell(p: *Pen, font: f32) f32 {
        if (p.s.root().apart) return p.s.root().cell * font;
        var out = c.VivaMonoCellSize{ .size = @sizeOf(c.VivaMonoCellSize) };
        _ = c.viva_mono_cell_size(p.s.call, p.ctx, &.{ .size = @sizeOf(c.VivaMonoCellArgs), .mono_face = c.VIVA_MONO_SYSTEM, .font_size = font }, &out);
        return out.width;
    }
    pub fn rect(p: *Pen, x: f32, y: f32, w: f32, h: f32, radius: f32, color: Color) void {
        if (p.rc != c.VIVA_OK or w <= 0 or h <= 0) return;
        p.rc = c.viva_paint_rounded(p.s.call, p.ctx, &.{ .size = @sizeOf(c.VivaPaintRoundedArgs), .x = x, .y = y, .width = w, .height = h, .radius = radius, .color = ink(p.s, color) });
    }
    pub fn text(p: *Pen, value: Str, x: f32, y: f32, w: f32, h: f32, font: f32, weight: f32, mono: bool, color: Color) void {
        if (p.rc != c.VIVA_OK or value.len == 0 or w <= 0) return;
        const content = str(value);
        if (!mono) {
            p.rc = c.viva_paint_text(p.s.call, p.ctx, &.{ .size = @sizeOf(c.VivaPaintTextArgs), .@"align" = c.VIVA_ALIGN_START, .x = x, .y = y, .width = w + 1, .height = h, .font_size = font, .weight = weight, .text = &content, .color = ink(p.s, color) });
            return;
        }
        const run = c.VivaTextRun{ .column = 0, .bytes = @intCast(value.len), .cells = @intCast(@import("reader.zig").cellCount(value)), .flags = 0, .weight = weight, .color = ink(p.s, color) };
        p.runs(value, &.{run}, x, y, w + 1, h, font, color);
    }
    pub fn runs(p: *Pen, value: Str, list: []const c.VivaTextRun, x: f32, y: f32, w: f32, h: f32, font: f32, color: Color) void {
        if (p.rc != c.VIVA_OK or value.len == 0) return;
        if (p.s.root().apart) return p.words(value, list, x, y, w, h, font);
        const content = str(value);
        p.rc = c.viva_paint_text_runs(p.s.call, p.ctx, &.{ .size = @sizeOf(c.VivaPaintTextRunsArgs), .flags = c.VIVA_TEXT_MONO, .mono_face = c.VIVA_MONO_SYSTEM, .run_count = @intCast(list.len), .text = &content, .runs = list.ptr, .x = x, .y = y, .width = w, .height = h, .font_size = font, .color = ink(p.s, color) });
    }
    // words puts each word where its first cell would be.
    fn words(p: *Pen, value: Str, list: []const c.VivaTextRun, x: f32, y: f32, w: f32, h: f32, font: f32) void {
        const cells = @import("reader.zig").cellCount;
        const step = p.cell(font);
        var at: usize = 0;
        for (list) |run| {
            const part = value[at..][0..@intCast(run.bytes)];
            at += part.len;
            var left: f32 = x + step * @as(f32, @floatFromInt(run.column));
            var rest = part;
            while (rest.len != 0) {
                const blank = std.mem.indexOfNone(u8, rest, " ") orelse break;
                left += step * @as(f32, @floatFromInt(blank));
                rest = rest[blank..];
                const word = rest[0 .. std.mem.indexOfScalar(u8, rest, ' ') orelse rest.len];
                const room = step * @as(f32, @floatFromInt(cells(word)));
                const size = font * @min(1, room / @max(1, guess(p.s, word, font, run.weight, false)));
                p.text(word, left, y, @min(room, x + w - left) + font, h, size, run.weight, false, run.color);
                left += room;
                rest = rest[word.len..];
            }
        }
    }
    pub fn icon(p: *Pen, which: Icon, x: f32, y: f32, size: f32, color: Color) void {
        p.path(which, x, y, size, nothing, color);
    }
    fn path(p: *Pen, which: Icon, x: f32, y: f32, size: f32, inside: Color, color: Color) void {
        if (p.rc != c.VIVA_OK) return;
        const list = icons.commands(which);
        p.rc = c.viva_paint_path(p.s.call, p.ctx, &.{
            .size = @sizeOf(c.VivaPaintPathArgs),
            .command_count = @intCast(list.len),
            .fill_rule = c.VIVA_PATH_FILL_EVENODD,
            .cap = c.VIVA_CAP_ROUND,
            .join = c.VIVA_JOIN_ROUND,
            .x = x,
            .y = y,
            .width = size,
            .height = size,
            .view_box = 24,
            .view_height = 24,
            .stroke_width = if (which == .hole) 0 else @max(1.1, size / 12),
            .fill = ink(p.s, inside),
            .stroke = ink(p.s, color),
            .commands = list.ptr,
        });
    }
    fn avatar(p: *Pen, piece: *const Piece, x: f32, y: f32) void {
        const size = piece.size;
        if (piece.image != 0) {
            if (p.rc == c.VIVA_OK) p.rc = c.viva_paint_image(p.s.call, p.ctx, &.{ .size = @sizeOf(c.VivaPaintImageArgs), .handle = piece.image, .x = x, .y = y, .width = size, .height = size });
            p.path(.hole, x - 0.4, y - 0.4, size + 0.8, p.back, nothing);
            if (p.over) |color| p.path(.hole, x - 0.4, y - 0.4, size + 0.8, color, nothing);
            return;
        }
        const shades = [_]Color{ blue, green, amber, purple, red };
        p.rect(x, y, size, size, size / 2, shades[std.hash.Wyhash.hash(0, piece.text) % shades.len]);
        if (piece.text.len == 0) return;
        const letter = [1]u8{std.ascii.toUpper(piece.text[0])};
        const font = size * 0.6;
        p.text(&letter, x + (size - p.width(&letter, font, semibold, false)) / 2, y, size, size, font, semibold, false, rgba(255, 255, 255, 255));
    }
    // The longest beginning of a text that fits with an ellipsis after it.
    fn fit(p: *Pen, piece: *const Piece, room: f32, buf: []u8) Str {
        const dots = "…";
        var low: usize = 0;
        var high = @min(piece.text.len, buf.len - dots.len);
        while (low < high) {
            var middle = (low + high + 1) / 2;
            while (middle > low and middle < piece.text.len and piece.text[middle] & 0xc0 == 0x80) middle -= 1;
            if (middle == low) {
                middle = (low + high + 1) / 2;
                while (middle < high and piece.text[middle] & 0xc0 == 0x80) middle += 1;
            }
            @memcpy(buf[0..middle], piece.text[0..middle]);
            @memcpy(buf[middle..][0..dots.len], dots);
            if (p.width(buf[0 .. middle + dots.len], piece.font, piece.weight, piece.mono) <= room) low = middle else {
                high = middle - 1;
                while (high > low and high < piece.text.len and piece.text[high] & 0xc0 == 0x80) high -= 1;
            }
        }
        if (low == 0 and room < piece.font) return "";
        const kept = std.mem.trimEnd(u8, piece.text[0..low], " ").len;
        @memcpy(buf[0..kept], piece.text[0..kept]);
        @memcpy(buf[kept..][0..dots.len], dots);
        return buf[0 .. kept + dots.len];
    }
    pub fn strip(p: *Pen, line: *const Strip, total: f32, hot: bool, off: bool) void {
        const max = 24;
        var natural: [max]f32 = @splat(0);
        var sizes: [max]f32 = @splat(0);
        const pieces = line.pieces[0..@min(line.pieces.len, max)];
        const room = total - line.left - line.right;
        var used: f32 = 0;
        var fills: f32 = 0;
        for (pieces, 0..) |*piece, i| {
            natural[i] = switch (piece.kind) {
                .text => p.width(piece.text, piece.font, piece.weight, piece.mono) + @as(f32, if (piece.chip != null and piece.text.len != 0) 12 else 0),
                .icon, .avatar, .gap => piece.size,
                .fill, .rule => 0,
            };
            if (piece.kind == .fill or piece.kind == .rule) fills += 1;
            sizes[i] = natural[i];
            used += natural[i];
            if (natural[i] != 0 and i + 1 < pieces.len) used += piece.space;
        }
        var least: f32 = 0;
        for (pieces, 0..) |*piece, i| if (natural[i] != 0) {
            least += (if (piece.shrink == 0) natural[i] else @min(natural[i], piece.min)) + piece.space;
        };
        var last = pieces.len;
        while (last > 0 and least > room) {
            last -= 1;
            const piece = &pieces[last];
            if (!piece.optional or natural[last] == 0) continue;
            least -= @min(natural[last], piece.min) + piece.space;
            used -= natural[last] + piece.space;
            natural[last] = 0;
            sizes[last] = 0;
        }
        for (0..4) |_| {
            if (used <= room + 0.5) break;
            var sum: f32 = 0;
            for (pieces, 0..) |*piece, i| if (sizes[i] > piece.min) {
                sum += piece.shrink * sizes[i];
            };
            if (sum == 0) break;
            const lack = used - room;
            for (pieces, 0..) |*piece, i| {
                if (sizes[i] <= piece.min or piece.shrink == 0) continue;
                const less = @min(lack * piece.shrink * sizes[i] / sum, sizes[i] - piece.min);
                sizes[i] -= less;
                used -= less;
            }
        }
        const spare = @max(0, room - used);
        var x = line.left + if (line.center and fills == 0) spare / 2 else 0;
        for (pieces, 0..) |*piece, i| {
            const w = sizes[i];
            if (piece.kind == .text and natural[i] == 0) continue;
            const color = if (off) tok(muted) else if (hot) piece.hot orelse piece.color else piece.color;
            switch (piece.kind) {
                .gap => {},
                .fill => x += spare / fills,
                .rule => {
                    p.rect(x + 4, line.y + @floor(line.height / 2), spare / fills - 4, 1, 0, tok(c.VIVA_COLOR_BORDER));
                    x += spare / fills;
                },
                .icon => p.icon(piece.icon, x, line.y + (line.height - piece.size) / 2, piece.size, color),
                .avatar => p.avatar(piece, x, line.y + (line.height - piece.size) / 2),
                .text => {
                    var inset: f32 = 0;
                    if (piece.chip) |back| if (w > 20) {
                        const h = piece.font + 7;
                        p.rect(x, line.y + (line.height - h) / 2, w, h, 5, back);
                        inset = 6;
                    };
                    var buf: [1024]u8 = undefined;
                    const inner = w - 2 * inset;
                    const shown = if (w >= natural[i] - 0.5) piece.text else p.fit(piece, inner, &buf);
                    p.text(shown, x + inset, line.y, inner, line.height, piece.font, piece.weight, piece.mono, color);
                },
            }
            x += w;
            if (natural[i] != 0) x += piece.space;
        }
    }
};
pub fn paintArt(ctx: c.VivaCtx, _: u64, _: u64, info: [*c]const c.VivaPaintInfo, raw: ?*anyopaque) callconv(.c) Status {
    const art: *const Art = @ptrCast(@alignCast(raw orelse return c.VIVA_ERR_INVALID_ARG));
    const i = info.*;
    var p = Pen{ .s = art.s, .ctx = ctx };
    if (art.fill) |color| p.rect(0, 0, i.width, i.height, art.radius, color);
    const off = i.state & c.VIVA_STATE_DISABLED != 0;
    const hot = !off and i.state & (c.VIVA_STATE_HOVERED | c.VIVA_STATE_PRESSED | c.VIVA_STATE_FOCUS_VISIBLE) != 0;
    p.over = if (art.under) |color| color else if (!off and i.state & (c.VIVA_STATE_HOVERED | c.VIVA_STATE_PRESSED) != 0) art.s.root().hover else null;
    for (art.strips) |line| {
        var at = line;
        if (at.height == 0) at.height = i.height;
        p.strip(&at, i.width, hot, off);
    }
    if (art.line) p.rect(0, i.height - 1, i.width, 1, 0, tok(c.VIVA_COLOR_BORDER));
    return p.rc;
}

/// Look is how a control presents itself around what it draws.
pub const Look = struct {
    height: f32 = 28,
    // Measured from the pieces unless it is given or grows.
    width: f32 = 0,
    grow: bool = false,
    pad: f32 = 9,
    variant: u32 = ghost,
    border: bool = false,
    on: bool = false,
    back: ?Color = null,
    radius: f32 = 7,
    center: bool = false,
    tip: Str = "",
    line: bool = false,
};
/// Float is where a child lies on top of another: in the middle of the start
/// of it, or in its lower corner. The stack of Viva cannot be used from here.
pub const Float = struct { corner: bool, x: f32, y: f32 = 0 };
fn Floating(comptime where: Float) type {
    return struct {
        fn place(ctx: c.VivaCtx, _: u64, _: u64, raw_info: [*c]c.VivaLayoutInfo, raw: ?*anyopaque) callconv(.c) Status {
            const call = Instance.from(raw).call;
            const info: *c.VivaLayoutInfo = raw_info;
            if (info.child_count != 2) return c.VIVA_ERR_INVALID_ARG;
            var rc: Status = c.VIVA_OK;
            var size: f32 = 0;
            const wide = info.phase == c.VIVA_LAYOUT_PHASE_MEASURE_WIDTH or info.phase == c.VIVA_LAYOUT_PHASE_PLACE_WIDTH;
            const measuring = info.phase == c.VIVA_LAYOUT_PHASE_MEASURE_WIDTH or info.phase == c.VIVA_LAYOUT_PHASE_MEASURE_HEIGHT;
            if (measuring) return if (wide) c.viva_layout_width(call, ctx, 0, &info.result) else c.viva_layout_height(call, ctx, 0, &info.result);
            rc = if (wide) c.viva_layout_width(call, ctx, 1, &size) else c.viva_layout_height(call, ctx, 1, &size);
            if (rc != c.VIVA_OK) return rc;
            if (wide) {
                const x = if (where.corner) info.width - size - where.x else where.x;
                for ([_]Status{ c.viva_layout_set_width(call, ctx, 0, info.width), c.viva_layout_set_x(call, ctx, 0, info.x), c.viva_layout_set_width(call, ctx, 1, size), c.viva_layout_set_x(call, ctx, 1, info.x + x) }) |one| if (one != c.VIVA_OK) return one;
            } else {
                const y = if (where.corner) info.height - size - where.y else (info.height - size) / 2;
                for ([_]Status{ c.viva_layout_set_height(call, ctx, 0, info.height), c.viva_layout_set_y(call, ctx, 0, info.y), c.viva_layout_set_height(call, ctx, 1, size), c.viva_layout_set_y(call, ctx, 1, info.y + y) }) |one| if (one != c.VIVA_OK) return one;
            }
            return c.VIVA_OK;
        }
    };
}
// Keep layout failures visible to the Viva host. Don't issue more operations
// after the first rejected declaration in a scope.
pub const Ui = struct {
    s: *Instance,
    ctx: c.VivaCtx,
    l: *const tr.Labels,
    rc: Status = c.VIVA_OK,
    pub fn init(ctx: c.VivaCtx, raw: ?*anyopaque) Ui {
        const s = Instance.from(raw);
        return .{ .s = s, .ctx = ctx, .l = if (s.zh) &tr.zh else &tr.en };
    }
    /// memory lasts until the next frame is declared, so what is drawn can live in it.
    pub fn memory(u: *Ui) std.mem.Allocator {
        return u.s.root().frame.allocator();
    }
    pub fn fmt(u: *Ui, comptime format: Str, args: anytype) Str {
        return std.fmt.allocPrint(u.memory(), format, args) catch "";
    }
    /// keep copies values to where the paint callbacks find them.
    pub fn keep(u: *Ui, value: anytype) *@TypeOf(value) {
        const copied = u.memory().create(@TypeOf(value)) catch @panic("out of memory");
        copied.* = value;
        return copied;
    }
    pub fn list(u: *Ui, comptime T: type, values: []const T) []const T {
        return u.memory().dupe(T, values) catch &.{};
    }
    /// call declares a container whose children also get a value of their own.
    pub fn call(u: *Ui, comptime kind: enum { row, column, flow }, key: u32, space: f32, comptime body: anytype, value: anytype) void {
        if (u.rc != c.VIVA_OK) return;
        const T = @TypeOf(value);
        const Data = struct { s: *Instance, value: T };
        const Wrap = struct {
            fn run(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
                const data: *const Data = @ptrCast(@alignCast(raw.?));
                var inner = Ui.init(ctx, data.s);
                body(&inner, data.value);
                return inner.rc;
            }
        };
        var data = Data{ .s = u.s, .value = value };
        u.rc = switch (kind) {
            .row => c.viva_row(u.s.call, u.ctx, key, 0, space, Wrap.run, &data),
            .column => c.viva_column(u.s.call, u.ctx, key, 0, space, Wrap.run, &data),
            .flow => c.viva_flow(u.s.call, u.ctx, key, 0, space, Wrap.run, &data),
        };
    }
    /// over declares two children: one that fills the place and one that floats on it.
    pub fn over(u: *Ui, key: u32, comptime where: Float, children: c.VivaChildren) void {
        if (u.rc != c.VIVA_OK) return;
        u.rc = c.viva_custom_layout(u.s.call, u.ctx, &.{ .size = @sizeOf(c.VivaCustomLayoutArgs), .key = key, .children = children, .children_user = u.s, .on_layout = Floating(where).place, .layout_user = u.s, .owner = u.s.model.owner, .generation = u.s.generation });
    }
    pub fn layout(u: *Ui, args: c.VivaLayoutArgs) void {
        if (u.rc != c.VIVA_OK) return;
        var a = args;
        a.size = @sizeOf(c.VivaLayoutArgs);
        u.rc = c.viva_layout(u.s.call, u.ctx, &a);
    }
    pub fn style(u: *Ui, args: c.VivaStyleArgs) void {
        if (u.rc != c.VIVA_OK) return;
        var a = args;
        a.size = @sizeOf(c.VivaStyleArgs);
        a.background = ink(u.s, a.background);
        a.foreground = ink(u.s, a.foreground);
        a.border_color = ink(u.s, a.border_color);
        u.rc = c.viva_style(u.s.call, u.ctx, &a);
    }
    pub fn flex(u: *Ui) void {
        u.layout(.{ .mask = c.VIVA_LAYOUT_BASIS | c.VIVA_LAYOUT_GROW | c.VIVA_LAYOUT_MIN_WIDTH, .grow = 1 });
    }
    /// pad sets the space inside the next container.
    pub fn pad(u: *Ui, x: f32, y: f32) void {
        u.layout(.{ .mask = c.VIVA_LAYOUT_PAD_LEFT | c.VIVA_LAYOUT_PAD_RIGHT | c.VIVA_LAYOUT_PAD_TOP | c.VIVA_LAYOUT_PAD_BOTTOM, .pad_left = x, .pad_right = x, .pad_top = y, .pad_bottom = y });
    }
    /// bar is pad for a row whose children are centred. A container takes one layout.
    pub fn bar(u: *Ui, x: f32, y: f32) void {
        u.layout(.{ .mask = c.VIVA_LAYOUT_PAD_LEFT | c.VIVA_LAYOUT_PAD_RIGHT | c.VIVA_LAYOUT_PAD_TOP | c.VIVA_LAYOUT_PAD_BOTTOM | c.VIVA_LAYOUT_ITEMS, .pad_left = x, .pad_right = x, .pad_top = y, .pad_bottom = y, .items = c.VIVA_ALIGN_CENTER });
    }
    pub fn middle(u: *Ui) void {
        u.layout(.{ .mask = c.VIVA_LAYOUT_ITEMS, .items = c.VIVA_ALIGN_CENTER });
    }
    pub fn textColor(u: *Ui, value: Str, size: f32, weight: f32, lines: i32, col: Color) void {
        if (u.rc != c.VIVA_OK) return;
        const content = str(value);
        u.rc = c.viva_paragraph(u.s.call, u.ctx, &.{ .size = @sizeOf(c.VivaParagraphArgs), .mask = c.VIVA_TEXT_MASK_ALL, .text = &content, .max_lines = lines, .font_size = size, .weight = weight, .color = ink(u.s, col) });
    }
    pub fn text(u: *Ui, value: Str, size: f32, lines: i32, token: u32) void {
        u.textColor(value, size, if (size >= 15) semibold else 0, lines, tok(token));
    }
    /// measure is the width of a text. It is a guess until the text was painted once.
    pub fn measure(u: *Ui, value: Str, font: f32, weight: f32, mono: bool) f32 {
        if (value.len == 0) return 0;
        const root = u.s.root();
        if (root.apart) return guess(root, value, font, weight, mono);
        var hash = std.hash.Wyhash.init(@as(u32, @bitCast(font)));
        hash.update(value);
        hash.update(std.mem.asBytes(&weight));
        hash.update(&.{@intFromBool(mono)});
        const key = hash.final();
        if (root.widths.get(key)) |known| return known;
        root.unmeasured.append(u.memory(), .{ .key = key, .text = u.memory().dupe(u8, value) catch "", .font = font, .weight = weight, .mono = mono }) catch {};
        return guess(root, value, font, weight, mono);
    }
    fn natural(u: *Ui, pieces: []const Piece) f32 {
        var sum: f32 = 0;
        for (pieces, 0..) |*piece, i| {
            const w = switch (piece.kind) {
                .text => u.measure(piece.text, piece.font, piece.weight, piece.mono) + @as(f32, if (piece.chip != null) 12 else 0),
                .icon, .avatar, .gap => piece.size,
                .fill, .rule => 0,
            };
            sum += w;
            if (w != 0 and i + 1 < pieces.len) sum += piece.space;
        }
        return @ceil(sum);
    }
    fn paint(u: *Ui, art: Art) void {
        if (u.rc != c.VIVA_OK) return;
        const kept = u.keep(art);
        u.rc = c.viva_draw(u.s.call, u.ctx, &.{ .size = @sizeOf(c.VivaDrawArgs), .on_paint = paintArt, .user = @ptrCast(kept), .owner = u.s.model.owner, .generation = u.s.generation });
    }
    fn place(u: *Ui, pieces: []const Piece, look: Look) void {
        const width = if (look.width != 0) look.width else u.natural(pieces) + 2 * look.pad;
        if (look.grow) {
            u.layout(.{ .mask = c.VIVA_LAYOUT_HEIGHT | c.VIVA_LAYOUT_BASIS | c.VIVA_LAYOUT_GROW | c.VIVA_LAYOUT_MIN_WIDTH | c.VIVA_LAYOUT_SHRINK, .height = look.height, .grow = 1, .shrink = 1 });
        } else u.layout(.{ .mask = c.VIVA_LAYOUT_WIDTH | c.VIVA_LAYOUT_HEIGHT | c.VIVA_LAYOUT_MIN_WIDTH | c.VIVA_LAYOUT_SHRINK, .width = width, .height = look.height, .shrink = if (look.width != 0) 0 else 1 });
    }
    /// line draws pieces that are not a control. `name` is what it says.
    pub fn line(u: *Ui, name: Str, pieces: []const Piece, look: Look) void {
        u.place(pieces, look);
        u.paint(.{ .s = u.s, .strips = u.list(Strip, &.{.{ .left = look.pad, .right = look.pad, .center = look.center, .pieces = u.list(Piece, pieces) }}), .line = look.line, .fill = look.back, .radius = look.radius });
        u.textColor(if (name.len == 0) " " else name, 12, 0, 1, nothing);
    }
    /// press is a button that draws its pieces in one line.
    pub fn press(u: *Ui, key: u32, name: Str, pieces: []const Piece, look: Look) bool {
        u.place(pieces, look);
        return u.canvas(key, name, &.{.{ .left = look.pad, .right = look.pad, .center = look.center, .pieces = u.list(Piece, pieces) }}, look);
    }
    /// canvas is a button that draws several lines. Its size was declared before.
    pub fn canvas(u: *Ui, key: u32, name: Str, strips: []const Strip, look: Look) bool {
        if (u.rc != c.VIVA_OK) return false;
        if (look.tip.len != 0) u.tip(look.tip);
        var mask: u32 = c.VIVA_STYLE_FOREGROUND | c.VIVA_STYLE_RADIUS;
        var args = c.VivaStyleArgs{ .foreground = nothing, .radius = look.radius };
        if (look.border) {
            mask |= c.VIVA_STYLE_BORDER_WIDTH | c.VIVA_STYLE_BORDER_COLOR;
            args.border_width = 1;
            args.border_color = tok(c.VIVA_COLOR_BORDER);
        }
        const back = look.back orelse if (look.on) tok(c.VIVA_COLOR_MUTED) else null;
        if (back) |color| {
            mask |= c.VIVA_STYLE_BACKGROUND;
            args.background = color;
        }
        args.mask = mask;
        u.style(args);
        u.paint(.{ .s = u.s, .strips = u.list(Strip, strips), .line = look.line, .under = back });
        return u.push(key, name, look.variant);
    }
    /// chip is a label in its own color, or a gray one.
    pub fn chip(u: *Ui, name: Str, hex: Str) Piece {
        var piece = Piece{ .text = name, .font = 11, .weight = medium, .chip = tok(c.VIVA_COLOR_MUTED) };
        const value = if (hex.len == 6) std.fmt.parseInt(u24, hex, 16) catch return piece else return piece;
        const parts = [3]u8{ @truncate(value >> 16), @truncate(value >> 8), @truncate(value) };
        piece.chip = rgba(parts[0], parts[1], parts[2], if (u.s.dark) 46 else 30);
        // Dark enough, or light enough, to read on any label color.
        const toward: f32 = if (u.s.dark) 235 else 35;
        var out: [3]u8 = undefined;
        for (parts, &out) |from, *to| to.* = @intFromFloat(@as(f32, @floatFromInt(from)) * 0.4 + toward * 0.6);
        piece.color = rgba(out[0], out[1], out[2], 255);
        return piece;
    }
    /// wide is a canvas as wide as the container it is in. In a column a
    /// button takes only the width of its name.
    pub fn wide(u: *Ui, key: u32, height: f32, name: Str, strips: []const Strip, look: Look) bool {
        const Call = struct { height: f32, name: Str, strips: []const Strip, look: Look, hit: *bool };
        var hit = false;
        u.call(.row, key, 0, struct {
            fn run(inner: *Ui, value: Call) void {
                inner.layout(.{ .mask = c.VIVA_LAYOUT_BASIS | c.VIVA_LAYOUT_GROW | c.VIVA_LAYOUT_MIN_WIDTH | c.VIVA_LAYOUT_HEIGHT, .grow = 1, .height = value.height });
                value.hit.* = inner.canvas(1, value.name, value.strips, value.look);
            }
        }.run, Call{ .height = height, .name = name, .strips = strips, .look = look, .hit = &hit });
        return hit;
    }
    /// fillRow lays out the one child of a list row, which is a row itself.
    pub fn fillRow(u: *Ui, args: c.VivaLayoutArgs) void {
        var a = args;
        a.mask |= c.VIVA_LAYOUT_BASIS | c.VIVA_LAYOUT_GROW | c.VIVA_LAYOUT_MIN_WIDTH;
        a.grow = 1;
        u.layout(a);
    }
    /// tool is a button with an icon and, if there is room for it, its name.
    pub fn tool(u: *Ui, key: u32, which: Icon, name: Str, options: struct { named: bool = true, menu: bool = false, on: bool = false, border: bool = true, main: bool = false, color: ?Color = null, height: f32 = 28 }) bool {
        const color = options.color orelse if (options.main) rgba(255, 255, 255, 255) else tok(fg);
        var pieces: [3]Piece = undefined;
        pieces[0] = glyph(which, 15, if (options.named or options.on or options.main or options.color != null) color else tok(muted));
        pieces[0].hot = color;
        var n: usize = 1;
        if (options.named) {
            pieces[n] = label(name, 13, medium, color);
            pieces[n].shrink = 1;
            n += 1;
        }
        if (options.menu) {
            pieces[n] = glyph(.down, 13, tok(muted));
            n += 1;
        }
        const square = !options.named and !options.menu;
        return u.press(key, name, pieces[0..n], .{
            .height = options.height,
            .width = if (square) options.height else 0,
            .pad = if (square) 0 else 9,
            .center = true,
            .border = options.border and !options.main,
            .on = options.on,
            .back = if (options.main) main else null,
            .tip = if (options.named) "" else name,
        });
    }
    // Icon-only button: `name` is its accessible name and hover tooltip.
    pub fn iconButton(u: *Ui, key: u32, which: Icon, name: Str) bool {
        return u.tool(key, which, name, .{ .named = false, .border = false, .height = 26 });
    }
    pub fn icon(u: *Ui, which: Icon, size: f32, color: Color) void {
        u.line("", &.{glyph(which, size, color)}, .{ .height = size, .width = size, .pad = 0 });
    }
    /// face is the picture of an account, or its first letter.
    pub fn face(u: *Ui, login: Str, size: f32) Piece {
        var piece = Piece{ .kind = .avatar, .text = login, .size = size };
        const root = u.s.root();
        const a = root.model.avatar(login) orelse return piece;
        if (a.state == .ready and a.handle == 0 and u.rc == c.VIVA_OK) {
            const data = str(a.bytes);
            const rc = c.viva_image_register(u.s.call, u.ctx, &.{ .size = @sizeOf(c.VivaImageRegisterArgs), .kind = c.VIVA_IMAGE_BYTES, .data = &data }, &a.handle);
            if (rc != c.VIVA_OK) a.state = .failed;
        }
        piece.image = a.handle;
        return piece;
    }
    pub fn spacer(u: *Ui) void {
        if (u.rc == c.VIVA_OK) u.rc = c.viva_spacer(u.s.call, u.ctx);
    }
    pub const Place = struct { width: f32 = 260, padding: f32 = 12, start: bool = false, up: bool = false };
    pub fn popover(u: *Ui, key: u32, anchor_key: u32, where: Place, comptime content: fn (c.VivaCtx, ?*anyopaque) callconv(.c) Status) bool {
        // The rows of a menu lie close together.
        const Menu = struct {
            fn run(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
                return c.viva_column(Instance.from(raw).call, ctx, 1, 0, 0, content, raw);
            }
        };
        if (u.rc != c.VIVA_OK) return false;
        var out: u32 = 0;
        u.rc = c.viva_popover(u.s.call, u.ctx, &.{
            .size = @sizeOf(c.VivaPopoverArgs),
            .key = key,
            .anchor_key = anchor_key,
            .flags = c.VIVA_POPOVER_CONSUME_OUTSIDE_PRESS | c.VIVA_POPOVER_KEEP_OPEN_ON_ANCHOR,
            .side = if (where.up) c.VIVA_POPOVER_TOP else c.VIVA_POPOVER_BOTTOM,
            .@"align" = if (where.start) c.VIVA_ALIGN_START else c.VIVA_ALIGN_END,
            .open = 1,
            .offset = 5,
            .width = where.width,
            .padding = where.padding,
            .body = if (where.padding == menu_padding) Menu.run else content,
            .user = u.s,
        }, &out);
        return u.rc == c.VIVA_OK and out & c.VIVA_OVERLAY_DISMISSED != 0;
    }
    /// item is one row of a menu, with an explanation or a shortcut if it has one.
    pub fn item(u: *Ui, key: u32, which: ?Icon, name: Str, options: struct { help: Str = "", chord: Str = "", on: bool = false, color: ?Color = null }) bool {
        const color = options.color orelse tok(fg);
        const first = [_]Piece{
            if (which) |w| glyph(w, 15, options.color orelse tok(muted)) else gap(0),
            .{ .text = name, .font = 13, .color = color, .shrink = 1 },
            fill,
            .{ .text = options.chord, .font = 11.5, .space = 0 },
            if (options.on) glyph(.check, 14, tok(fg)) else gap(0),
        };
        if (which != null) @constCast(&first[0]).space = 9;
        if (options.help.len == 0) return u.wide(key, 29, name, &.{.{ .left = 8, .right = 8, .pieces = u.list(Piece, &first) }}, .{ .radius = 6 });
        // The explanation takes as many lines as it needs next to the icon.
        const inner = menu_width - 2 * menu_padding - 8 - 24 - 8;
        var strips: [5]Strip = undefined;
        strips[0] = .{ .y = 4, .height = 20, .left = 8, .right = 8, .pieces = u.list(Piece, &first) };
        var n: usize = 1;
        var rest = options.help;
        while (rest.len != 0 and n < strips.len) : (n += 1) {
            var end: usize = 0;
            var next: usize = 0;
            while (next < rest.len) {
                const step = std.unicode.utf8ByteSequenceLength(rest[next]) catch 1;
                var stop = @min(rest.len, next + step);
                // Words stay whole; Chinese breaks anywhere.
                if (step == 1) while (stop < rest.len and rest[stop] != ' ' and rest[stop] < 0x80) {
                    stop += 1;
                };
                // A full stop may hang over the edge instead of taking a line of its own.
                const ends = std.mem.startsWith(u8, rest[next..], "。") or std.mem.startsWith(u8, rest[next..], "，") or std.mem.startsWith(u8, rest[next..], "、");
                if (!ends and u.measure(rest[0..stop], 11.5, 0, false) > inner and end != 0) break;
                end = stop;
                next = stop;
            }
            strips[n] = .{ .y = 22 + 15 * @as(f32, @floatFromInt(n - 1)), .height = 16, .left = 32, .right = 4, .pieces = u.list(Piece, &.{label(std.mem.trim(u8, rest[0..end], " "), 11.5, 0, tok(muted))}) };
            rest = std.mem.trimStart(u8, rest[end..], " ");
        }
        return u.wide(key, 30 + 15 * @as(f32, @floatFromInt(n - 1)), name, strips[0..n], .{ .radius = 6 });
    }
    /// rich shows Markdown whose links open in the browser.
    pub fn rich(u: *Ui, key: u32, source: Str, font: f32, line_height: f32) void {
        if (u.rc != c.VIVA_OK) return;
        const content = str(source);
        var state = c.VivaMarkdownState{ .size = @sizeOf(c.VivaMarkdownState) };
        u.rc = c.viva_markdown(u.s.call, u.ctx, &.{ .size = @sizeOf(c.VivaMarkdownArgs), .key = key, .font_size = font, .line_height = line_height, .source = &content }, &state);
        if (u.rc == c.VIVA_OK and state.flags & c.VIVA_MARKDOWN_LINK_CLICKED != 0) u.s.model.openUrl(state.clicked_link.data[0..state.clicked_link.len]);
    }
    /// box draws behind the next container.
    pub fn box(u: *Ui, art: Art) void {
        u.paint(art);
    }
    /// counted puts numbers in the place of %a and %b.
    pub fn counted(u: *Ui, text_with: Str, a: u64, b: u64) Str {
        var out: std.ArrayList(u8) = .empty;
        var i: usize = 0;
        while (i < text_with.len) : (i += 1) {
            if (text_with[i] == '%' and i + 1 < text_with.len) {
                out.print(u.memory(), "{d}", .{if (text_with[i + 1] == 'a') a else b}) catch return "";
                i += 1;
            } else out.append(u.memory(), text_with[i]) catch return "";
        }
        return out.items;
    }
    pub fn tip(u: *Ui, value: Str) void {
        if (u.rc == c.VIVA_OK and value.len != 0) u.rc = c.viva_tooltip(u.s.call, u.ctx, c.VIVA_TOOLTIP_SIDE_DEFAULT, value.ptr, @intCast(value.len));
    }
    pub fn button(u: *Ui, key: u32, name: Str, variant: u32) bool {
        if (variant == primary) u.style(.{ .mask = c.VIVA_STYLE_BACKGROUND | c.VIVA_STYLE_FOREGROUND, .background = main, .foreground = rgba(255, 255, 255, 255) });
        return u.push(key, name, variant);
    }
    fn push(u: *Ui, key: u32, name: Str, variant: u32) bool {
        if (u.rc != c.VIVA_OK) return false;
        var hit: u32 = 0;
        u.rc = c.viva_button_variant(u.s.call, u.ctx, key, variant, name.ptr, @intCast(name.len), &hit);
        return u.rc == c.VIVA_OK and hit != 0;
    }
    pub fn input(u: *Ui, multiline: bool, key: u32, name: Str, hint: Str, value: ?Str) c.VivaInputState {
        var state: c.VivaInputState = .{ .size = @sizeOf(c.VivaInputState) };
        if (u.rc != c.VIVA_OK) return state;
        const caption = str(name);
        const placeholder = str(hint);
        const initial = str(value orelse "");
        const args = c.VivaTextInputArgs{ .size = @sizeOf(c.VivaTextInputArgs), .owner = u.s.model.owner, .generation = u.s.generation, .key = key, .label = &caption, .placeholder = &placeholder, .value = if (value != null) &initial else null };
        u.rc = if (multiline) c.viva_text_area(u.s.call, u.ctx, &args, &state) else c.viva_text_field(u.s.call, u.ctx, &args, &state);
        return state;
    }
    pub fn field(u: *Ui, key: u32, name: Str, hint: Str, value: ?Str) c.VivaInputState {
        return u.input(false, key, name, hint, value);
    }
    pub fn area(u: *Ui, key: u32, name: Str, value: ?Str) c.VivaInputState {
        u.layout(.{ .mask = c.VIVA_LAYOUT_MIN_HEIGHT, .min_height = 72 });
        return u.input(true, key, name, name, value);
    }
    // Choice controls keep their own value; `set` overrides it for this paint only.
    pub fn choice(u: *Ui, radio: bool, key: u32, name: Str, options: []const c.VivaStr, set: ?i32) i32 {
        var state: c.VivaChoiceState = .{ .size = @sizeOf(c.VivaChoiceState) };
        if (u.rc != c.VIVA_OK) return -1;
        const caption = str(name);
        const args = c.VivaChoiceArgs{ .size = @sizeOf(c.VivaChoiceArgs), .key = key, .flags = if (set != null) c.VIVA_CHOICE_SET_VALUE else 0, .value = set orelse 0, .label = &caption, .options = if (options.len == 0) null else options.ptr, .count = @intCast(options.len), .owner = u.s.model.owner, .generation = u.s.generation };
        u.rc = if (radio) c.viva_radio_group(u.s.call, u.ctx, &args, &state) else c.viva_checkbox(u.s.call, u.ctx, &args, &state);
        return state.value;
    }
    pub fn select(u: *Ui, key: u32, name: Str, options: []const c.VivaStr, set: ?i32) i32 {
        var state: c.VivaChoiceState = .{ .size = @sizeOf(c.VivaChoiceState) };
        if (u.rc != c.VIVA_OK) return -1;
        const caption = str(name);
        const args = c.VivaChoiceArgs{ .size = @sizeOf(c.VivaChoiceArgs), .key = key, .flags = if (set != null) c.VIVA_CHOICE_SET_VALUE else 0, .value = set orelse 0, .label = &caption, .options = if (options.len == 0) null else options.ptr, .count = @intCast(options.len), .owner = u.s.model.owner, .generation = u.s.generation };
        u.rc = c.viva_select(u.s.call, u.ctx, &args, &state);
        return state.value;
    }
    pub fn row(u: *Ui, key: u32, children: c.VivaChildren) void {
        u.rowGap(key, 6, children);
    }
    pub fn rowGap(u: *Ui, key: u32, space: f32, children: c.VivaChildren) void {
        u.layout(.{ .mask = c.VIVA_LAYOUT_ITEMS, .items = c.VIVA_ALIGN_CENTER });
        if (u.rc == c.VIVA_OK) u.rc = c.viva_row(u.s.call, u.ctx, key, 0, space, children, u.s);
    }
    pub fn flow(u: *Ui, key: u32, children: c.VivaChildren) void {
        if (u.rc == c.VIVA_OK) u.rc = c.viva_flow(u.s.call, u.ctx, key, 0, 4, children, u.s);
    }
    pub fn column(u: *Ui, key: u32, children: c.VivaChildren) void {
        if (u.rc == c.VIVA_OK) u.rc = c.viva_column(u.s.call, u.ctx, key, 0, 6, children, u.s);
    }
    pub fn dialog(u: *Ui, key: u32, title: Str, options: struct { width: f32 = 340, note: Str = "" }, content: c.VivaChildren, footer: c.VivaChildren) bool {
        if (u.rc != c.VIVA_OK) return false;
        const name = str(title);
        const note = str(options.note);
        var out: u32 = 0;
        u.rc = c.viva_dialog(u.s.call, u.ctx, &.{ .size = @sizeOf(c.VivaDialogArgs), .key = key, .width = options.width, .open = 1, .title = &name, .description = if (options.note.len != 0) &note else null, .body = content, .body_user = u.s, .footer = footer, .footer_user = u.s }, &out);
        return u.rc == c.VIVA_OK and out & c.VIVA_OVERLAY_DISMISSED != 0;
    }
    pub fn redraw(u: *Ui) void {
        if (u.rc == c.VIVA_OK) u.rc = c.viva_request_redraw(u.s.call, u.s.model.owner, u.s.generation);
    }
    pub fn shortcut(u: *Ui, key: u32, modifiers: u32, chord: Str) bool {
        if (u.rc != c.VIVA_OK) return false;
        const name = str(chord);
        var triggered: u32 = 0;
        u.rc = c.viva_shortcut(u.s.call, u.ctx, &.{
            .size = @sizeOf(c.VivaShortcutArgs),
            .key = key,
            .modifiers = modifiers,
            .flags = c.VIVA_SHORTCUT_PRIMARY,
            .owner = u.s.model.owner,
            .generation = u.s.generation,
            .chord = &name,
        }, &triggered);
        return u.rc == c.VIVA_OK and triggered & c.VIVA_SHORTCUT_TRIGGERED != 0;
    }
    pub fn focusNext(u: *Ui) void {
        if (u.rc != c.VIVA_OK) return;
        u.rc = c.viva_focus(u.s.call, u.ctx, &.{
            .size = @sizeOf(c.VivaFocusArgs),
            .mask = c.VIVA_FOCUS_REQUEST,
            .reserved = 0,
            .reserved2 = 0,
            .on_focus = null,
            .user = null,
            .owner = u.s.model.owner,
            .generation = u.s.generation,
        });
    }
    pub fn divider(u: *Ui) void {
        if (u.rc == c.VIVA_OK) u.rc = c.viva_divider(u.s.call, u.ctx);
    }
    pub fn clearNotice(u: *Ui) void {
        if (u.s.model.acting == null) u.s.model.notice = .none;
    }
    pub fn toClipboard(u: *Ui, value: Str) bool {
        const content = str(value);
        return c.viva_clipboard_set(u.s.call, u.ctx, &.{ .size = @sizeOf(c.VivaClipboardArgs), .text = &content }) == c.VIVA_OK;
    }
    pub fn copy(u: *Ui, value: Str) void {
        const ok = u.toClipboard(value);
        u.s.model.notify(if (ok) "info" else "warning", if (ok) u.l.copied else u.l.copy_failed);
    }
    /// ago tells how long ago a GitHub timestamp was.
    pub fn ago(u: *Ui, stamp: Str) Str {
        const then = seconds(stamp) orelse return "";
        const now = std.Io.Clock.real.now(std.Io.Threaded.global_single_threaded.io()).toSeconds();
        const past = @max(0, now - then);
        const steps = [_]struct { i64, usize }{ .{ 365 * 86400, 5 }, .{ 30 * 86400, 4 }, .{ 7 * 86400, 3 }, .{ 86400, 2 }, .{ 3600, 1 }, .{ 60, 0 } };
        for (steps) |step| if (past >= step[0]) {
            const n = @divTrunc(past, step[0]);
            return u.fmt("{d}{s}", .{ n, u.l.ago[step[1]] });
        };
        return u.l.just_now;
    }
};
pub const menu_width = 272;
pub const menu_padding = 5;
fn seconds(stamp: Str) ?i64 {
    if (stamp.len < 19) return null;
    const part = struct {
        fn of(s: Str, from: usize, to: usize) ?i64 {
            return std.fmt.parseInt(i64, s[from..to], 10) catch null;
        }
    }.of;
    var y = part(stamp, 0, 4) orelse return null;
    const m = part(stamp, 5, 7) orelse return null;
    const d = part(stamp, 8, 10) orelse return null;
    // Days since 1970 in the Gregorian calendar, with years that begin in March.
    if (m <= 2) y -= 1;
    const year = @mod(y, 400);
    const day = @divTrunc(153 * (m + @as(i64, if (m > 2) -3 else 9)) + 2, 5) + d - 1;
    const days = @divFloor(y, 400) * 146097 + year * 365 + @divTrunc(year, 4) - @divTrunc(year, 100) + day - 719468;
    return days * 86400 + (part(stamp, 11, 13) orelse return null) * 3600 + (part(stamp, 14, 16) orelse return null) * 60 + (part(stamp, 17, 19) orelse return null);
}
/// grouped writes a count with a comma between thousands.
pub fn grouped(u: *Ui, sign: Str, value: u64) Str {
    if (value < 1000) return u.fmt("{s}{d}", .{ sign, value });
    if (value < 1_000_000) return u.fmt("{s}{d},{d:0>3}", .{ sign, value / 1000, value % 1000 });
    return u.fmt("{s}{d},{d:0>3},{d:0>3}", .{ sign, value / 1_000_000, value / 1000 % 1000, value % 1000 });
}
/// changes is how many lines were added and removed.
pub fn changes(u: *Ui, added: u64, removed: u64, font: f32) [2]Piece {
    return .{ code(grouped(u, "+", added), font, green), code(grouped(u, "−", removed), font, red) };
}
pub fn emptyBox(_: c.VivaCtx, _: ?*anyopaque) callconv(.c) Status {
    return c.VIVA_OK;
}
// How wide the characters from space to tilde are in the system font, in hundredths of its size.
const advances = [_]u8{ 28, 31, 47, 62, 62, 92, 71, 29, 38, 38, 47, 62, 29, 47, 29, 30, 62, 46, 60, 62, 64, 61, 63, 56, 63, 63, 29, 29, 62, 62, 62, 51, 91, 67, 65, 71, 72, 59, 57, 74, 74, 26, 53, 65, 56, 87, 74, 77, 63, 77, 65, 63, 63, 73, 67, 96, 67, 65, 66, 33, 30, 33, 62, 58, 49, 55, 61, 55, 61, 57, 36, 60, 58, 24, 24, 54, 25, 86, 58, 58, 60, 60, 38, 52, 36, 58, 54, 77, 52, 54, 53, 38, 25, 38, 62 };
/// guess is about the width of a text that cannot be measured, rather more than less.
fn guess(s: *Instance, value: Str, font: f32, weight: f32, mono: bool) f32 {
    const reader = @import("reader.zig");
    if (mono) return s.root().cell * font * @as(f32, @floatFromInt(reader.cellCount(value)));
    var sum: f32 = 0;
    var i: usize = 0;
    while (i < value.len) {
        const len = @min(std.unicode.utf8ByteSequenceLength(value[i]) catch 1, value.len - i);
        const cp = std.unicode.utf8Decode(value[i..][0..len]) catch ' ';
        i += len;
        sum += if (cp >= ' ' and cp <= '~') @as(f32, @floatFromInt(advances[cp - ' '])) / 100 else if (cp == '·') 0.3 else switch (reader.cellsOf(cp)) {
            0 => 0,
            1 => 0.7,
            else => 1,
        };
    }
    return sum * font * (1.02 + weight * 0.2);
}
/// observe measures, for the next frame, the texts whose width was guessed in this one.
pub fn observe(s: *Instance, ctx: c.VivaCtx) bool {
    const root = s.root();
    if (root.apart) return false;
    var p = Pen{ .s = root, .ctx = ctx };
    var changed = false;
    const cell = p.cell(code_font) / code_font;
    if (cell > 0 and @abs(cell - root.cell) > 0.0001) {
        root.cell = cell;
        changed = true;
    }
    if (root.widths.count() > 8192) root.widths.clearRetainingCapacity();
    for (root.unmeasured.items) |want| {
        root.widths.put(model.alloc, want.key, p.width(want.text, want.font, want.weight, want.mono)) catch break;
        changed = true;
    }
    root.unmeasured = .empty;
    return changed;
}
