//! The icons of the panel: Lucide outlines on a 24 by 24 grid, turned into Viva
//! path commands while the plugin is compiled.
const std = @import("std");
const c = @import("c");

pub const Icon = enum {
    pull,
    draft,
    merged,
    closed,
    issue,
    sort,
    filter,
    bookmark,
    plug,
    refresh,
    down,
    right,
    left,
    out,
    branch,
    more,
    pencil,
    users,
    failed,
    passed,
    alert,
    check,
    file,
    copy,
    added,
    modified,
    removed,
    renamed,
    flask,
    tree,
    pilcrow,
    wrap,
    unfold,
    fold,
    comment,
    add_comment,
    link,
    hash,
    wrench,
    book,
    package,
    commit,
    eye,
    tag,
    clock,
    search,
    close,
    plus,
    settings,
    info,
    user,
    folder,
    folder_plus,
    mail,
    tab,
    ai,
    box,
    checked,
    palette,
    chat,
    stop,
    rows,
    columns,
    arrow_left,
    arrow_right,
    flag,
    hole,
};

pub fn commands(icon: Icon) []const c.VivaPathCommand {
    return switch (icon) {
        inline else => |tag| comptime parse(source(tag)),
    };
}

const Command = c.VivaPathCommand;
const Str = []const u8;

fn circle(comptime x: Str, comptime y: Str, comptime r: Str, comptime d: Str) Str {
    return "M" ++ x ++ " " ++ y ++ "m-" ++ r ++ " 0a" ++ r ++ " " ++ r ++ " 0 1 0 " ++ d ++ " 0a" ++ r ++ " " ++ r ++ " 0 1 0-" ++ d ++ " 0";
}
const ring = circle("12", "12", "10", "20");
const square = "M5 3h14a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2z";
const soft = "M7.5 2h9a5.5 5.5 0 0 1 5.5 5.5v9a5.5 5.5 0 0 1-5.5 5.5h-9a5.5 5.5 0 0 1-5.5-5.5v-9a5.5 5.5 0 0 1 5.5-5.5z";
const nodes = circle("18", "18", "3", "6") ++ circle("6", "6", "3", "6");
const folder_path = "M20 20a2 2 0 0 0 2-2V8a2 2 0 0 0-2-2h-7.9a2 2 0 0 1-1.69-.9L9.6 3.9A2 2 0 0 0 7.93 3H4a2 2 0 0 0-2 2v13a2 2 0 0 0 2 2z";

fn source(comptime icon: Icon) Str {
    return switch (icon) {
        .pull => nodes ++ "M13 6h3a2 2 0 0 1 2 2v7M6 9v12",
        .draft => nodes ++ "M18 6V5M18 11v-1M6 9v12",
        .merged => nodes ++ "M6 21V9a9 9 0 0 0 9 9",
        .closed => nodes ++ "M6 9v12M21 3l-6 6M21 9l-6-6M18 11.5V15",
        // What lies around a circle, filled by the even-odd rule.
        .hole => "M0 0h24v24H0z" ++ circle("12", "12", "11.3", "22.6"),
        .issue => ring ++ circle("12", "12", "1", "2"),
        .sort => "M21 16l-4 4-4-4M17 20V4M3 8l4-4 4 4M7 4v16",
        .filter => "M3 6h18M7 12h10M10 18h4",
        .bookmark => "M19 21l-7-4-7 4V5a2 2 0 0 1 2-2h10a2 2 0 0 1 2 2v16z",
        .plug => "M12 22v-5M9 8V2M15 8V2M18 8v5a4 4 0 0 1-4 4h-4a4 4 0 0 1-4-4V8z",
        .refresh => "M3 12a9 9 0 0 1 9-9 9.75 9.75 0 0 1 6.74 2.74L21 8M21 3v5h-5M21 12a9 9 0 0 1-9 9 9.75 9.75 0 0 1-6.74-2.74L3 16M8 16H3v5",
        .down => "M6 9l6 6 6-6",
        .right => "M9 18l6-6-6-6",
        .left => "M15 18l-6-6 6-6",
        .out => "M15 3h6v6M10 14L21 3M18 13v6a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h6",
        .branch => "M6 3v12" ++ circle("18", "6", "3", "6") ++ circle("6", "18", "3", "6") ++ "M18 9a9 9 0 0 1-9 9",
        .more => circle("5", "12", "1", "2") ++ circle("12", "12", "1", "2") ++ circle("19", "12", "1", "2"),
        .pencil => "M21.174 6.812a1 1 0 0 0-3.986-3.987L3.842 16.174a2 2 0 0 0-.5.83l-1.321 4.352a.5.5 0 0 0 .623.622l4.353-1.32a2 2 0 0 0 .83-.497zM15 5l4 4",
        .users => "M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2" ++ circle("9", "7", "4", "8") ++ "M22 21v-2a4 4 0 0 0-3-3.87M16 3.13a4 4 0 0 1 0 7.75",
        .failed => ring ++ "M15 9l-6 6M9 9l6 6",
        .passed => ring ++ "M9 12l2 2 4-4",
        .alert => "M21.73 18l-8-14a2 2 0 0 0-3.48 0l-8 14A2 2 0 0 0 4 21h16a2 2 0 0 0 1.73-3M12 9v4M12 17h.01",
        .check => "M20 6L9 17l-5-5",
        .file => "M15 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7zM9 10h6M12 13V7M9 17h6",
        .copy => "M10 8h10a2 2 0 0 1 2 2v10a2 2 0 0 1-2 2H10a2 2 0 0 1-2-2V10a2 2 0 0 1 2-2zM4 16c-1.1 0-2-.9-2-2V4c0-1.1.9-2 2-2h10c1.1 0 2 .9 2 2",
        .added => soft ++ "M8 12h8M12 8v8",
        .modified => soft ++ circle("12", "12", "2", "4") ++ circle("12", "12", "1", "2"),
        .removed => soft ++ "M8 12h8",
        .renamed => soft ++ "M8 12h8M12 16l4-4-4-4",
        .flask => "M10 2v2.343M14 2v6.343M2 2l20 20M20 20a2 2 0 0 1-2 2H6a2 2 0 0 1-1.755-2.96l5.227-9.563M6.453 15H15M8.5 2h7",
        .tree => "M20 10a1 1 0 0 0 1-1V6a1 1 0 0 0-1-1h-2.5a1 1 0 0 1-.8-.4l-.9-1.2A1 1 0 0 0 15 3h-2a1 1 0 0 0-1 1v5a1 1 0 0 0 1 1zM20 21a1 1 0 0 0 1-1v-3a1 1 0 0 0-1-1h-2.9a1 1 0 0 1-.88-.55l-.42-.85a1 1 0 0 0-.92-.6H13a1 1 0 0 0-1 1v5a1 1 0 0 0 1 1zM3 5a2 2 0 0 0 2 2h3M3 3v13a2 2 0 0 0 2 2h3",
        .pilcrow => "M13 4v16M17 4v16M19 4H9.5a4.5 4.5 0 0 0 0 9H13",
        .wrap => "M3 6h18M3 12h15a3 3 0 1 1 0 6h-4M16 16l-2 2 2 2M3 18h7",
        .unfold => "M7 15l5 5 5-5M7 9l5-5 5 5",
        .fold => "M7 20l5-5 5 5M7 4l5 5 5-5",
        .comment => "M7.9 20A9 9 0 1 0 4 16.1L2 22z",
        .add_comment => "M7.9 20A9 9 0 1 0 4 16.1L2 22zM8 12h8M12 8v8",
        .link => "M10 13a5 5 0 0 0 7.54.54l3-3a5 5 0 0 0-7.07-7.07l-1.72 1.71M14 11a5 5 0 0 0-7.54-.54l-3 3a5 5 0 0 0 7.07 7.07l1.71-1.71",
        .hash => "M4 9h16M4 15h16M10 3L8 21M16 3l-2 18",
        .wrench => "M14.7 6.3a1 1 0 0 0 0 1.4l1.6 1.6a1 1 0 0 0 1.4 0l3.77-3.77a6 6 0 0 1-7.94 7.94l-6.91 6.91a2.12 2.12 0 0 1-3-3l6.91-6.91a6 6 0 0 1 7.94-7.94l-3.76 3.76z",
        .book => "M12 7v14M3 18a1 1 0 0 1-1-1V4a1 1 0 0 1 1-1h5a4 4 0 0 1 4 4 4 4 0 0 1 4-4h5a1 1 0 0 1 1 1v13a1 1 0 0 1-1 1h-6a3 3 0 0 0-3 3 3 3 0 0 0-3-3z",
        .package => "M11 21.73a2 2 0 0 0 2 0l7-4A2 2 0 0 0 21 16V8a2 2 0 0 0-1-1.73l-7-4a2 2 0 0 0-2 0l-7 4A2 2 0 0 0 3 8v8a2 2 0 0 0 1 1.73zM12 22V12M3.3 7l8.7 5 8.7-5",
        .commit => circle("12", "12", "3", "6") ++ "M3 12h6M15 12h6",
        .eye => "M2.062 12.348a1 1 0 0 1 0-.696 10.75 10.75 0 0 1 19.876 0 1 1 0 0 1 0 .696 10.75 10.75 0 0 1-19.876 0" ++ circle("12", "12", "3", "6"),
        .tag => "M12.586 2.586A2 2 0 0 0 11.172 2H4a2 2 0 0 0-2 2v7.172a2 2 0 0 0 .586 1.414l8.704 8.704a2.426 2.426 0 0 0 3.42 0l6.58-6.58a2.426 2.426 0 0 0 0-3.42z" ++ circle("7.5", "7.5", ".5", "1"),
        .clock => ring ++ "M12 6v6l4 2",
        .search => circle("11", "11", "8", "16") ++ "M21 21l-4.3-4.3",
        .close => "M18 6L6 18M6 6l12 12",
        .plus => "M5 12h14M12 5v14",
        .settings => "M20 7h-9M14 17H5" ++ circle("17", "17", "3", "6") ++ circle("7", "7", "3", "6"),
        .info => ring ++ "M12 16v-4M12 8h.01",
        .user => "M19 21v-2a4 4 0 0 0-4-4H9a4 4 0 0 0-4 4v2" ++ circle("12", "7", "4", "8"),
        .folder => folder_path,
        .folder_plus => folder_path ++ "M12 10v6M9 13h6",
        .mail => "M4 4h16a2 2 0 0 1 2 2v12a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2zM22 7l-8.97 5.7a1.94 1.94 0 0 1-2.06 0L2 7",
        .tab => "M21 13v6a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h6M21 3l-9 9M15 3h6v6",
        .ai => "M11 4C11.7 9.6 14.4 12.3 20 13 14.4 13.7 11.7 16.4 11 22 10.3 16.4 7.6 13.7 2 13 7.6 12.3 10.3 9.6 11 4zM19 2v5M16.5 4.5h5",
        .box => soft,
        .checked => soft ++ "M8 12l3 3 5-6",
        .palette => "M12 22a10 10 0 1 1 10-10c0 2.8-2.2 4-4 4h-2.5a2 2 0 0 0-1.5 3.3c.9 1.1.1 2.7-2 2.7z" ++ circle("8", "10", ".5", "1") ++ circle("12", "7", ".5", "1") ++ circle("16", "10", ".5", "1"),
        .chat => "M21 15a2 2 0 0 1-2 2H7l-4 4V5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2z",
        .stop => ring ++ "M9 9h6v6H9z",
        .rows => square ++ "M3 12h18",
        .columns => square ++ "M12 3v18",
        .arrow_left => "M12 19l-7-7 7-7M19 12H5",
        .arrow_right => "M5 12h14M12 5l7 7-7 7",
        .flag => "M4 22V4a2 2 0 0 1 2-2h12.5L15.5 8.5 18.5 15H4",
    };
}

const Point = struct { x: f64 = 0, y: f64 = 0 };

fn parse(comptime path: Str) []const Command {
    comptime {
        @setEvalBranchQuota(400_000);
        var out: []const Command = &.{};
        var at = Point{};
        var start = Point{};
        var i: usize = 0;
        var op: u8 = 0;
        while (true) {
            while (i < path.len and (path[i] == ' ' or path[i] == ',')) i += 1;
            if (i == path.len) break;
            if (std.ascii.isAlphabetic(path[i])) {
                op = path[i];
                i += 1;
            }
            const relative = std.ascii.isLower(op);
            const base = if (relative) at else Point{};
            switch (std.ascii.toUpper(op)) {
                'M', 'L' => {
                    at = .{ .x = base.x + number(path, &i), .y = base.y + number(path, &i) };
                    const move = op == 'M' or op == 'm';
                    out = out ++ [_]Command{command(if (move) c.VIVA_PATH_MOVE else c.VIVA_PATH_LINE, at, .{}, .{})};
                    if (move) {
                        start = at;
                        op = if (relative) 'l' else 'L';
                    }
                },
                'H' => {
                    at.x = base.x + number(path, &i);
                    out = out ++ [_]Command{command(c.VIVA_PATH_LINE, at, .{}, .{})};
                },
                'V' => {
                    at.y = base.y + number(path, &i);
                    out = out ++ [_]Command{command(c.VIVA_PATH_LINE, at, .{}, .{})};
                },
                'C' => {
                    const a = Point{ .x = base.x + number(path, &i), .y = base.y + number(path, &i) };
                    const b = Point{ .x = base.x + number(path, &i), .y = base.y + number(path, &i) };
                    at = .{ .x = base.x + number(path, &i), .y = base.y + number(path, &i) };
                    out = out ++ [_]Command{command(c.VIVA_PATH_CUBIC, at, a, b)};
                },
                'A' => {
                    const r = number(path, &i);
                    _ = number(path, &i);
                    _ = number(path, &i);
                    const large = flag(path, &i);
                    const sweep = flag(path, &i);
                    const to = Point{ .x = base.x + number(path, &i), .y = base.y + number(path, &i) };
                    out = out ++ arc(at, to, r, large, sweep);
                    at = to;
                },
                'Z' => {
                    out = out ++ [_]Command{command(c.VIVA_PATH_CLOSE, .{}, .{}, .{})};
                    at = start;
                },
                else => @compileError("unknown path command in " ++ path),
            }
        }
        return out;
    }
}
fn command(kind: u32, to: Point, a: Point, b: Point) Command {
    return .{ .kind = kind, .x = @floatCast(to.x), .y = @floatCast(to.y), .c1x = @floatCast(a.x), .c1y = @floatCast(a.y), .c2x = @floatCast(b.x), .c2y = @floatCast(b.y) };
}
fn flag(comptime path: Str, comptime i: *usize) bool {
    while (path[i.*] == ' ' or path[i.*] == ',') i.* += 1;
    i.* += 1;
    return path[i.* - 1] == '1';
}
fn number(comptime path: Str, comptime i: *usize) f64 {
    while (path[i.*] == ' ' or path[i.*] == ',') i.* += 1;
    const negative = path[i.*] == '-';
    if (negative) i.* += 1;
    var value: f64 = 0;
    var scale: f64 = 0;
    while (i.* < path.len) : (i.* += 1) {
        const ch = path[i.*];
        if (ch == '.') {
            if (scale != 0) break;
            scale = 1;
        } else if (std.ascii.isDigit(ch)) {
            value = value * 10 + @as(f64, ch - '0');
            scale *= 10;
        } else break;
    }
    if (scale > 1) value /= scale;
    return if (negative) -value else value;
}
// A circular arc in at most four cubic curves (SVG 1.1, appendix F.6).
fn arc(from: Point, to: Point, radius: f64, large: bool, sweep: bool) []const Command {
    const dx = (from.x - to.x) / 2;
    const dy = (from.y - to.y) / 2;
    const half = dx * dx + dy * dy;
    const r = @max(radius, @sqrt(half));
    const side: f64 = if (large == sweep) -1 else 1;
    const k = side * @sqrt(@max(0, r * r / half - 1));
    const cx = k * dy + (from.x + to.x) / 2;
    const cy = -k * dx + (from.y + to.y) / 2;
    const first = angle(from.y - cy, from.x - cx);
    var turn = angle(to.y - cy, to.x - cx) - first;
    if (sweep and turn <= 0) turn += 2 * std.math.pi;
    if (!sweep and turn >= 0) turn -= 2 * std.math.pi;
    const count: usize = @trunc(@ceil(@abs(turn) / (std.math.pi / 2.0) - 0.001));
    const step = turn / @as(f64, count);
    const t = 4.0 / 3.0 * (@sin(step / 4) / @cos(step / 4)) * r;
    var out: []const Command = &.{};
    for (0..count) |n| {
        const a = first + step * @as(f64, n);
        const b = a + step;
        const end = if (n + 1 == count) to else Point{ .x = cx + r * @cos(b), .y = cy + r * @sin(b) };
        out = out ++ [_]Command{command(
            c.VIVA_PATH_CUBIC,
            end,
            .{ .x = cx + r * @cos(a) - t * @sin(a), .y = cy + r * @sin(a) + t * @cos(a) },
            .{ .x = cx + r * @cos(b) + t * @sin(b), .y = cy + r * @sin(b) - t * @cos(b) },
        )};
    }
    return out;
}
// The library's atan2 does not run at compile time for every type: bisect instead.
fn angle(y: f64, x: f64) f64 {
    const length = @sqrt(x * x + y * y);
    var low: f64 = 0;
    var high: f64 = std.math.pi;
    for (0..40) |_| {
        const middle = (low + high) / 2;
        if (@cos(middle) > x / length) low = middle else high = middle;
    }
    return if (y < 0) -low else low;
}
