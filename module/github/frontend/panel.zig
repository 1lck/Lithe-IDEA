const std = @import("std");
const model = @import("model.zig");
const md = @import("markdown.zig");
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
const chunk_bytes = md.chunk_bytes;
const merge_dialog = 1;
const create_dialog = 2;
const checkout_dialog = 3;
const filter_popover = 4;
const repo_popover = 5;
const account_dialog = 6;
const color_dialog = 7;
const checks_interval = 20 * std.time.ns_per_s;

fn rgba(r: u8, g: u8, b: u8, a: u8) c.VivaColor {
    return .{ .r = r, .g = g, .b = b, .a = a, .token = c.VIVA_COLOR_LITERAL };
}
fn tok(token: u32) c.VivaColor {
    return .{ .r = 0, .g = 0, .b = 0, .a = 255, .token = token };
}
fn withAlpha(col: c.VivaColor, a: u8) c.VivaColor {
    return if (col.token == c.VIVA_COLOR_LITERAL) rgba(col.r, col.g, col.b, a) else tok(c.VIVA_COLOR_HOVER);
}

const colors = @import("colors");
const col_review_requested = colors.reviewRequested.icon;
const col_waiting_author = colors.waitingForAuthor.icon;
const col_updated_since = colors.updatedSinceReview.icon;
const col_reviewed = colors.reviewed.icon;
const col_draft = colors.draft.icon;
const col_open = colors.ready.icon;

fn moveTo(x: f32, y: f32) c.VivaPathCommand {
    return .{ .kind = c.VIVA_PATH_MOVE, .x = x, .y = y, .c1x = 0, .c1y = 0, .c2x = 0, .c2y = 0 };
}
fn lineTo(x: f32, y: f32) c.VivaPathCommand {
    return .{ .kind = c.VIVA_PATH_LINE, .x = x, .y = y, .c1x = 0, .c1y = 0, .c2x = 0, .c2y = 0 };
}
fn quadTo(cx: f32, cy: f32, x: f32, y: f32) c.VivaPathCommand {
    return .{ .kind = c.VIVA_PATH_QUAD, .x = x, .y = y, .c1x = cx, .c1y = cy, .c2x = 0, .c2y = 0 };
}
fn cubicTo(c1x: f32, c1y: f32, c2x: f32, c2y: f32, x: f32, y: f32) c.VivaPathCommand {
    return .{ .kind = c.VIVA_PATH_CUBIC, .x = x, .y = y, .c1x = c1x, .c1y = c1y, .c2x = c2x, .c2y = c2y };
}
fn closePath() c.VivaPathCommand {
    return .{ .kind = c.VIVA_PATH_CLOSE, .x = 0, .y = 0, .c1x = 0, .c1y = 0, .c2x = 0, .c2y = 0 };
}

// Exact githubInboxPRIcon from desktop/internal/workbench/github_inbox_view.go (20x20 viewBox).
const pr_icon_cmds = [_]c.VivaPathCommand{
    // Node (5, 4) r=2
    moveTo(7, 4),   cubicTo(7, 5.1, 6.1, 6, 5, 6),       cubicTo(3.9, 6, 3, 5.1, 3, 4),       cubicTo(3, 2.9, 3.9, 2, 5, 2),       cubicTo(6.1, 2, 7, 2.9, 7, 4),       closePath(),
    // Node (5, 16) r=2
    moveTo(7, 16),  cubicTo(7, 17.1, 6.1, 18, 5, 18),    cubicTo(3.9, 18, 3, 17.1, 3, 16),    cubicTo(3, 14.9, 3.9, 14, 5, 14),    cubicTo(6.1, 14, 7, 14.9, 7, 16),    closePath(),
    // Node (15, 16) r=2
    moveTo(17, 16), cubicTo(17, 17.1, 16.1, 18, 15, 18), cubicTo(13.9, 18, 13, 17.1, 13, 16), cubicTo(13, 14.9, 13.9, 14, 15, 14), cubicTo(16.1, 14, 17, 14.9, 17, 16), closePath(),
    // Stems and curved merge arrow
    moveTo(5, 6),   lineTo(5, 14),                       moveTo(15, 14),                      lineTo(15, 8),                       quadTo(15, 4, 10, 4),                moveTo(12, 2),
    lineTo(10, 4),  lineTo(12, 6),
};

// CircleDot icon for open issues (20x20 viewBox).
const issue_icon_cmds = [_]c.VivaPathCommand{
    moveTo(17.5, 10), cubicTo(17.5, 14.14, 14.14, 17.5, 10, 17.5), cubicTo(5.86, 17.5, 2.5, 14.14, 2.5, 10), cubicTo(2.5, 5.86, 5.86, 2.5, 10, 2.5), cubicTo(14.14, 2.5, 17.5, 5.86, 17.5, 10), closePath(),
    moveTo(11.4, 10), cubicTo(11.4, 10.77, 10.77, 11.4, 10, 11.4), cubicTo(9.23, 11.4, 8.6, 10.77, 8.6, 10), cubicTo(8.6, 9.23, 9.23, 8.6, 10, 8.6), cubicTo(10.77, 8.6, 11.4, 9.23, 11.4, 10), closePath(),
};

// Lucide icons (24x24 viewBox, stroke 2) for the icon-only toolbar buttons.
// Inbox uses the mail envelope so it reads as a mailbox, not a notification bell.
const inbox_icon_cmds = [_]c.VivaPathCommand{
    // Envelope body with 2px rounded corners.
    moveTo(4, 4),                                        lineTo(20, 4),                             cubicTo(21.1046, 4, 22, 4.89543, 22, 6),
    lineTo(22, 18),                                      cubicTo(22, 19.1046, 21.1046, 20, 20, 20), lineTo(4, 20),
    cubicTo(2.89543, 20, 2, 19.1046, 2, 18),             lineTo(2, 6),                              cubicTo(2, 4.89543, 2.89543, 4, 4, 4),
    closePath(),
    // Folded flap.
                                            moveTo(22, 7),                             lineTo(13.009, 12.727),
    cubicTo(12.45, 13.25, 11.55, 13.25, 10.991, 12.727), lineTo(2, 7),
};
const new_pr_icon_cmds = [_]c.VivaPathCommand{
    moveTo(5, 12), lineTo(19, 12), moveTo(12, 5), lineTo(12, 19),
};
const refresh_icon_cmds = [_]c.VivaPathCommand{
    moveTo(3, 12),                             cubicTo(3, 7.02944, 7.02944, 3, 12, 3),                   cubicTo(14.516, 3.00947, 16.931, 3.99122, 18.74, 5.74), lineTo(21, 8),
    moveTo(21, 3),                             lineTo(21, 8),                                            lineTo(16, 8),                                          moveTo(21, 12),
    cubicTo(21, 16.9706, 16.9706, 21, 12, 21), cubicTo(9.48395, 20.9905, 7.06897, 20.0088, 5.26, 18.26), lineTo(3, 16),                                          moveTo(8, 16),
    lineTo(3, 16),                             lineTo(3, 21),
};
const add_repo_icon_cmds = [_]c.VivaPathCommand{
    moveTo(12, 10),  lineTo(12, 16),                                          moveTo(9, 13),    lineTo(15, 13),
    moveTo(20, 20),  cubicTo(21.1046, 20, 22, 19.1046, 22, 18),               lineTo(22, 8),    cubicTo(22, 6.89543, 21.1046, 6, 20, 6),
    lineTo(12.1, 6), cubicTo(11.4203, 6.00666, 10.7838, 5.66768, 10.41, 5.1), lineTo(9.6, 3.9), cubicTo(9.23008, 3.33828, 8.60259, 3.00011, 7.93, 3),
    lineTo(4, 3),    cubicTo(2.89543, 3, 2, 3.89543, 2, 5),                   lineTo(2, 18),    cubicTo(2, 19.1046, 2.89543, 20, 4, 20),
    closePath(),
};
const read_icon_cmds = [_]c.VivaPathCommand{
    moveTo(20, 6), lineTo(9, 17), lineTo(4, 12),
};
const back_icon_cmds = [_]c.VivaPathCommand{
    moveTo(15, 18), lineTo(9, 12), lineTo(15, 6),
};
const cancel_icon_cmds = [_]c.VivaPathCommand{
    moveTo(18, 6), lineTo(6, 18), moveTo(6, 6), lineTo(18, 18),
};
const filter_icon_cmds = [_]c.VivaPathCommand{
    moveTo(22, 3), lineTo(2, 3), lineTo(10, 12.46), lineTo(10, 19), lineTo(14, 21), lineTo(14, 12.46), closePath(),
};
// Lucide git-branch (24x24 viewBox, stroke 2): the PR's source and target branch.
const branch_icon_cmds = [_]c.VivaPathCommand{
    moveTo(6, 3),                       lineTo(6, 15),
    moveTo(21, 6),                      cubicTo(21, 7.66, 19.66, 9, 18, 9),
    cubicTo(16.34, 9, 15, 7.66, 15, 6), cubicTo(15, 4.34, 16.34, 3, 18, 3),
    cubicTo(19.66, 3, 21, 4.34, 21, 6), closePath(),
    moveTo(9, 18),                      cubicTo(9, 19.66, 7.66, 21, 6, 21),
    cubicTo(4.34, 21, 3, 19.66, 3, 18), cubicTo(3, 16.34, 4.34, 15, 6, 15),
    cubicTo(7.66, 15, 9, 16.34, 9, 18), closePath(),
    moveTo(18, 9),                      cubicTo(18, 14, 14, 18, 9, 18),
};

const PaintSpec = struct { cmds: []const c.VivaPathCommand, view_box: f32, stroke: f32, size: f32 };
const account_icon_cmds = [_]c.VivaPathCommand{
    moveTo(16, 8), cubicTo(16, 2.7, 8, 2.7, 8, 8), cubicTo(8, 13.3, 16, 13.3, 16, 8), closePath(),
    moveTo(4, 21), cubicTo(4, 13, 20, 13, 20, 21),
};
const icon_specs = [_]PaintSpec{
    .{ .cmds = &inbox_icon_cmds, .view_box = 24, .stroke = 2, .size = 16 },
    .{ .cmds = &new_pr_icon_cmds, .view_box = 24, .stroke = 2, .size = 16 },
    .{ .cmds = &refresh_icon_cmds, .view_box = 24, .stroke = 2, .size = 16 },
    .{ .cmds = &add_repo_icon_cmds, .view_box = 24, .stroke = 2, .size = 16 },
    .{ .cmds = &read_icon_cmds, .view_box = 24, .stroke = 2, .size = 16 },
    .{ .cmds = &back_icon_cmds, .view_box = 24, .stroke = 2, .size = 16 },
    .{ .cmds = &cancel_icon_cmds, .view_box = 24, .stroke = 2, .size = 16 },
    .{ .cmds = &filter_icon_cmds, .view_box = 24, .stroke = 2, .size = 16 },
    .{ .cmds = &account_icon_cmds, .view_box = 24, .stroke = 2, .size = 16 },
    .{ .cmds = &branch_icon_cmds, .view_box = 24, .stroke = 2, .size = 13 },
};
const Icon = enum(u8) { inbox, new_pr, refresh, add_repo, read, back, cancel, filter, account, branch };
comptime {
    if (@backingInt(Icon.branch) + 1 != icon_specs.len) @compileError("icon spec count");
    if (icon_specs.len > model.max_paint_icons) @compileError("icon paint capacity");
}

fn paintIcon(ctx: c.VivaCtx, owner: u64, generation: u64, info: [*c]const c.VivaPaintInfo, raw: ?*anyopaque) callconv(.c) Status {
    _ = owner;
    _ = generation;
    if (raw == null or info == null) return c.VIVA_ERR_INVALID_ARG;
    const icon: *const model.PaintIcon = @ptrCast(@alignCast(raw.?));
    const pi = info.*;
    const side = @min(icon.size, @min(pi.width, pi.height));
    if (side <= 0 or icon.cmds.len == 0 or icon.view_box <= 0) return c.VIVA_OK;
    const disabled = pi.state & c.VIVA_STATE_DISABLED != 0;
    const active = pi.state & (c.VIVA_STATE_HOVERED | c.VIVA_STATE_PRESSED | c.VIVA_STATE_FOCUSED) != 0;
    const stroke = if (icon.accent and !disabled) col_reviewed else tok(if (active and !disabled) fg else muted);
    const args = c.VivaPaintPathArgs{
        .size = @sizeOf(c.VivaPaintPathArgs),
        .command_count = @intCast(icon.cmds.len),
        .fill_rule = c.VIVA_PATH_FILL_NONZERO,
        .cap = c.VIVA_CAP_ROUND,
        .join = c.VIVA_JOIN_ROUND,
        .x = (pi.width - side) * 0.5,
        .y = (pi.height - side) * 0.5,
        .width = side,
        .height = side,
        .view_box = icon.view_box,
        .view_height = icon.view_box,
        .stroke_width = icon.stroke * side / icon.view_box,
        .fill = rgba(0, 0, 0, 0),
        .stroke = stroke,
        .commands = icon.cmds.ptr,
    };
    return c.viva_paint_path(icon.call, ctx, &args);
}

fn str(value: Str) c.VivaStr {
    return .{ .data = value.ptr, .len = @intCast(value.len) };
}
fn snapshot(input: c.VivaInputState) Str {
    return if (input.value.len == 0) "" else input.value.data[0..input.value.len];
}
fn stateColor(value: Str) c.VivaColor {
    for ([_]Str{ "failure", "timed_out", "action_required", "removed", "closed" }) |name| if (std.ascii.eqlIgnoreCase(value, name)) return col_review_requested;
    for ([_]Str{ "open", "success", "added" }) |name| if (std.ascii.eqlIgnoreCase(value, name)) return col_open;
    for ([_]Str{ "queued", "pending", "in_progress" }) |name| if (std.ascii.eqlIgnoreCase(value, name)) return col_waiting_author;
    for ([_]Str{"merged"}) |name| if (std.ascii.eqlIgnoreCase(value, name)) return col_updated_since;
    for ([_]Str{ "unread", "reviewed" }) |name| if (std.ascii.eqlIgnoreCase(value, name)) return col_reviewed;
    if (std.ascii.eqlIgnoreCase(value, "draft")) return col_draft;
    return tok(muted);
}
const color_keys = [_]Str{ "reviewRequested", "reReviewRequested", "waitingForAuthor", "updatedSinceReview", "reviewed", "draft", "unknown", "ready", "issueOpen", "closed", "merged" };
fn parseColor(value: Str) ?c.VivaColor {
    if (value.len != 7 or value[0] != '#') return null;
    for (value[1..]) |ch| if (!std.ascii.isHex(ch)) return null;
    const rgb = std.fmt.parseInt(u32, value[1..], 16) catch return null;
    return rgba(@truncate(rgb >> 16), @truncate(rgb >> 8), @truncate(rgb), 255);
}
fn tint(col: c.VivaColor, base: u16, weight: u16) c.VivaColor {
    const ratio = 100 - weight;
    return rgba(@intCast((@as(u16, col.r) * weight + base * ratio) / 100), @intCast((@as(u16, col.g) * weight + base * ratio) / 100), @intCast((@as(u16, col.b) * weight + base * ratio) / 100), 255);
}
fn rowStyle(s: *const Instance, item: model.Item) colors.Style {
    const key = if (eq(item.state, "merged") or eq(item.state, "closed")) item.state else if (item.review() != .any) @tagName(item.review()) else if (item.pull) "ready" else "issueOpen";
    const style = defaultStyle(item);
    const override = parseColor(s.model.color(key));
    if (override == null and !s.dark) return style;
    const icon = override orelse style.icon;
    // Constrain the foreground/background contrast even for black/white user colors.
    return .{ .icon = icon, .foreground = if (s.dark) tint(icon, 255, 30) else tint(icon, 0, 36), .background = if (s.dark) tint(icon, 16, 20) else tint(icon, 255, 15) };
}
fn defaultStyle(item: model.Item) colors.Style {
    if (eq(item.state, "merged")) return colors.merged;
    if (eq(item.state, "closed")) return colors.closed;
    return switch (item.review()) {
        .any => if (item.pull) colors.ready else colors.issueOpen,
        inline else => |review| @field(colors, @tagName(review)),
    };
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
    fn style(u: *Ui, args: c.VivaStyleArgs) void {
        if (u.rc != c.VIVA_OK) return;
        var a = args;
        a.size = @sizeOf(c.VivaStyleArgs);
        u.rc = c.viva_style(u.s.call, u.ctx, &a);
    }
    fn flex(u: *Ui) void {
        u.layout(.{ .mask = c.VIVA_LAYOUT_BASIS | c.VIVA_LAYOUT_GROW | c.VIVA_LAYOUT_MIN_WIDTH, .grow = 1 });
    }
    fn textColor(u: *Ui, value: Str, size: f32, weight: f32, lines: i32, col: c.VivaColor) void {
        if (u.rc != c.VIVA_OK) return;
        const content = str(value);
        u.rc = c.viva_paragraph(u.s.call, u.ctx, &.{ .size = @sizeOf(c.VivaParagraphArgs), .mask = c.VIVA_TEXT_MASK_ALL, .text = &content, .max_lines = lines, .font_size = size, .weight = weight, .color = col });
    }
    fn text(u: *Ui, value: Str, size: f32, lines: i32, token: u32) void {
        u.textColor(value, size, if (size >= 15) 0.23 else 0, lines, tok(token));
    }
    fn icon(u: *Ui, cmds: []const c.VivaPathCommand, sz: f32, col: c.VivaColor) void {
        if (u.rc != c.VIVA_OK) return;
        u.layout(.{ .mask = c.VIVA_LAYOUT_WIDTH | c.VIVA_LAYOUT_HEIGHT | c.VIVA_LAYOUT_SHRINK, .width = sz, .height = sz, .shrink = 0 });
        u.style(.{ .mask = c.VIVA_STYLE_FOREGROUND, .foreground = col });
        if (u.rc != c.VIVA_OK) return;
        u.rc = c.viva_icon(u.s.call, u.ctx, &.{
            .size = @sizeOf(c.VivaIconArgs),
            .view_box = 20,
            .view_height = 20,
            .stroke = 1.6,
            .cap = c.VIVA_CAP_ROUND,
            .join = c.VIVA_JOIN_ROUND,
            .command_count = @intCast(cmds.len),
            .commands = cmds.ptr,
        });
    }
    fn pill(u: *Ui, key: u32, label: Str, fg_col: c.VivaColor, bg_col: ?c.VivaColor, border_col: ?c.VivaColor, radius: f32, height: f32) void {
        if (u.rc != c.VIVA_OK) return;
        u.layout(.{
            .mask = c.VIVA_LAYOUT_HEIGHT | c.VIVA_LAYOUT_PAD_LEFT | c.VIVA_LAYOUT_PAD_RIGHT | c.VIVA_LAYOUT_ITEMS | c.VIVA_LAYOUT_SHRINK,
            .height = height,
            .pad_left = 6,
            .pad_right = 6,
            .items = c.VIVA_ALIGN_CENTER,
            .shrink = 0,
        });
        var mask: u32 = c.VIVA_STYLE_RADIUS;
        var st = c.VivaStyleArgs{ .radius = radius };
        if (bg_col) |bg| {
            mask |= c.VIVA_STYLE_BACKGROUND;
            st.background = bg;
        }
        if (border_col) |bc| {
            mask |= c.VIVA_STYLE_BORDER_WIDTH | c.VIVA_STYLE_BORDER_COLOR;
            st.border_width = 1;
            st.border_color = bc;
        }
        st.mask = mask;
        u.style(st);
        var data = PillData{ .instance = u.s, .text = label, .color = fg_col };
        if (u.rc == c.VIVA_OK) u.rc = c.viva_row(u.s.call, u.ctx, key, 0, 0, pillBody, &data);
    }
    fn dot(u: *Ui, key: u32, col: c.VivaColor) void {
        if (u.rc != c.VIVA_OK) return;
        u.layout(.{ .mask = c.VIVA_LAYOUT_WIDTH | c.VIVA_LAYOUT_HEIGHT | c.VIVA_LAYOUT_SHRINK, .width = 7, .height = 7, .shrink = 0 });
        u.style(.{ .mask = c.VIVA_STYLE_BACKGROUND | c.VIVA_STYLE_RADIUS, .background = col, .radius = 4 });
        if (u.rc == c.VIVA_OK) u.rc = c.viva_row(u.s.call, u.ctx, key, 0, 0, emptyBox, u.s);
    }
    fn spacer(u: *Ui) void {
        if (u.rc == c.VIVA_OK) u.rc = c.viva_spacer(u.s.call, u.ctx);
    }
    fn popover(u: *Ui, key: u32, anchor_key: u32, width: f32, content: c.VivaChildren) bool {
        if (u.rc != c.VIVA_OK) return false;
        var out: u32 = 0;
        u.rc = c.viva_popover(u.s.call, u.ctx, &.{
            .size = @sizeOf(c.VivaPopoverArgs),
            .key = key,
            .anchor_key = anchor_key,
            .flags = c.VIVA_POPOVER_CONSUME_OUTSIDE_PRESS | c.VIVA_POPOVER_KEEP_OPEN_ON_ANCHOR,
            .side = c.VIVA_POPOVER_BOTTOM,
            .@"align" = if (key == repo_popover) c.VIVA_ALIGN_START else c.VIVA_ALIGN_END,
            .open = 1,
            .offset = 5,
            .width = width,
            .padding = 12,
            .body = content,
            .user = u.s,
        }, &out);
        return u.rc == c.VIVA_OK and out & c.VIVA_OVERLAY_DISMISSED != 0;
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
    // Icon-only button: `label` is its accessible name and hover tooltip.
    // Its text paints transparent so assistive tech and hit testing still find
    // the button, while the icon draws centered inside the button's own bounds
    // over its ghost hover, focus ring and disabled handling.
    fn iconButton(u: *Ui, key: u32, glyph: Icon, label: Str) bool {
        return u.iconButtonActive(key, glyph, label, false);
    }
    fn iconButtonActive(u: *Ui, key: u32, glyph: Icon, label: Str, accent: bool) bool {
        if (u.rc != c.VIVA_OK) return false;
        u.tip(label);
        u.layout(.{ .mask = c.VIVA_LAYOUT_WIDTH | c.VIVA_LAYOUT_HEIGHT | c.VIVA_LAYOUT_SHRINK, .width = 24, .height = 26, .shrink = 0 });
        // The button keeps its accessible name, hover surface and focus ring;
        // its label text is painted transparent and the icon draws in its place.
        u.style(.{ .mask = c.VIVA_STYLE_FOREGROUND, .foreground = rgba(0, 0, 0, 0) });
        if (u.rc != c.VIVA_OK) return false;
        const target = &u.s.paint_icons[@backingInt(glyph)];
        target.accent = accent;
        u.rc = c.viva_draw(u.s.call, u.ctx, &.{
            .size = @sizeOf(c.VivaDrawArgs),
            .on_paint = paintIcon,
            .user = @ptrCast(target),
            .owner = u.s.model.owner,
            .generation = u.s.generation,
        });
        if (u.rc != c.VIVA_OK) return false;
        return u.button(key, label, ghost);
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
    fn select(u: *Ui, key: u32, name: Str, options: []const c.VivaStr, set: ?i32) i32 {
        var state: c.VivaChoiceState = .{ .size = @sizeOf(c.VivaChoiceState) };
        if (u.rc != c.VIVA_OK) return -1;
        const label = str(name);
        const args = c.VivaChoiceArgs{ .size = @sizeOf(c.VivaChoiceArgs), .key = key, .flags = if (set != null) c.VIVA_CHOICE_SET_VALUE else 0, .value = set orelse 0, .label = &label, .options = if (options.len == 0) null else options.ptr, .count = @intCast(options.len), .owner = u.s.model.owner, .generation = u.s.generation };
        u.rc = c.viva_select(u.s.call, u.ctx, &args, &state);
        return state.value;
    }
    fn row(u: *Ui, key: u32, children: c.VivaChildren) void {
        u.rowGap(key, 6, children);
    }
    fn rowGap(u: *Ui, key: u32, gap: f32, children: c.VivaChildren) void {
        u.layout(.{ .mask = c.VIVA_LAYOUT_ITEMS, .items = c.VIVA_ALIGN_CENTER });
        if (u.rc == c.VIVA_OK) u.rc = c.viva_row(u.s.call, u.ctx, key, 0, gap, children, u.s);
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
    fn shortcut(u: *Ui, key: u32, chord: Str) bool {
        if (u.rc != c.VIVA_OK) return false;
        const name = str(chord);
        var triggered: u32 = 0;
        u.rc = c.viva_shortcut(u.s.call, u.ctx, &.{
            .size = @sizeOf(c.VivaShortcutArgs),
            .key = key,
            .modifiers = 0,
            .flags = c.VIVA_SHORTCUT_PRIMARY,
            .owner = u.s.model.owner,
            .generation = u.s.generation,
            .chord = &name,
        }, &triggered);
        return u.rc == c.VIVA_OK and triggered & c.VIVA_SHORTCUT_TRIGGERED != 0;
    }
    fn focusNext(u: *Ui) void {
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
    fn hideSearch(u: *Ui) void {
        u.s.search_open = false;
        u.s.focus_search = false;
        if (u.s.model.filter_len != 0 or u.s.model.filter_too_long) {
            u.s.clear_filter = true;
            u.s.model.search("");
        }
    }
    fn divider(u: *Ui) void {
        if (u.rc == c.VIVA_OK) u.rc = c.viva_divider(u.s.call, u.ctx);
    }
    fn clearNotice(u: *Ui) void {
        if (u.s.model.acting == null) u.s.model.notice = .none;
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
        u.textColor(info, 12, 0.15, 1, stateColor(state));
    }
};

const PillData = struct { instance: *Instance, text: Str, color: c.VivaColor };
fn pillBody(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    const data: *const PillData = @ptrCast(@alignCast(raw.?));
    var u = Ui.init(ctx, data.instance);
    u.textColor(data.text, 11, 0.15, 1, data.color);
    return u.rc;
}
fn emptyBox(_: c.VivaCtx, _: ?*anyopaque) callconv(.c) Status {
    return c.VIVA_OK;
}

// Join the active inbox filters into one summary line, matching the old panel.
fn inboxSummary(u: *Ui, buf: []u8) Str {
    const m = &u.s.model;
    var len: usize = 0;
    const add = struct {
        fn one(out: []u8, at: *usize, value: Str) void {
            if (value.len == 0 or at.* + value.len > out.len) return;
            @memcpy(out[at.* .. at.* + value.len], value);
            at.* += value.len;
        }
        fn sep(out: []u8, at: *usize) void {
            if (at.* != 0) one(out, at, "  ·  ");
        }
    };
    if (m.kind_filter != .all) add.one(buf, &len, u.l.kinds[@backingInt(m.kind_filter)]);
    if (m.filterText(.author).len != 0) {
        add.sep(buf, &len);
        add.one(buf, &len, "@");
        add.one(buf, &len, m.filterText(.author));
    }
    if (m.filterText(.repo).len != 0) {
        add.sep(buf, &len);
        add.one(buf, &len, m.filterText(.repo));
    }
    if (m.review_filter != .any) {
        add.sep(buf, &len);
        add.one(buf, &len, u.l.review_options[@backingInt(m.review_filter)]);
    }
    if (m.filterText(.label).len != 0) {
        add.sep(buf, &len);
        add.one(buf, &len, m.filterText(.label));
    }
    if (m.filterText(.assignee).len != 0) {
        add.sep(buf, &len);
        add.one(buf, &len, "@");
        add.one(buf, &len, m.filterText(.assignee));
    }
    if (m.filterText(.reviewer).len != 0) {
        add.sep(buf, &len);
        add.one(buf, &len, "@");
        add.one(buf, &len, m.filterText(.reviewer));
    }
    if (m.mine) {
        add.sep(buf, &len);
        add.one(buf, &len, u.l.f_mine);
    }
    if (m.filter_len != 0) {
        add.sep(buf, &len);
        add.one(buf, &len, m.filter[0..m.filter_len]);
    }
    return buf[0..len];
}
// The unified filter popover: pull request state in the repository view,
// then author, repository, review state, label, assignee, requested reviewer
// and "related to me" for the open / inbox queries.
fn inboxFilters(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    const m = &u.s.model;
    if (m.view == .inbox or m.state == .open) {
        u.text(u.l.kind_label, 12, 1, muted);
        var bufs: [3][64]u8 = undefined;
        const counts = [3]usize{ m.all_count, m.issue_count, m.pr_count };
        var options: [3]c.VivaStr = undefined;
        for (u.l.kinds, counts, 0..) |name, count, i| {
            const label = std.fmt.bufPrint(&bufs[i], "{s} {d}", .{ name, count }) catch name;
            options[i] = str(label);
        }
        const current: i32 = @backingInt(m.kind_filter);
        const picked = u.select(10, u.l.kind_label, &options, current);
        if (picked != current and picked >= 0 and picked <= 2) {
            m.setKindFilter(switch (picked) {
                0 => .all,
                1 => .issues,
                else => .pr,
            });
            u.redraw();
        }
    }
    if (m.view == .repository) {
        u.text(u.l.filter_label, 12, 1, muted);
        const options = [_]c.VivaStr{ str(u.l.states[0]), str(u.l.states[1]), str(u.l.states[2]) };
        const current: i32 = @backingInt(m.state);
        const picked = u.select(9, u.l.filter_label, &options, current);
        if (picked != current and picked >= 0 and picked <= 2) {
            u.s.clear_filter = true;
            m.setState(switch (picked) {
                0 => .open,
                1 => .closed,
                else => .all,
            });
            u.clearNotice();
            u.redraw();
            return u.rc;
        }
    }
    if (!m.inboxStyle()) {
        u.divider();
        u.row(8, inboxFilterActions);
        return u.rc;
    }
    const reset = m.filter_reset;
    const initial: ?Str = if (reset) "" else null;
    const fields = [_]struct { field: model.FilterField, key: u32, label: Str }{
        .{ .field = .author, .key = 1, .label = u.l.f_author },
        .{ .field = .repo, .key = 2, .label = u.l.f_repo },
        .{ .field = .label, .key = 4, .label = u.l.f_label },
        .{ .field = .assignee, .key = 5, .label = u.l.f_assignee },
        .{ .field = .reviewer, .key = 6, .label = u.l.f_reviewer },
    };
    for (fields) |item| {
        if (item.field == .repo and m.view != .inbox) continue;
        if (item.field == .reviewer and m.kind_filter == .issues) continue;
        const state = u.field(item.key, item.label, item.label, initial);
        if (state.flags & c.VIVA_INPUT_CHANGED != 0) m.setFilterText(item.field, snapshot(state));
    }
    if (m.kind_filter != .issues) {
        var options: [8]c.VivaStr = undefined;
        for (u.l.review_options, &options) |name, *option| option.* = str(name);
        const current: i32 = @backingInt(m.review_filter);
        const picked = u.select(3, u.l.f_review, &options, current);
        if (picked >= 0 and picked < 8 and picked != current) m.setReviewFilter(@fromBackingInt(@intCast(@as(u4, @intCast(picked)))));
    }
    const mine_set: ?i32 = if (reset) @intFromBool(m.mine) else null;
    const mine = u.choice(false, 7, u.l.f_mine, &.{}, mine_set);
    if (mine >= 0 and (mine != 0) != m.mine) m.setMine(mine != 0);
    u.divider();
    u.row(8, inboxFilterActions);
    return u.rc;
}
fn inboxFilterActions(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    const m = &u.s.model;
    if (u.button(1, u.l.reset, ghost)) {
        u.s.clear_filter = true;
        if (m.view == .repository and m.state != .open) {
            m.setState(.open);
        } else {
            m.resetFilters();
            u.s.clear_filter = true;
        }
        u.clearNotice();
        u.redraw();
        return u.rc;
    }
    u.flex();
    var buf: [96]u8 = undefined;
    const show = if (m.phase == .ready)
        std.fmt.bufPrint(&buf, "{s}{d}{s}", .{ u.l.show_prefix, m.count, u.l.show_suffix }) catch unreachable
    else
        u.l.close;
    if (u.button(2, show, primary)) {
        m.filter_open = false;
        u.redraw();
    }
    m.filter_reset = false;
    return u.rc;
}
fn refreshCurrent(u: *Ui) void {
    const m = &u.s.model;
    if (m.selected) |index| {
        u.s.body_start = 0;
        m.open(index);
    } else if (m.kind == .files or m.kind == .checks) {
        m.load(m.repo(), m.kind, m.page, m.parent);
    } else {
        m.loadRepoList(m.page);
    }
    u.redraw();
}
fn topBar(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    const m = &u.s.model;
    if (m.view == .inbox) {
        if (u.iconButton(1, .back, u.l.back)) {
            u.resetDetail();
            u.hideSearch();
            m.leaveInbox();
            u.redraw();
            return u.rc;
        }
        u.text(u.l.inbox, 14, 1, fg);
        var sbuf: [512]u8 = undefined;
        if (m.activeFilters() != 0) {
            const summary = inboxSummary(&u, &sbuf);
            u.text(summary, 12, 1, muted);
            if (u.iconButton(2, .cancel, u.l.clear)) {
                m.resetFilters();
                u.s.clear_filter = true;
                u.clearNotice();
                u.redraw();
            }
        }
        if (m.inbox_pending != 0) u.text(u.l.refreshing, 12, 1, muted);
        u.spacer();
        if (m.selected == null and m.kind != .files and m.kind != .checks) filterButton(&u, 5);
        if (m.unreadCount() > 0 and u.iconButton(3, .read, u.l.read)) {
            m.markAllRead();
            u.redraw();
        }
        if (u.iconButton(4, .refresh, u.l.refresh)) {
            u.resetDetail();
            m.inboxRefresh();
            u.redraw();
        }
    } else {
        if (m.editor_number != 0) {
            u.text(m.repo(), 14, 1, fg);
        } else if (u.iconButton(1, .inbox, u.l.inbox)) {
            u.resetDetail();
            u.hideSearch();
            m.enterInbox();
            u.redraw();
            return u.rc;
        }
        const can_refresh = m.acting == null or m.notice == .previewing;
        if (m.pending != null or can_refresh) {
            u.spacer();
            if (m.pending != null) {
                if (u.iconButton(4, .cancel, u.l.cancel)) {
                    m.cancelPending();
                    u.redraw();
                }
            } else if (can_refresh and u.iconButton(3, .refresh, u.l.refresh)) {
                refreshCurrent(&u);
            }
        }
    }
    return u.rc;
}
fn repoMenu(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    const count = if (u.s.model.repos) |r| r.value.registered.len + 1 else 1;
    u.layout(.{ .mask = c.VIVA_LAYOUT_HEIGHT, .height = @as(f32, @floatFromInt(@min(count, 8))) * 32 });
    if (u.rc != c.VIVA_OK) return u.rc;
    return c.viva_list(u.s.call, ctx, &.{ .size = @sizeOf(c.VivaListArgs), .key = 1, .row_count = @intCast(count), .row_height = 32, .row_callback = repoRow, .user = u.s });
}
fn repoRow(ctx: c.VivaCtx, raw: ?*anyopaque, row: u32, _: u32) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    var data = RowData{ .instance = u.s, .index = row };
    u.layout(.{ .mask = c.VIVA_LAYOUT_ITEMS, .items = c.VIVA_ALIGN_CENTER });
    if (u.rc != c.VIVA_OK) return u.rc;
    return c.viva_row(u.s.call, ctx, 1, 1, 4, repoActions, &data);
}
fn repoActions(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    const data: *const RowData = @ptrCast(@alignCast(raw.?));
    var u = Ui.init(ctx, data.instance);
    const m = &u.s.model;
    const name = if (data.index == 0) "" else m.repos.?.value.registered[data.index - 1];
    const current = std.ascii.eqlIgnoreCase(name, m.selectedRepo());
    const label = if (name.len == 0) u.l.origin else name;
    u.tip(label);
    u.flex();
    if (u.button(1, label, if (current) secondary else ghost) and m.repos_pending == null) {
        u.s.repo_open = false;
        if (!current) {
            u.hideSearch();
            m.repoSelect(name);
        }
        u.redraw();
    }
    if (name.len != 0) {
        var buf: [model.max_repo + 32]u8 = undefined;
        const remove = std.fmt.bufPrint(&buf, "{s} {s}", .{ u.l.remove, name }) catch unreachable;
        if (u.iconButton(2, .cancel, remove) and m.repos_pending == null) {
            u.s.repo_open = false;
            if (current) u.hideSearch();
            m.repoRemove(name);
            u.redraw();
        }
    }
    return u.rc;
}
fn accountBody(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    const m = &u.s.model;
    u.text(if (m.login_len == 0) u.l.signed_out else m.login(), 16, 1, fg);
    if (m.account_error) u.text(u.l.account_failed, 13, 0, c.VIVA_COLOR_DANGER);
    if (m.account_pending != null) {
        if (m.account_action == .wait and m.code_len != 0) {
            const code = m.code[0..m.code_len];
            u.text(u.l.login_hint, 13, 0, muted);
            u.text(code, 22, 1, fg);
            if (u.button(5, u.l.copy_command, secondary)) copyText(&u, code);
            const url = "https://github.com/login/device";
            if (u.button(6, url, c.VIVA_BUTTON_LINK)) m.openUrl(url);
        }
        u.text(u.l.loading, 13, 1, muted);
    } else if (u.s.logout_confirm) {
        u.text(u.l.out_hint, 13, 0, c.VIVA_COLOR_WARNING);
        if (u.button(1, u.l.confirm_out, secondary)) {
            u.s.logout_confirm = false;
            m.account(.logout);
            u.redraw();
        }
    } else {
        if (u.button(2, u.l.sync, secondary)) {
            m.account(.status);
            u.redraw();
        }
        if (m.login_len != 0 and !m.account_error and u.button(3, u.l.signout, ghost)) {
            u.s.logout_confirm = true;
            u.redraw();
        }
        if (u.button(4, u.l.signin, secondary)) {
            m.account(.login);
            u.redraw();
        }
    }
    return u.rc;
}
fn accountFooter(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    if (u.s.model.account_pending == null and u.s.model.repos != null and !u.s.logout_confirm and u.button(1, u.l.colors, secondary)) {
        u.s.account_open = false;
        u.s.color_open = true;
        u.s.color_reset = true;
        u.redraw();
    }
    if (u.button(2, u.l.cancel, ghost)) {
        u.s.model.cancelAccount();
        u.s.account_open = false;
        u.redraw();
    }
    return u.rc;
}
fn colorBody(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    const s = u.s;
    var options: [color_keys.len]c.VivaStr = undefined;
    for (u.l.review_options[1..], 0..) |option, i| options[i] = str(option);
    options[7] = str(if (s.zh) "就绪" else "Ready");
    options[8] = str(if (s.zh) "打开的议题" else "Open issue");
    options[9] = str(tr.state("closed", s.zh));
    options[10] = str(tr.state("merged", s.zh));
    const picked = u.select(1, u.l.colors, &options, @intCast(s.color_index));
    if (picked >= 0 and picked < options.len and s.color_index != picked) {
        s.color_index = @intCast(picked);
        s.color_reset = true;
    }
    const current = s.model.color(color_keys[s.color_index]);
    var defaults: [color_keys.len]c.VivaColor = undefined;
    inline for (color_keys, 0..) |key, i| defaults[i] = @field(colors, key).icon;
    const default = defaults[s.color_index];
    var buf: [7]u8 = undefined;
    const hex = std.fmt.bufPrint(&buf, "#{X:0>2}{X:0>2}{X:0>2}", .{ default.r, default.g, default.b }) catch unreachable;
    u.text(u.l.color_help, 13, 1, muted);
    const input = snapshot(u.field(2, u.l.color_help, hex, if (s.color_reset) (if (current.len != 0) current else hex) else null));
    s.color_reset = false;
    s.color_valid = false;
    if (parseColor(input)) |col| {
        s.color_valid = true;
        @memcpy(&s.color_value, input);
        u.icon(if (s.color_index == 8) &issue_icon_cmds else &pr_icon_cmds, 20, col);
    } else u.text(u.l.invalid_color, 12, 0, c.VIVA_COLOR_DANGER);
    if (s.model.prefs_error) u.text(u.l.prefs_error, 12, 0, c.VIVA_COLOR_DANGER);
    return u.rc;
}
fn colorFooter(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    const s = u.s;
    if (u.button(1, u.l.cancel, ghost)) {
        s.color_open = false;
        u.redraw();
    }
    if (s.model.repos_pending != null) return u.rc;
    const key = color_keys[s.color_index];
    if (s.model.color(key).len != 0 and u.button(2, u.l.reset_color, secondary)) {
        s.model.saveColor(key, "");
        s.color_open = false;
        u.redraw();
    }
    if (s.color_valid and u.button(3, u.l.save_color, primary)) {
        s.model.saveColor(key, &s.color_value);
        s.color_open = false;
        u.redraw();
    }
    return u.rc;
}
fn repoBar(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    const m = &u.s.model;
    const selected = m.selectedRepo();
    var buf: [model.max_repo + 64]u8 = undefined;
    const resolved = selected.len == 0 and m.resolved().len != 0;
    const label = std.fmt.bufPrint(&buf, "{s}{s} ▾", .{
        if (resolved) u.l.origin_prefix else "",
        if (selected.len != 0) selected else if (resolved) m.resolved() else u.l.origin,
    }) catch u.l.origin;
    u.tip(u.l.repo);
    u.layout(.{ .mask = c.VIVA_LAYOUT_GROW | c.VIVA_LAYOUT_SHRINK | c.VIVA_LAYOUT_BASIS | c.VIVA_LAYOUT_MIN_WIDTH, .basis = 110, .grow = 1, .shrink = 1, .min_width = 110 });
    if (u.button(20, label, secondary)) {
        u.s.repo_open = !u.s.repo_open;
        m.filter_open = false;
        u.redraw();
    }
    if (u.s.repo_open and u.popover(repo_popover, 20, 260, repoMenu)) {
        u.s.repo_open = false;
        u.redraw();
    }
    if (u.iconButton(23, .inbox, u.l.inbox)) {
        u.resetDetail();
        u.hideSearch();
        m.enterInbox();
        u.redraw();
        return u.rc;
    }
    if (m.acting == null and u.iconButton(29, .account, u.l.account)) {
        u.s.logout_confirm = false;
        u.s.account_open = true;
        u.redraw();
    }
    if (selected.len == 0 and m.resolved().len != 0 and !m.sync_failed and m.account_pending == null and m.repos_pending == null and u.iconButton(24, .new_pr, u.l.new_pr)) {
        u.s.draft_preview = false;
        m.publication = null;
        u.s.create_open = true;
        u.s.restore_draft = false;
        u.s.create_reset = true;
        u.clearNotice();
        m.loadBranch();
        u.redraw();
    }
    if (u.iconButton(21, .add_repo, u.l.add)) {
        u.s.add_open = true;
        u.s.add_reset = true;
        u.s.add_error = false;
        u.redraw();
    }
    const state_filtered = m.state != .open;
    if (m.activeFilters() != 0 or state_filtered) {
        if (u.iconButton(28, .cancel, u.l.clear)) {
            u.s.clear_filter = true;
            if (state_filtered) m.setState(.open) else m.resetFilters();
            u.clearNotice();
            u.redraw();
        }
    }
    filterButton(&u, 25);
    if (m.pending != null) {
        if (u.iconButton(26, .cancel, u.l.cancel)) {
            m.cancelPending();
            u.redraw();
        }
    } else if (m.acting == null or m.notice == .previewing) {
        if (u.iconButton(27, .refresh, u.l.refresh)) refreshCurrent(&u);
    }
    return u.rc;
}
fn addForm(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    const m = &u.s.model;
    u.flex();
    const input = u.field(30, u.l.add_label, u.l.hint, if (u.s.add_reset) "" else null);
    u.s.add_reset = false;
    const confirm = u.button(31, u.l.add_confirm, secondary);
    const cancel = u.button(32, u.l.cancel, ghost);
    if (cancel) {
        u.s.add_open = false;
        u.s.add_error = false;
        u.redraw();
    } else if (confirm or input.flags & c.VIVA_INPUT_SUBMITTED != 0) {
        if (m.repoAdd(snapshot(input))) {
            u.s.add_open = false;
            u.s.add_error = false;
            u.redraw();
        } else {
            u.s.add_error = true;
            u.redraw();
        }
    }
    return u.rc;
}
// The unified filter opens from the compact funnel icon in the list toolbar.
fn filterButton(u: *Ui, key: u32) void {
    const m = &u.s.model;
    const state_filtered = m.view == .repository and m.state != .open;
    const active = m.activeFilters() != 0 or state_filtered;
    if (u.iconButtonActive(key, .filter, u.l.filters, active)) {
        m.filter_open = !m.filter_open;
        u.redraw();
    }
    if (m.filter_open and u.popover(filter_popover, key, 260, inboxFilters)) {
        m.filter_open = false;
        u.redraw();
    }
}
fn searchBar(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    const m = &u.s.model;
    if (u.s.focus_search) {
        u.focusNext();
        u.s.focus_search = false;
    }
    u.flex();
    const input = u.field(7, u.l.search, u.l.search, if (u.s.clear_filter) "" else null);
    u.s.clear_filter = false;
    if (input.flags & c.VIVA_INPUT_CHANGED != 0) m.search(snapshot(input));
    if (u.iconButton(2, .cancel, u.l.close_search)) {
        u.hideSearch();
        u.s.clear_filter = true;
        m.search("");
        u.clearNotice();
        u.redraw();
    }
    return u.rc;
}
fn listBack(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    const m = &u.s.model;
    if (u.button(1, u.l.back, ghost)) {
        u.resetDetail();
        m.reopenParent();
        u.redraw();
    }
    return u.rc;
}
fn pager(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    const m = &u.s.model;
    const has_next = if (m.list) |list| list.value.hasNext else false;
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
const RowData = struct { instance: *Instance, index: usize };
fn listRow(ctx: c.VivaCtx, raw: ?*anyopaque, row: u32, _: u32) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    const m = &u.s.model;
    if (row >= m.count) return c.VIVA_ERR_INVALID_ARG;
    var data = RowData{ .instance = u.s, .index = m.matches[row] };
    if (m.kind == .files and m.selected == data.index) {
        u.style(.{ .mask = c.VIVA_STYLE_BACKGROUND | c.VIVA_STYLE_RADIUS, .background = tok(c.VIVA_COLOR_HOVER), .radius = 5 });
    }
    u.layout(.{ .mask = c.VIVA_LAYOUT_MIN_WIDTH | c.VIVA_LAYOUT_CLIP, .clip = 1 });
    if (u.rc != c.VIVA_OK) return u.rc;
    return c.viva_column(u.s.call, ctx, 2, 1, 0, rowOuter, &data);
}
fn rowOuter(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    const data: *const RowData = @ptrCast(@alignCast(raw.?));
    var u = Ui.init(ctx, data.instance);
    var inner = RowData{ .instance = data.instance, .index = data.index };
    u.layout(.{
        .mask = c.VIVA_LAYOUT_GROW | c.VIVA_LAYOUT_ITEMS | c.VIVA_LAYOUT_PAD_LEFT | c.VIVA_LAYOUT_PAD_RIGHT | c.VIVA_LAYOUT_CLIP,
        .grow = 1,
        .items = c.VIVA_ALIGN_CENTER,
        .pad_left = 4,
        .pad_right = 4,
        .clip = 1,
    });
    if (u.rc == c.VIVA_OK) u.rc = c.viva_row(u.s.call, ctx, 1, 0, 8, rowMain, &inner);
    u.divider();
    return u.rc;
}
fn rowMain(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    const data: *const RowData = @ptrCast(@alignCast(raw.?));
    var u = Ui.init(ctx, data.instance);
    const m = &u.s.model;
    const page = m.pageOf() orelse return c.VIVA_ERR_INVALID_ARG;
    if (data.index >= page.items.len) return c.VIVA_ERR_INVALID_ARG;
    const item = page.items[data.index];
    if (m.kind == .inbox or m.kind == .pulls or m.kind == .issues) {
        u.icon(if (item.pull) &pr_icon_cmds else &issue_icon_cmds, 16, rowStyle(u.s, item).icon);
    }
    var col_data = RowData{ .instance = data.instance, .index = data.index };
    u.layout(.{ .mask = c.VIVA_LAYOUT_GROW | c.VIVA_LAYOUT_MIN_WIDTH | c.VIVA_LAYOUT_CLIP, .grow = 1, .min_width = 0, .clip = 1 });
    if (u.rc == c.VIVA_OK) u.rc = c.viva_column(u.s.call, ctx, 2, 0, 2, rowContent, &col_data);
    return u.rc;
}
fn rowTitleLine(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    const data: *const RowData = @ptrCast(@alignCast(raw.?));
    var u = Ui.init(ctx, data.instance);
    const m = &u.s.model;
    const page = m.pageOf() orelse return c.VIVA_ERR_INVALID_ARG;
    if (data.index >= page.items.len) return c.VIVA_ERR_INVALID_ARG;
    const item = page.items[data.index];
    u.layout(.{ .mask = c.VIVA_LAYOUT_HEIGHT | c.VIVA_LAYOUT_PAD_LEFT | c.VIVA_LAYOUT_PAD_RIGHT | c.VIVA_LAYOUT_MIN_WIDTH | c.VIVA_LAYOUT_CLIP, .height = 24, .pad_left = 0, .pad_right = 4, .min_width = 0, .clip = 1 });
    var buf: [128]u8 = undefined;
    const short = shortTitle(item.title, &buf);
    if (m.kind == .files) u.tip(item.title);
    if (u.button(1, short, ghost)) {
        if (m.editor_number != 0) u.resetDetail();
        m.activate(data.index);
        u.redraw();
    }
    u.spacer();

    return u.rc;
}
fn rowContent(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    const data: *const RowData = @ptrCast(@alignCast(raw.?));
    var u = Ui.init(ctx, data.instance);
    var title_data = RowData{ .instance = data.instance, .index = data.index };
    u.layout(.{ .mask = c.VIVA_LAYOUT_ITEMS | c.VIVA_LAYOUT_MIN_WIDTH | c.VIVA_LAYOUT_CLIP, .items = c.VIVA_ALIGN_CENTER, .min_width = 0, .clip = 1 });
    if (u.rc == c.VIVA_OK) u.rc = c.viva_row(u.s.call, ctx, 1, 0, 6, rowTitleLine, &title_data);
    var meta = RowData{ .instance = data.instance, .index = data.index };
    u.layout(.{ .mask = c.VIVA_LAYOUT_HEIGHT | c.VIVA_LAYOUT_ITEMS | c.VIVA_LAYOUT_MIN_WIDTH | c.VIVA_LAYOUT_CLIP, .height = 20, .items = c.VIVA_ALIGN_CENTER, .min_width = 0, .clip = 1 });
    if (u.rc == c.VIVA_OK) u.rc = c.viva_row(u.s.call, ctx, 2, 0, 6, metaContent, &meta);
    return u.rc;
}
fn metaContent(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    const data: *const RowData = @ptrCast(@alignCast(raw.?));
    var u = Ui.init(ctx, data.instance);
    const m = &u.s.model;
    const page = m.pageOf() orelse return c.VIVA_ERR_INVALID_ARG;
    if (data.index >= page.items.len) return c.VIVA_ERR_INVALID_ARG;
    const item = page.items[data.index];
    var buf: [1024]u8 = undefined;
    if (m.kind == .inbox or m.kind == .pulls or m.kind == .issues) {
        if (m.view == .inbox and item.repo.len != 0) {
            if (m.unread(item)) u.dot(10, col_reviewed);
            u.textColor(item.repo, 11, 0, 1, tok(muted));
        }
        var num_buf: [32]u8 = undefined;
        const num = std.fmt.bufPrint(&num_buf, "#{d}", .{item.number}) catch "#";
        u.pill(11, num, tok(muted), null, tok(c.VIVA_COLOR_BORDER), 9, 18);
        if (item.author.len != 0) {
            var auth_buf: [280]u8 = undefined;
            const auth = std.fmt.bufPrint(&auth_buf, "@{s}", .{item.author}) catch item.author;
            const active_author = m.filterText(.author).len != 0 and std.ascii.eqlIgnoreCase(m.filterText(.author), item.author);
            u.pill(12, auth, if (active_author) col_reviewed else tok(muted), if (active_author) withAlpha(col_reviewed, 36) else tok(c.VIVA_COLOR_HOVER), null, 9, 18);
        }
        const status_label = tr.statusText(item, u.s.zh);
        const style = rowStyle(u.s, item);
        if (m.inboxStyle() and item.review() != .any) {
            u.layout(.{ .mask = c.VIVA_LAYOUT_HEIGHT | c.VIVA_LAYOUT_PAD_LEFT | c.VIVA_LAYOUT_PAD_RIGHT | c.VIVA_LAYOUT_SHRINK, .height = 18, .pad_left = 6, .pad_right = 6, .shrink = 0 });
            u.style(.{ .mask = c.VIVA_STYLE_BACKGROUND | c.VIVA_STYLE_FOREGROUND | c.VIVA_STYLE_RADIUS, .background = style.background, .foreground = style.foreground, .radius = 9 });
            if (u.button(3, status_label, ghost)) u.s.clicked_review = item.review();
        } else {
            u.pill(13, status_label, style.foreground, style.background, null, 9, 18);
        }
    } else {
        const info = if (item.headRef.len != 0 and item.baseRef.len != 0)
            std.fmt.bufPrint(&buf, "#{d}  ·  {s}  ·  {s} → {s}", .{ item.number, item.author, item.headRef, item.baseRef }) catch item.author
        else
            std.fmt.bufPrint(&buf, "#{d}  ·  {s}", .{ item.number, item.author }) catch item.author;
        u.text(info, 12, 1, muted);
        if ((m.kind == .files or m.kind == .checks) and item.state.len != 0) {
            const sc = stateColor(item.state);
            u.pill(14, tr.state(item.state, u.s.zh), sc, withAlpha(sc, 36), null, 4, 16);
        }
    }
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
    if (m.filter_too_long) {
        u.text(u.l.too_long, 14, 0, muted);
        return;
    }
    const page = m.pageOf();
    if (page == null) {
        if (m.view == .inbox) {
            u.text(u.l.inbox_empty, 14, 0, muted);
        } else u.text(u.l.loading, 14, 1, muted);
        return;
    }
    if (m.count == 0) {
        const empty = if (page.?.items.len == 0)
            (if (m.kind == .inbox) u.l.inbox_empty else u.l.empty[@backingInt(m.kind)])
        else
            u.l.no_match;
        u.text(empty, 14, 0, muted);
    } else if (u.rc == c.VIVA_OK) {
        u.rc = c.viva_list(u.s.call, u.ctx, &.{ .size = @sizeOf(c.VivaListArgs), .key = m.list_key, .row_count = @intCast(m.count), .grow = 1, .row_height = 58, .row_callback = if (m.kind == .files) treeRow else listRow, .user = u.s });
        // Viva still visits the original row count after a click. Reproject only
        // after the last callback, otherwise later rows can become invalid.
        const clicked = u.s.clicked_review;
        u.s.clicked_review = .any;
        if (clicked != .any) {
            m.setReviewFilter(if (m.review_filter == clicked) .any else clicked);
            u.redraw();
        }
        if (u.s.fold_requested) {
            u.s.fold_requested = false;
            m.toggleFold(u.s.fold_dir);
            u.s.fold_dir = "";
            u.redraw();
        }
    }
    // GraphQL inbox is a single snapshot and files scroll as one tree.
    if (m.kind != .inbox and m.kind != .files and (m.page > 1 or page.?.hasNext)) u.row(13, pager);
}
const TreeData = struct { instance: *Instance, row: usize };
fn treeRow(ctx: c.VivaCtx, raw: ?*anyopaque, row: u32, _: u32) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    const m = &u.s.model;
    if (row >= m.tree_count) return c.VIVA_ERR_INVALID_ARG;
    const trow = m.tree_rows[row];
    if (!trow.folder and m.selected == trow.item) {
        u.style(.{ .mask = c.VIVA_STYLE_BACKGROUND | c.VIVA_STYLE_RADIUS, .background = tok(c.VIVA_COLOR_HOVER), .radius = 5 });
    }
    u.layout(.{ .mask = c.VIVA_LAYOUT_MIN_WIDTH | c.VIVA_LAYOUT_CLIP, .clip = 1 });
    if (u.rc != c.VIVA_OK) return u.rc;
    var data = TreeData{ .instance = u.s, .row = row };
    return c.viva_column(u.s.call, ctx, 2, 1, 0, treeRowOuter, &data);
}
fn treeRowOuter(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    const data: *const TreeData = @ptrCast(@alignCast(raw.?));
    var u = Ui.init(ctx, data.instance);
    u.layout(.{
        .mask = c.VIVA_LAYOUT_GROW | c.VIVA_LAYOUT_ITEMS | c.VIVA_LAYOUT_PAD_LEFT | c.VIVA_LAYOUT_PAD_RIGHT | c.VIVA_LAYOUT_CLIP,
        .grow = 1,
        .items = c.VIVA_ALIGN_CENTER,
        .pad_left = 4,
        .pad_right = 4,
        .clip = 1,
    });
    if (u.rc == c.VIVA_OK) u.rc = c.viva_row(u.s.call, ctx, 1, 0, 4, treeRowMain, @constCast(data));
    u.divider();
    return u.rc;
}
fn treeIndent(u: *Ui, depth: u8) void {
    if (depth == 0) return;
    u.layout(.{ .mask = c.VIVA_LAYOUT_WIDTH | c.VIVA_LAYOUT_HEIGHT | c.VIVA_LAYOUT_SHRINK, .width = @as(f32, @floatFromInt(depth)) * 12, .height = 1, .shrink = 0 });
    u.spacer();
}
fn treeRowMain(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    const data: *const TreeData = @ptrCast(@alignCast(raw.?));
    var u = Ui.init(ctx, data.instance);
    const m = &u.s.model;
    if (data.row >= m.tree_count) return c.VIVA_ERR_INVALID_ARG;
    const trow = m.tree_rows[data.row];
    u.layout(.{ .mask = c.VIVA_LAYOUT_GROW | c.VIVA_LAYOUT_ITEMS | c.VIVA_LAYOUT_MIN_WIDTH | c.VIVA_LAYOUT_CLIP, .grow = 1, .items = c.VIVA_ALIGN_CENTER, .min_width = 0, .clip = 1 });
    if (u.rc != c.VIVA_OK) return u.rc;
    return c.viva_row(u.s.call, ctx, 2, 0, 4, if (trow.folder) treeFolderRow else treeFileRow, @constCast(data));
}
fn treeFolderRow(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    const data: *const TreeData = @ptrCast(@alignCast(raw.?));
    var u = Ui.init(ctx, data.instance);
    const m = &u.s.model;
    const trow = m.tree_rows[data.row];
    const folded = m.filter_len == 0 and m.isFolded(trow.dir);
    treeIndent(&u, trow.depth);
    u.layout(.{ .mask = c.VIVA_LAYOUT_WIDTH | c.VIVA_LAYOUT_HEIGHT | c.VIVA_LAYOUT_SHRINK, .width = 12, .height = 20, .shrink = 0 });
    u.text(if (folded) "▸" else "▾", 12, 1, muted);
    u.layout(.{ .mask = c.VIVA_LAYOUT_GROW | c.VIVA_LAYOUT_MIN_WIDTH | c.VIVA_LAYOUT_CLIP, .grow = 1, .min_width = 0, .clip = 1 });
    if (u.button(1, trow.label, ghost)) {
        // Viva still visits the original row count after a click, so fold once
        // the list callbacks finish instead of shrinking rows mid-pass.
        u.s.fold_requested = true;
        u.s.fold_dir = trow.dir;
    }
    return u.rc;
}
fn treeFileRow(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    const data: *const TreeData = @ptrCast(@alignCast(raw.?));
    var u = Ui.init(ctx, data.instance);
    const m = &u.s.model;
    const trow = m.tree_rows[data.row];
    treeIndent(&u, trow.depth);
    u.layout(.{ .mask = c.VIVA_LAYOUT_GROW | c.VIVA_LAYOUT_MIN_WIDTH | c.VIVA_LAYOUT_CLIP, .grow = 1, .min_width = 0, .clip = 1 });
    if (u.rc != c.VIVA_OK) return u.rc;
    return c.viva_column(u.s.call, ctx, 2, 0, 2, treeFileContent, @constCast(data));
}
fn treeFileContent(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    const data: *const TreeData = @ptrCast(@alignCast(raw.?));
    var u = Ui.init(ctx, data.instance);
    const m = &u.s.model;
    const page = m.pageOf() orelse return c.VIVA_ERR_INVALID_ARG;
    const trow = m.tree_rows[data.row];
    if (trow.item >= page.items.len) return c.VIVA_ERR_INVALID_ARG;
    const item = page.items[trow.item];
    u.layout(.{ .mask = c.VIVA_LAYOUT_HEIGHT | c.VIVA_LAYOUT_PAD_RIGHT | c.VIVA_LAYOUT_MIN_WIDTH | c.VIVA_LAYOUT_CLIP, .height = 24, .pad_right = 4, .min_width = 0, .clip = 1 });
    u.tip(item.title);
    if (u.button(1, trow.label, ghost)) {
        if (m.editor_number != 0) u.resetDetail();
        m.activate(trow.item);
        u.redraw();
    }
    var meta = RowData{ .instance = data.instance, .index = trow.item };
    u.layout(.{ .mask = c.VIVA_LAYOUT_HEIGHT | c.VIVA_LAYOUT_ITEMS | c.VIVA_LAYOUT_MIN_WIDTH | c.VIVA_LAYOUT_CLIP, .height = 20, .items = c.VIVA_ALIGN_CENTER, .min_width = 0, .clip = 1 });
    if (u.rc == c.VIVA_OK) u.rc = c.viva_row(u.s.call, ctx, 2, 0, 6, metaContent, &meta);
    return u.rc;
}
fn actions(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    const m = &u.s.model;
    if (m.parent != 0 and u.button(1, u.l.back, ghost)) {
        if (m.kind == .files) u.resetFilter();
        m.back();
        u.redraw();
        return u.rc;
    }
    const item = m.item() orelse return u.rc;
    if (m.kind == .files) {
        if (m.detail) |d| {
            if (d.value.body.len != 0 and u.button(8, u.l.split_diff, secondary)) {
                m.showDiff(d.value.title, d.value.body, m.parent);
            }
        }
    }
    if (m.acting == null and m.account_pending == null and !m.sync_failed) {
        if (m.canCheckout() and u.button(5, u.l.checkout, ghost)) {
            m.previewCheckout();
            u.redraw();
        }
        if (m.canMerge() and u.button(6, u.l.merge, ghost)) {
            m.merge_open = true;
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
        if (md.webUrl(url)) {
            u.tip(url);
            if (u.button(7, u.l.open_browser, ghost)) m.openUrl(url);
        }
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
        .previewing => u.l.loading,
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
        .previewing, .working => muted,
        .busy, .unknown => c.VIVA_COLOR_WARNING,
        else => c.VIVA_COLOR_DANGER,
    };
    u.flex();
    u.text(noticeText(&u, &buf), 13, 0, token);
    if (m.acting != null and u.button(1, u.l.cancel, ghost)) {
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
fn copyText(u: *Ui, text: Str) void {
    const value = str(text);
    const rc = c.viva_clipboard_set(u.s.call, u.ctx, &.{ .size = @sizeOf(c.VivaClipboardArgs), .text = &value });
    u.s.model.notify(if (rc == c.VIVA_OK) "info" else "warning", if (rc == c.VIVA_OK) u.l.copied else u.l.copy_failed);
}
// Viva owns parsing, reflow, text selection and keyboard copy. The small
// supplemental action row exposes GitHub references and fenced-code copy.
const MarkdownActions = struct { instance: *Instance, source: Str };
fn markdownActions(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    const data: *const MarkdownActions = @ptrCast(@alignCast(raw.?));
    var u = Ui.init(ctx, data.instance);
    var lines = std.mem.splitScalar(u8, data.source, '\n');
    var fence = md.Fence{};
    var start: usize = 0;
    var count: u32 = 0;
    while (lines.next()) |line| {
        if (count >= 12 or u.s.markdown_budget == 0) break;
        if (fence.consume(line)) {
            if (fence.marker != 0) {
                start = lines.index orelse break;
            } else {
                const end = @intFromPtr(line.ptr) - @intFromPtr(data.source.ptr);
                if (end > start and u.button(10 + count, u.l.copy_code, ghost)) copyText(&u, data.source[start..end]);
                count += 1;
                u.s.markdown_budget -= 1;
            }
            continue;
        }
        if (fence.marker != 0 or std.mem.startsWith(u8, line, "    ") or std.mem.startsWith(u8, line, "\t")) continue;
        var it = md.Inline{ .rest = line };
        while (it.next()) |part| {
            if (count >= 12 or u.s.markdown_budget == 0) break;
            const repo = u.s.model.detailRepo();
            var buf: [256]u8 = undefined;
            const url = switch (part.kind) {
                .issue => if (repo.len == 0) continue else std.fmt.bufPrint(&buf, "https://github.com/{s}/issues/{s}", .{ repo, part.text[1..] }) catch continue,
                .mention => std.fmt.bufPrint(&buf, "https://github.com/{s}", .{part.text[1..]}) catch continue,
                else => continue,
            };
            u.tip(url);
            if (u.button(10 + count, part.text, c.VIVA_BUTTON_LINK)) u.s.model.openUrl(url);
            count += 1;
            u.s.markdown_budget -= 1;
        }
    }
    return u.rc;
}
fn drawDiscussionText(u: *Ui, text: Str, size: f32, key: u32) void {
    if (text.len == 0) return u.text(" ", size, 0, fg);
    if (u.rc != c.VIVA_OK) return;
    const source = str(text);
    var state = c.VivaMarkdownState{ .size = @sizeOf(c.VivaMarkdownState) };
    u.rc = c.viva_markdown(u.s.call, u.ctx, &.{ .size = @sizeOf(c.VivaMarkdownArgs), .key = 10000 + key, .font_size = size, .source = &source }, &state);
    if (u.rc != c.VIVA_OK) return;
    if (state.flags & c.VIVA_MARKDOWN_LINK_CLICKED != 0 and state.clicked_link.len != 0) u.s.model.openUrl(state.clicked_link.data[0..state.clicked_link.len]);
    if (std.mem.indexOfAny(u8, text, "@#~`") != null) {
        var data = MarkdownActions{ .instance = u.s, .source = text };
        u.rc = c.viva_flow(u.s.call, u.ctx, 20000 + key, 0, 4, markdownActions, &data);
    }
}
fn detailMetaRow(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    const m = &u.s.model;
    const d = m.detail.?.value;
    const item = m.item() orelse return u.rc;
    const sc = stateColor(d.state);
    u.pill(1, tr.state(d.state, u.s.zh), sc, withAlpha(sc, 36), null, 10, 20);
    var nbuf: [32]u8 = undefined;
    u.textColor(std.fmt.bufPrint(&nbuf, "#{d}", .{item.number}) catch "#", 12, 0.15, 1, tok(muted));
    if (d.author.len != 0) u.textColor(d.author, 12, 0.15, 1, tok(fg));
    if (d.branch.len != 0) {
        u.icon(&branch_icon_cmds, 13, tok(c.VIVA_COLOR_INFO));
        u.pill(2, d.branch, tok(c.VIVA_COLOR_INFO), tok(c.VIVA_COLOR_HOVER), null, 4, 18);
    }
    return u.rc;
}
fn detailLabelsRow(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    const d = u.s.model.detail.?.value;
    const m = &u.s.model;
    if (d.mergeable.len != 0) {
        if (m.canMerge()) {
            u.pill(1, u.l.merge_ready, col_open, withAlpha(col_open, 36), null, 4, 18);
        } else if (eq(d.mergeable, "conflicting")) {
            u.pill(1, u.l.merge_conflicts, col_review_requested, withAlpha(col_review_requested, 36), null, 4, 18);
        } else if (eq(d.mergeable, "unknown")) {
            u.pill(1, u.l.merge_checking, col_waiting_author, withAlpha(col_waiting_author, 36), null, 4, 18);
        }
    }
    for (d.labels, 0..) |label, i| {
        if (label.len == 0) continue;
        u.pill(@intCast(10 + i), label, tok(muted), tok(c.VIVA_COLOR_HOVER), null, 9, 18);
    }
    return u.rc;
}
// Use only the page clock. A frame requested before hiding a surface cannot
// invoke the backend unless the host actually paints that surface again.
fn tick(now: i64, next: *i64, interval: i64, due: *bool) void {
    if (next.* == 0) next.* = now +| interval;
    if (now >= next.*) {
        due.* = true;
        next.* = now +| interval;
    }
}
fn observeSurface(ctx: c.VivaCtx, owner: u64, generation: u64, info: [*c]const c.VivaPaintInfo, raw: ?*anyopaque) callconv(.c) Status {
    const s = Instance.from(raw);
    const m = &s.model;
    // Theme snapshots are only available inside a paint scope, not draw().
    var theme = c.VivaThemeInfo{ .size = @sizeOf(c.VivaThemeInfo) };
    const was_dark = s.dark;
    if (c.viva_theme(s.call, ctx, &.{ .size = @sizeOf(c.VivaThemeArgs) }, &theme) == c.VIVA_OK) s.dark = theme.flags & c.VIVA_THEME_DARK != 0;
    const wide = info.*.width >= 736;
    const resized = m.editor_number != 0 and wide != s.wide_detail;
    if (resized) {
        s.wide_detail = wide;
        s.metadata_open = false;
    }
    if (info.*.flags & c.VIVA_PAINT_FLAG_HAS_CLOCK != 0 and info.*.width > 0 and info.*.height > 0 and !m.stopped) {
        const now = info.*.now_ns;
        if (m.runningChecks()) {
            tick(now, &s.next_checks, checks_interval, &s.checks_due);
            const rc = c.viva_request_frame_in(s.call, ctx, &.{ .size = @sizeOf(c.VivaRequestFrameArgs), .delay_ns = s.next_checks - now });
            if (rc != c.VIVA_OK) return rc;
        } else s.next_checks = 0;
    }
    if (was_dark == s.dark and !resized and !s.checks_due) return c.VIVA_OK;
    return c.viva_request_redraw(s.call, owner, generation);
}
fn refreshVisible(s: *Instance) void {
    const m = &s.model;
    defer {
        s.checks_due = false;
    }
    if (m.account_reset) {
        m.account_reset = false;
        s.form = .{};
        s.restore_draft = false;
        s.pressed = null;
        s.compare_open = false;
        s.next_checks = 0;
        s.create_open = false;
        s.account_open = false;
        s.color_open = false;
        s.clear_compose = true;
        s.draft_preview = false;
        s.search_open = false;
        s.clear_filter = true;
        s.add_open = false;
        s.repo_open = false;
        s.logout_confirm = false;
    }
    if (!m.account_known and !m.account_error and m.account_pending == null) return m.account(.status);
    if (m.account_pending != null or m.acting != null or m.pending != null or m.inbox_pending != 0 or m.repos_pending != null or s.create_open or s.color_open or s.account_open or s.add_open or m.merge_open or m.preview != null) return;
    if (s.checks_due and m.runningChecks()) {
        if (m.selected) |index| m.open(index) else m.load(m.repo(), .checks, m.page, m.parent);
    }
}
fn metadataGroup(u: *Ui, caption: Str, values: []const Str) void {
    u.textColor(caption, 12, 0.35, 1, tok(muted));
    if (values.len == 0) u.text(u.l.none, 13, 1, muted);
    for (values) |value| u.text(value, 13, 0, fg);
    u.divider();
}
fn reviewMetadata(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    const d = u.s.model.detail.?.value;
    if (u.s.model.detailKind() == .pulls) metadataGroup(&u, u.l.reviewers, d.reviewers);
    metadataGroup(&u, u.l.assignees, d.assignees);
    if (d.linkedIssues) |issues| metadataGroup(&u, u.l.linked_issues, issues);
    metadataGroup(&u, u.l.milestone, if (d.milestone.len == 0) &.{} else &.{d.milestone});
    return u.rc;
}
fn reviewColumns(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    u.flex();
    u.column(1, conversation);
    u.layout(.{ .mask = c.VIVA_LAYOUT_WIDTH | c.VIVA_LAYOUT_SHRINK, .width = 210, .shrink = 0 });
    u.column(2, reviewMetadata);
    return u.rc;
}
fn reviewNav(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    const m = &u.s.model;
    const d = m.detail.?.value;
    if (m.detailKind() == .pulls) {
        if (u.s.commits_open) {
            if (u.button(1, u.l.conversation, ghost)) {
                u.s.commits_open = false;
                u.redraw();
            }
        } else u.pill(1, u.l.conversation, tok(fg), tok(c.VIVA_COLOR_HOVER), null, 4, 24);
        if (d.commits.len != 0) {
            if (u.s.commits_open) u.pill(2, u.l.commits, tok(fg), tok(c.VIVA_COLOR_HOVER), null, 4, 24) else if (u.button(2, u.l.commits, ghost)) {
                u.s.commits_open = true;
                u.redraw();
            }
        }
        if (u.button(3, u.l.files, ghost)) u.s.next_section = .files;
        if (u.button(4, u.l.checks, ghost)) u.s.next_section = .checks;
    }
    if (!u.s.wide_detail and !u.s.commits_open and u.button(5, if (u.s.metadata_open) u.l.hide_details else u.l.show_details, secondary)) {
        u.s.metadata_open = !u.s.metadata_open;
        u.redraw();
    }
    return u.rc;
}
const CommitRowData = struct { instance: *Instance, row: usize, key: u32 };
const commit_row_height: f32 = 52;
const commit_lane_width: f32 = 12;
const commit_graph_left: f32 = 9;
const commit_palette = [_]c.VivaColor{
    .{ .r = 59, .g = 130, .b = 246, .a = 255, .token = c.VIVA_COLOR_LITERAL },
    .{ .r = 34, .g = 197, .b = 94, .a = 255, .token = c.VIVA_COLOR_LITERAL },
    .{ .r = 245, .g = 158, .b = 11, .a = 255, .token = c.VIVA_COLOR_LITERAL },
    .{ .r = 168, .g = 85, .b = 247, .a = 255, .token = c.VIVA_COLOR_LITERAL },
    .{ .r = 239, .g = 68, .b = 68, .a = 255, .token = c.VIVA_COLOR_LITERAL },
    .{ .r = 20, .g = 184, .b = 166, .a = 255, .token = c.VIVA_COLOR_LITERAL },
    .{ .r = 236, .g = 72, .b = 153, .a = 255, .token = c.VIVA_COLOR_LITERAL },
    .{ .r = 100, .g = 116, .b = 139, .a = 255, .token = c.VIVA_COLOR_LITERAL },
};
fn commitLaneColor(lane: usize) c.VivaColor {
    return commit_palette[lane % commit_palette.len];
}
fn commitLaneX(lane: usize) f32 {
    return commit_graph_left + @as(f32, @floatFromInt(lane)) * commit_lane_width;
}
fn pathMove(cmds: []c.VivaPathCommand, n: *usize, x: f32, y: f32) void {
    if (n.* >= cmds.len) return;
    cmds[n.*] = moveTo(x, y);
    n.* += 1;
}
fn pathLine(cmds: []c.VivaPathCommand, n: *usize, x: f32, y: f32) void {
    if (n.* >= cmds.len) return;
    cmds[n.*] = lineTo(x, y);
    n.* += 1;
}
fn pathCubic(cmds: []c.VivaPathCommand, n: *usize, c1x: f32, c1y: f32, c2x: f32, c2y: f32, x: f32, y: f32) void {
    if (n.* >= cmds.len) return;
    cmds[n.*] = cubicTo(c1x, c1y, c2x, c2y, x, y);
    n.* += 1;
}
// Draws the commit graph for one row: pass-through lanes, the branch curves
// from this commit to its parents, and the commit node itself.
fn paintCommitGraph(ctx: c.VivaCtx, owner: u64, generation: u64, info: [*c]const c.VivaPaintInfo, raw: ?*anyopaque) callconv(.c) Status {
    _ = owner;
    _ = generation;
    if (raw == null or info == null) return c.VIVA_ERR_INVALID_ARG;
    const data: *const model.CommitPaint = @ptrCast(@alignCast(raw.?));
    const s = data.instance;
    const m = &s.model;
    if (data.row >= m.commit_graph_len) return c.VIVA_OK;
    const pi = info.*;
    if (pi.width <= 0 or pi.height <= 0) return c.VIVA_OK;
    const g = m.commit_graph[data.row];
    const cy = pi.height * 0.5;
    const bottom = pi.height;
    const lanes = @min(@as(usize, g.lanes), model.max_lanes);
    const parent_count = @min(@as(usize, g.parent_count), g.parent_lanes.len);
    for (commit_palette, 0..) |col, ci| {
        var cmds: [64]c.VivaPathCommand = undefined;
        var n: usize = 0;
        for (0..lanes) |l| {
            if (l % commit_palette.len != ci) continue;
            const x = commitLaneX(l);
            const bit = @as(u16, 1) << @intCast(l);
            const top = g.top_mask & bit != 0;
            const bot = g.bottom_mask & bit != 0;
            if (l == g.lane) {
                if (top) {
                    pathMove(&cmds, &n, x, 0);
                    pathLine(&cmds, &n, x, cy);
                }
                if (bot and parent_count > 0 and g.parent_lanes[0] == g.lane) {
                    pathMove(&cmds, &n, x, cy);
                    pathLine(&cmds, &n, x, bottom);
                }
            } else if (top and bot) {
                pathMove(&cmds, &n, x, 0);
                pathLine(&cmds, &n, x, bottom);
            }
        }
        for (g.parent_lanes[0..parent_count]) |pl| {
            const l: usize = pl;
            if (l == g.lane or l >= model.max_lanes or l % commit_palette.len != ci) continue;
            const x = commitLaneX(g.lane);
            const px = commitLaneX(l);
            const mid = cy + (bottom - cy) * 0.55;
            pathMove(&cmds, &n, x, cy);
            pathCubic(&cmds, &n, x, mid, px, mid, px, bottom);
        }
        if (n == 0) continue;
        const args = c.VivaPaintPathArgs{
            .size = @sizeOf(c.VivaPaintPathArgs),
            .command_count = @intCast(n),
            .fill_rule = c.VIVA_PATH_FILL_NONZERO,
            .cap = c.VIVA_CAP_ROUND,
            .join = c.VIVA_JOIN_ROUND,
            .x = 0,
            .y = 0,
            .width = pi.width,
            .height = pi.height,
            .view_box = pi.width,
            .view_height = pi.height,
            .stroke_width = 1.5,
            .fill = rgba(0, 0, 0, 0),
            .stroke = col,
            .commands = &cmds,
        };
        const rc = c.viva_paint_path(s.call, ctx, &args);
        if (rc != c.VIVA_OK) return rc;
    }
    const nx = commitLaneX(g.lane);
    const dot = c.VivaPaintRoundedArgs{
        .size = @sizeOf(c.VivaPaintRoundedArgs),
        .x = nx - 4,
        .y = cy - 4,
        .width = 8,
        .height = 8,
        .radius = 4,
        .color = commitLaneColor(g.lane),
    };
    return c.viva_paint_rounded(s.call, ctx, &dot);
}
fn commitRow(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    const data: *const CommitRowData = @ptrCast(@alignCast(raw.?));
    var u = Ui.init(ctx, data.instance);
    u.layout(.{ .mask = c.VIVA_LAYOUT_MIN_WIDTH | c.VIVA_LAYOUT_CLIP, .min_width = 0, .clip = 1 });
    if (u.rc != c.VIVA_OK) return u.rc;
    return c.viva_row(u.s.call, ctx, data.key, 0, 6, commitRowBody, @constCast(data));
}
fn commitRowBody(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    const data: *const CommitRowData = @ptrCast(@alignCast(raw.?));
    var u = Ui.init(ctx, data.instance);
    const m = &u.s.model;
    if (data.row >= m.commit_graph_len) return c.VIVA_OK;
    const g = m.commit_graph[data.row];
    const width = commit_graph_left * 2 + @as(f32, @floatFromInt(g.lanes)) * commit_lane_width;
    u.s.commit_paint[data.row] = .{ .instance = u.s, .row = data.row };
    u.rc = c.viva_draw(u.s.call, u.ctx, &.{
        .size = @sizeOf(c.VivaDrawArgs),
        .on_paint = paintCommitGraph,
        .user = @ptrCast(&u.s.commit_paint[data.row]),
        .owner = u.s.model.owner,
        .generation = u.s.generation,
    });
    if (u.rc != c.VIVA_OK) return u.rc;
    u.layout(.{ .mask = c.VIVA_LAYOUT_WIDTH | c.VIVA_LAYOUT_HEIGHT | c.VIVA_LAYOUT_SHRINK, .width = width, .height = commit_row_height, .shrink = 0 });
    if (u.rc == c.VIVA_OK) u.rc = c.viva_row(u.s.call, ctx, 2, 0, 0, emptyBox, u.s);
    if (u.rc != c.VIVA_OK) return u.rc;
    var inner = CommitRowData{ .instance = data.instance, .row = data.row, .key = data.key };
    u.layout(.{ .mask = c.VIVA_LAYOUT_GROW | c.VIVA_LAYOUT_MIN_WIDTH | c.VIVA_LAYOUT_CLIP, .grow = 1, .min_width = 0, .clip = 1 });
    if (u.rc == c.VIVA_OK) u.rc = c.viva_column(u.s.call, ctx, 3, 0, 1, commitText, &inner);
    return u.rc;
}
fn commitText(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    const data: *const CommitRowData = @ptrCast(@alignCast(raw.?));
    var u = Ui.init(ctx, data.instance);
    const m = &u.s.model;
    const d = m.detail orelse return c.VIVA_OK;
    if (data.row >= d.value.commits.len) return c.VIVA_OK;
    const commit = d.value.commits[data.row];
    u.layout(.{ .mask = c.VIVA_LAYOUT_MIN_WIDTH | c.VIVA_LAYOUT_CLIP, .min_width = 0, .clip = 1 });
    u.textColor(commit.message, 13, 0, 2, tok(fg));
    u.textColor(commit.sha, 11, 0.15, 1, tok(muted));
    return u.rc;
}
fn drawCommits(u: *Ui) void {
    const m = &u.s.model;
    const d = m.detail orelse return;
    if (d.value.moreCommits) u.text(u.l.more_commits, 12, 1, muted);
    for (d.value.commits, 0..) |_, i| {
        if (i >= m.commit_graph_len or u.rc != c.VIVA_OK) break;
        var data = CommitRowData{ .instance = u.s, .row = i, .key = @intCast(900 + i) };
        u.rc = commitRow(u.ctx, &data);
    }
}
fn detailScroll(u: *Ui) void {
    const m = &u.s.model;
    if (u.rc == c.VIVA_OK) u.rc = c.viva_scroll(u.s.call, u.ctx, &.{ .size = @sizeOf(c.VivaScrollArgs), .key = @truncate(500 +% m.detail_seq +% u.s.body_start), .flags = c.VIVA_SCROLL_FLAG_SCROLLBARS, .direction = c.VIVA_SCROLL_DIRECTION_VERTICAL, .grow = 1, .gap = if (m.kind == .files) 3 else 8, .children = detailBody, .user = u.s }, null);
}
fn fileFilter(u: *Ui) void {
    const m = &u.s.model;
    const input = u.field(41, u.l.filter_files, u.l.filter_files, if (u.s.clear_filter) "" else null);
    u.s.clear_filter = false;
    if (input.flags & c.VIVA_INPUT_CHANGED != 0) m.search(snapshot(input));
}
fn fileNavigator(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    fileFilter(&u);
    showList(&u);
    return u.rc;
}
fn filePatch(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    const d = u.s.model.detail orelse return u.rc;
    detailScroll(&u);
    if (d.value.body.len > chunk_bytes) u.row(12, parts);
    return u.rc;
}
fn fileColumns(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    u.layout(.{ .mask = c.VIVA_LAYOUT_WIDTH | c.VIVA_LAYOUT_SHRINK | c.VIVA_LAYOUT_CLIP, .width = 280, .shrink = 0, .clip = 1 });
    u.column(1, fileNavigator);
    if (u.s.model.detail != null) {
        u.flex();
        u.column(2, filePatch);
    }
    return u.rc;
}
fn detailBody(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    const m = &u.s.model;
    const d = m.detail.?.value;
    u.textColor(d.title, 19, 0.32, 0, tok(fg));
    u.flow(10, detailMetaRow);
    if (d.labels.len != 0 or d.mergeable.len != 0) u.flow(12, detailLabelsRow);
    u.divider();
    const start = boundary(d.body, u.s.body_start);
    const end = boundary(d.body, u.s.body_start + chunk_bytes);
    if (m.kind == .files) {
        if (d.body.len == 0) u.text(u.l.no_patch, 14, 0, muted);
        var old_line: u64 = 0;
        var new_line: u64 = 0;
        var in_hunk = false;
        var lines = std.mem.splitScalar(u8, d.body[start..end], '\n');
        while (lines.next()) |line| {
            if (std.mem.startsWith(u8, line, "@@ ")) {
                in_hunk = parseHunkStart(line, &old_line, &new_line);
                u.style(.{ .mask = c.VIVA_STYLE_BACKGROUND, .background = withAlpha(col_reviewed, 28) });
                u.text(line, 12, 0, c.VIVA_COLOR_INFO);
                continue;
            }
            if (!in_hunk) {
                u.text(if (line.len == 0) " " else line, 12, 0, patchColor(line));
                continue;
            }
            var lbuf: [1024]u8 = undefined;
            if (line.len > 0 and line[0] == '+') {
                const shown = std.fmt.bufPrint(&lbuf, "     {d:>4}  {s}", .{ new_line, line }) catch line;
                new_line += 1;
                u.style(.{ .mask = c.VIVA_STYLE_BACKGROUND, .background = withAlpha(col_open, 30) });
                u.text(shown, 12, 0, c.VIVA_COLOR_SUCCESS);
            } else if (line.len > 0 and line[0] == '-') {
                const shown = std.fmt.bufPrint(&lbuf, "{d:>4}       {s}", .{ old_line, line }) catch line;
                old_line += 1;
                u.style(.{ .mask = c.VIVA_STYLE_BACKGROUND, .background = withAlpha(col_review_requested, 27) });
                u.text(shown, 12, 0, c.VIVA_COLOR_DANGER);
            } else {
                const shown = std.fmt.bufPrint(&lbuf, "{d:>4} {d:>4}  {s}", .{ old_line, new_line, line }) catch line;
                old_line += 1;
                new_line += 1;
                u.text(shown, 12, 0, fg);
            }
        }
        return u.rc;
    }
    const kind = m.detailKind();
    if (kind != .pulls and kind != .issues) {
        u.text(if (d.body.len == 0) u.l.no_body else d.body[start..end], 14, 0, fg);
        return u.rc;
    }
    u.flow(15, reviewNav);
    if (u.s.commits_open) {
        drawCommits(&u);
    } else if (u.s.wide_detail) {
        u.layout(.{ .mask = c.VIVA_LAYOUT_ITEMS, .items = c.VIVA_ALIGN_START });
        if (u.rc == c.VIVA_OK) u.rc = c.viva_row(u.s.call, ctx, 16, 0, 16, reviewColumns, u.s);
    } else {
        if (u.s.metadata_open) u.column(17, reviewMetadata);
        u.column(18, conversation);
    }
    return u.rc;
}
fn description(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    const d = u.s.model.detail.?.value;
    if (d.author.len != 0) u.textColor(d.author, 13, 0.4, 1, tok(fg));
    u.divider();
    // Reserve the rest of Viva's 4096-element frame for cards and controls.
    u.s.markdown_budget = 384;
    if (d.body.len == 0) {
        u.text(u.l.no_body, 14, 0, fg);
    } else {
        drawDiscussionText(&u, d.body, 14, 0);
    }
    return u.rc;
}
fn conversation(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    const m = &u.s.model;
    const d = m.detail.?.value;
    const kind = m.detailKind();
    cardStyle(&u);
    u.column(20, description);
    const last = if (m.comment_data) |page| page.value else d;
    const first_visible = m.detail_page <= 2;
    const total = (if (first_visible) d.comments.len else 0) + (if (m.comment_data != null) last.comments.len else 0);
    var buf: [64]u8 = undefined;
    const caption = if (first_visible)
        std.fmt.bufPrint(&buf, "{s} ({d}{s})", .{ u.l.comments, total, if (last.moreComments) "+" else "" }) catch unreachable
    else
        std.fmt.bufPrint(&buf, "{s} · {d}", .{ u.l.comments, m.detail_page }) catch unreachable;
    u.text(caption, 13, 1, muted);
    if (total == 0) u.text(u.l.no_comments, 13, 0, muted);
    if (first_visible) {
        for (d.comments, 0..) |comment, ci| drawComment(&u, comment, @intCast(200 + ci));
    } else if (u.button(3, u.l.previous_comments, secondary)) m.loadComments(m.detail_page - 1);
    if (m.comment_data != null) {
        for (last.comments, 0..) |comment, ci| drawComment(&u, comment, @intCast(30000 + m.detail_page * 100 + ci));
    }
    if (last.moreComments and u.button(1, u.l.load_more, secondary)) {
        m.loadComments(m.detail_page + 1);
        u.redraw();
    }
    if (m.more_failed) u.text(u.l.more_failed, 12, 0, c.VIVA_COLOR_DANGER);
    if (kind == .pulls) {
        const threads = if (m.thread_data) |page| page.value else d;
        drawThreads(&u, threads);
        if (m.thread_failed) u.text(u.l.threads_failed, 12, 0, c.VIVA_COLOR_DANGER);
        if (m.thread_pending != null) {
            u.text(u.l.loading, 12, 1, muted);
        } else {
            if (m.thread_page > 1 and u.button(61, u.l.previous, secondary)) m.loadThreads(m.thread_page - 1);
            if (threads.moreThreads and u.button(62, u.l.next, secondary)) m.loadThreads(m.thread_page + 1);
            if (threads.threadsFailed and u.button(63, u.l.refresh, secondary)) m.loadThreads(m.thread_page);
        }
    }
    return u.rc;
}
const CommentData = struct { instance: *Instance, comment: model.Comment };
fn commentCard(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    const data: *const CommentData = @ptrCast(@alignCast(raw.?));
    var u = Ui.init(ctx, data.instance);
    const comment = data.comment;
    var meta: [400]u8 = undefined;
    const date = comment.created[0..@min(comment.created.len, 10)];
    u.textColor(std.fmt.bufPrint(&meta, "{s}  ·  {s}", .{ comment.author, date }) catch unreachable, 12, 0.15, 1, tok(muted));
    drawDiscussionText(&u, comment.body, 13, 0);
    return u.rc;
}
fn drawComment(u: *Ui, comment: model.Comment, key: u32) void {
    var data = CommentData{ .instance = u.s, .comment = comment };
    cardStyle(u);
    if (u.rc == c.VIVA_OK) u.rc = c.viva_column(u.s.call, u.ctx, key, 0, 4, commentCard, &data);
}
fn cardStyle(u: *Ui) void {
    u.layout(.{
        .mask = c.VIVA_LAYOUT_PAD_TOP | c.VIVA_LAYOUT_PAD_RIGHT | c.VIVA_LAYOUT_PAD_BOTTOM | c.VIVA_LAYOUT_PAD_LEFT,
        .pad_top = 8,
        .pad_right = 10,
        .pad_bottom = 8,
        .pad_left = 10,
    });
    u.style(.{
        .mask = c.VIVA_STYLE_BACKGROUND | c.VIVA_STYLE_BORDER_WIDTH | c.VIVA_STYLE_BORDER_COLOR | c.VIVA_STYLE_RADIUS,
        .background = tok(c.VIVA_COLOR_CARD),
        .border_width = 1,
        .border_color = tok(c.VIVA_COLOR_BORDER),
        .radius = 6,
    });
}
fn parseHunkStart(line: Str, old_line: *u64, new_line: *u64) bool {
    const minus = std.mem.indexOfScalar(u8, line, '-') orelse return false;
    const plus = std.mem.indexOfScalarPos(u8, line, minus + 1, '+') orelse return false;
    const old_s = line[minus + 1 ..];
    const old_end = std.mem.indexOfAny(u8, old_s, ", ") orelse old_s.len;
    const new_s = line[plus + 1 ..];
    const new_end = std.mem.indexOfAny(u8, new_s, ", ") orelse new_s.len;
    old_line.* = std.fmt.parseInt(u64, old_s[0..old_end], 10) catch return false;
    new_line.* = std.fmt.parseInt(u64, new_s[0..new_end], 10) catch return false;
    return true;
}
fn drawThreadEntry(u: *Ui, thread: model.Thread, key_base: u32) void {
    var line_buf: [64]u8 = undefined;
    const line = if (thread.line > 0)
        std.fmt.bufPrint(&line_buf, "{s}{d}{s}", .{ u.l.thread_line_prefix, thread.line, u.l.thread_line_suffix }) catch u.l.thread_outdated
    else
        u.l.thread_outdated;
    var meta: [600]u8 = undefined;
    const date = thread.created[0..@min(thread.created.len, 10)];
    const prefix = if (thread.replyTo != 0) "↳ " else "";
    if (thread.path.len != 0 and thread.line > 0) {
        u.text(std.fmt.bufPrint(&meta, "{s}{s}  ·  {s}", .{ prefix, thread.author, date }) catch thread.author, 12, 1, muted);
        if (u.button(key_base, line, ghost)) {
            u.s.model.openFile(thread.path, thread.line);
        }
    } else {
        u.text(std.fmt.bufPrint(&meta, "{s}{s}  ·  {s}  ·  {s}", .{ prefix, thread.author, date, line }) catch thread.author, 12, 1, muted);
    }
    drawDiscussionText(u, thread.body, 14, key_base);
    u.divider();
}
// Review threads grouped by sorted file path, with replies nested directly under their root.
fn drawThreads(u: *Ui, d: model.Detail) void {
    u.divider();
    var roots: usize = 0;
    for (d.threads) |thread| if (thread.replyTo == 0) {
        roots += 1;
    };
    var buf: [96]u8 = undefined;
    u.text(std.fmt.bufPrint(&buf, "{s} ({d})", .{ u.l.review_threads, roots }) catch u.l.review_threads, 13, 1, muted);
    if (d.threadsFailed) {
        u.text(u.l.threads_failed, 12, 0, c.VIVA_COLOR_DANGER);
        return;
    }
    if (d.threads.len == 0) {
        u.text(u.l.no_review_threads, 13, 0, muted);
        return;
    }
    // Sort root thread indices by (path, id) so threads under the same file stay grouped.
    var order: [100]usize = undefined;
    var count: usize = 0;
    for (d.threads, 0..) |thread, i| {
        if (thread.replyTo == 0 and count < order.len) {
            order[count] = i;
            count += 1;
        }
    }
    var i: usize = 1;
    while (i < count) : (i += 1) {
        const cur = order[i];
        var j = i;
        while (j > 0) : (j -= 1) {
            const a = d.threads[order[j - 1]];
            const b = d.threads[cur];
            const cmp = std.mem.order(u8, a.path, b.path);
            if (cmp == .lt or (cmp == .eq and a.id <= b.id)) break;
            order[j] = order[j - 1];
        }
        order[j] = cur;
    }
    var drawn: [100]bool = @splat(false);
    var last: Str = "";
    var btn_key: u32 = 2000 + u.s.model.thread_page * 400;
    for (order[0..count]) |ri| {
        const root = d.threads[ri];
        drawn[ri] = true;
        if (root.path.len != 0 and !eq(root.path, last)) {
            last = root.path;
            btn_key += 1;
            if (u.button(btn_key, root.path, ghost)) {
                u.s.model.openFile(root.path, 1);
            }
        }
        btn_key += 1;
        drawThreadEntry(u, root, btn_key);
        for (d.threads, 0..) |reply, j| {
            if (j < drawn.len and !drawn[j] and reply.replyTo == root.id) {
                drawn[j] = true;
                btn_key += 1;
                drawThreadEntry(u, reply, btn_key);
            }
        }
    }
    // Render any orphan replies whose parent comment was outside the fetched window.
    for (d.threads, 0..) |thread, j| {
        if (j < drawn.len and drawn[j]) continue;
        if (thread.path.len != 0 and !eq(thread.path, last)) {
            last = thread.path;
            btn_key += 1;
            if (u.button(btn_key, thread.path, ghost)) {
                u.s.model.openFile(thread.path, 1);
            }
        }
        btn_key += 1;
        drawThreadEntry(u, thread, btn_key);
    }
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
fn draftContent(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    const source = u.s.form.body();
    if (source.len == 0) {
        u.text(u.l.empty_draft, 13, 1, muted);
        return u.rc;
    }
    u.s.markdown_budget = 128;
    drawDiscussionText(&u, source, 13, 0);
    return u.rc;
}
fn previewDraft(u: *Ui) void {
    u.layout(.{ .mask = c.VIVA_LAYOUT_HEIGHT | c.VIVA_LAYOUT_CLIP, .height = 116, .clip = 1 });
    if (u.rc == c.VIVA_OK) u.rc = c.viva_scroll(u.s.call, u.ctx, &.{ .size = @sizeOf(c.VivaScrollArgs), .key = 710, .flags = c.VIVA_SCROLL_FLAG_SCROLLBARS, .direction = c.VIVA_SCROLL_DIRECTION_VERTICAL, .gap = 5, .children = draftContent, .user = u.s }, null);
}
// Comment on a PR or issue; reviews only on a PR that is still open.
fn composer(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    const m = &u.s.model;
    if (u.s.clear_compose) {
        u.s.draft_preview = false;
        u.s.restore_draft = false;
    }
    if (u.s.draft_preview) {
        previewDraft(&u);
        if (u.button(3, u.l.edit_draft, ghost)) {
            u.s.draft_preview = false;
            u.s.restore_draft = true;
            u.redraw();
        }
        return u.rc;
    }
    const input = u.area(1, u.l.compose, if (u.s.clear_compose) "" else if (u.s.restore_draft) u.s.form.body() else null);
    u.s.restore_draft = false;
    u.s.clear_compose = false;
    if (m.acting != null or m.sync_failed or m.account_pending != null) return u.rc;
    u.flow(2, composerButtons);
    if (u.rc != c.VIVA_OK) return u.rc;
    const text = snapshot(input);
    if (text.len > model.max_body) {
        u.s.pressed = null;
        u.s.draft_preview = false;
        u.text(u.l.form_limit, 12, 0, c.VIVA_COLOR_DANGER);
        return u.rc;
    }
    if (u.s.draft_preview) {
        u.s.form.set(.body, text);
        u.redraw();
        return u.rc;
    }
    const pressed = u.s.pressed orelse return u.rc;
    u.s.pressed = null;
    // Comments and change requests need text; an approval may be empty.
    if (pressed != .approve and model.blank(text)) {
        if (pressed == .request_changes) {
            m.review_empty_error = true;
            u.redraw();
        }
        return u.rc;
    }
    m.review_empty_error = false;
    m.act(pressed, text, .merge, &u.s.form);
    u.redraw();
    return u.rc;
}
fn composerButtons(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    const m = &u.s.model;
    const state = m.detail.?.value.state;
    if (u.button(4, u.l.draft_preview, ghost)) u.s.draft_preview = true;
    if (u.button(1, if (m.detailKind() == .issues) u.l.send_reply else u.l.comment, secondary)) u.s.pressed = .comment;
    if (m.detailKind() == .pulls and live(state)) {
        if (u.button(2, u.l.approve, ghost)) u.s.pressed = .approve;
        if (u.button(3, u.l.request_changes, ghost)) u.s.pressed = .request_changes;
    }
    return u.rc;
}
fn mergeBody(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    const m = &u.s.model;
    const item = m.item() orelse return u.rc;
    var buf: [1024]u8 = undefined;
    var title: [128]u8 = undefined;
    u.text(std.fmt.bufPrint(&buf, "#{d}  {s}", .{ item.number, shortTitle(item.title, &title) }) catch item.title, 13, 2, fg);
    var base: Str = item.baseRef;
    if (m.detail) |d| {
        if (d.value.branch.len != 0) {
            u.text(d.value.branch, 12, 1, muted);
            if (std.mem.indexOf(u8, d.value.branch, "→ ")) |arrow| base = d.value.branch[arrow + "→ ".len ..];
        }
    }
    var options: [3]c.VivaStr = undefined;
    for (u.l.merge_methods, &options) |name, *option| option.* = str(name);
    const set: ?i32 = if (u.s.merge_reset) @backingInt(u.s.merge_method) else null;
    u.s.merge_reset = false;
    u.layout(.{ .mask = c.VIVA_LAYOUT_ITEMS, .items = c.VIVA_ALIGN_START });
    const value = u.choice(true, 1, u.l.merge_title, &options, set);
    if (value >= 0 and value < 3) u.s.merge_method = @fromBackingInt(@intCast(value));
    const method = u.l.merge_methods[@backingInt(u.s.merge_method)];
    u.text(std.fmt.bufPrint(&buf, "{s}{d}{s}{s}{s}{s}{s}", .{ u.l.merge_prefix, item.number, u.l.merge_into, base, u.l.merge_using, method, u.l.merge_end }) catch u.l.merge_title, 13, 0, fg);
    return u.rc;
}
fn checkoutBody(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    const m = &u.s.model;
    const item = m.item() orelse return u.rc;
    var buf: [512]u8 = undefined;
    var title: [128]u8 = undefined;
    u.text(std.fmt.bufPrint(&buf, "#{d}  {s}", .{ item.number, shortTitle(item.title, &title) }) catch item.title, 13, 2, fg);
    if (m.detail) |d| {
        if (d.value.branch.len != 0) u.text(d.value.branch, 12, 1, muted);
    }
    const preview = if (m.preview) |*p| p else return u.rc;
    u.text(std.fmt.bufPrint(&buf, "{s}{d}{s}", .{ u.l.checkout_prompt_prefix, item.number, u.l.checkout_prompt_suffix }) catch u.l.checkout_title, 13, 0, fg);
    u.text(preview.branch[0..preview.branch_len], 14, 0, fg);
    return u.rc;
}
fn checkoutFooter(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    if (u.button(1, u.l.cancel, ghost)) {
        u.s.model.preview = null;
        u.redraw();
    } else if (u.button(2, u.l.checkout_confirm, primary)) {
        u.s.model.act(.checkout, "", .merge, &u.s.form);
        u.redraw();
    }
    return u.rc;
}
fn mergeFooter(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    if (u.button(1, u.l.cancel, ghost)) {
        u.s.model.merge_open = false;
        u.redraw();
    } else if (u.button(2, u.l.confirm_merge, primary)) {
        u.s.model.merge_open = false;
        u.s.model.act(.merge, "", u.s.merge_method, &u.s.form);
        u.redraw();
    }
    return u.rc;
}
fn compareContent(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    const m = &u.s.model;
    const parsed = m.comparison orelse return u.rc;
    const diff = parsed.value;
    var buf: [4608]u8 = undefined;
    u.text(std.fmt.bufPrint(&buf, "{s} → {s}  ·  ↑{d} ↓{d}", .{ u.s.form.head(), diff.base, diff.ahead, diff.behind }) catch diff.base, 14, 0, fg);
    if (diff.partial) u.text(u.l.partial_diff, 12, 0, c.VIVA_COLOR_WARNING);
    for (diff.commits) |message| u.text(message, 13, 2, muted);
    u.divider();
    for (diff.files, 0..) |file, i| {
        const title = std.fmt.bufPrint(&buf, "+{d} −{d}  {s}", .{ file.additions, file.deletions, file.path }) catch file.path;
        if (file.patch.len == 0) {
            u.text(title, 13, 0, muted);
        } else if (u.button(@intCast(i + 1), title, c.VIVA_BUTTON_LINK)) m.showDiff(file.path, file.patch, 0);
    }
    return u.rc;
}
fn createBody(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    const m = &u.s.model;
    const f = &u.s.form;
    if (m.publication) |publication| {
        u.text(m.resolved(), 15, 0, fg);
        u.text(m.branchName(), 14, 0, fg);
        u.text(&publication.sha, 11, 0, muted);
        u.text(u.l.push_info, 13, 0, c.VIVA_COLOR_WARNING);
        return u.rc;
    }
    if (u.s.compare_open) {
        if (m.compare_failed) u.text(u.l.compare_failed, 13, 0, c.VIVA_COLOR_DANGER) else if (m.compare_pending != null) u.text(u.l.loading, 13, 1, muted) else {
            u.layout(.{ .mask = c.VIVA_LAYOUT_HEIGHT | c.VIVA_LAYOUT_CLIP, .height = 220, .clip = 1 });
            if (u.rc == c.VIVA_OK) u.rc = c.viva_scroll(u.s.call, u.ctx, &.{ .size = @sizeOf(c.VivaScrollArgs), .key = 711, .flags = c.VIVA_SCROLL_FLAG_SCROLLBARS, .direction = c.VIVA_SCROLL_DIRECTION_VERTICAL, .gap = 6, .children = compareContent, .user = u.s }, null);
        }
        return u.rc;
    }
    if (u.s.draft_preview) {
        u.text(m.resolved(), 12, 1, muted);
        u.text(f.title(), 16, 0, fg);
        var buf: [600]u8 = undefined;
        const branches = std.fmt.bufPrint(&buf, "{s} → {s}", .{ f.head(), if (f.base_len == 0) u.l.default_branch else f.base() }) catch unreachable;
        u.text(branches, 13, 0, muted);
        if (f.draft) u.text(u.l.draft, 12, 1, muted);
        previewDraft(&u);
        return u.rc;
    }
    const restore = u.s.restore_draft;
    u.s.restore_draft = false;
    f.overflow = false;
    const reset: ?Str = if (u.s.create_reset) "" else null;
    const prefill = m.branch_prefill;
    const head_init: ?Str = if (prefill and f.head().len == 0) m.branchName() else reset;
    const base_init: ?Str = if (prefill and f.base().len == 0 and m.branchBase().len != 0 and !eq(m.branchBase(), m.branchName())) m.branchBase() else reset;
    f.set(.title, snapshot(u.field(1, u.l.title, u.l.title, if (restore) f.title_buf[0..f.title_len] else reset)));
    f.set(.head, snapshot(u.field(2, u.l.head, u.l.head_hint, if (restore) f.head_buf[0..f.head_len] else head_init)));
    f.set(.base, snapshot(u.field(3, u.l.base, u.l.base_hint, if (restore) f.base_buf[0..f.base_len] else base_init)));
    f.set(.body, snapshot(u.area(4, u.l.description, if (restore) f.body() else reset)));
    const draft = u.choice(false, 5, u.l.draft, &.{}, if (u.s.create_reset) 0 else if (restore) @intFromBool(f.draft) else null);
    f.draft = draft == 1;
    u.s.create_reset = false;
    m.branch_prefill = false;
    if (!f.overflow and !m.sync_failed and m.acting == null and f.head_len != 0 and !eq(f.head(), f.base()) and u.button(6, u.l.compare, ghost)) {
        u.s.compare_open = true;
        m.compare(f);
        u.redraw();
    }
    if (f.overflow) u.text(u.l.form_limit, 12, 0, c.VIVA_COLOR_DANGER);
    if (f.head().len != 0 and eq(f.head(), f.base())) u.text(u.l.same_branch, 12, 0, c.VIVA_COLOR_DANGER);
    if (m.branch_len != 0 and !m.branch_published and eq(f.head(), m.branchName())) {
        var wbuf: [384]u8 = undefined;
        const warn = std.fmt.bufPrint(&wbuf, "{s}{s}{s}", .{ u.l.branch_unpublished_prefix, m.branchName(), u.l.branch_unpublished_suffix }) catch u.l.branch_unpublished_suffix;
        u.text(warn, 12, 0, c.VIVA_COLOR_WARNING);
    }
    if ((m.action == .create or m.action == .publish) and m.notice != .none) {
        var buf: [800]u8 = undefined;
        u.text(noticeText(&u, &buf), 13, 0, if (m.notice == .working) muted else if (m.notice == .done) c.VIVA_COLOR_SUCCESS else c.VIVA_COLOR_DANGER);
    }
    return u.rc;
}
fn createFooter(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    const m = &u.s.model;
    const f = &u.s.form;
    if (u.s.compare_open) {
        if (u.button(7, u.l.edit_draft, secondary)) {
            m.clearComparison();
            u.s.compare_open = false;
            u.s.restore_draft = true;
            u.redraw();
        }
        return u.rc;
    }
    if (m.publication != null) {
        if (u.button(1, u.l.cancel, ghost)) {
            m.publication = null;
            u.s.restore_draft = true;
            u.redraw();
        }
        if (m.account_pending == null and !m.sync_failed and u.button(2, u.l.confirm_push, primary)) {
            m.act(.publish, "", .merge, f);
            u.s.restore_draft = true;
            u.redraw();
        }
        return u.rc;
    }
    if (u.button(1, u.l.cancel, ghost)) {
        if (m.notice == .previewing) m.cancelAct();
        u.s.create_open = false;
        u.redraw();
    }
    if (m.acting != null or f.overflow or m.sync_failed or m.account_pending != null) return u.rc;
    if (u.button(4, if (u.s.draft_preview) u.l.edit_draft else u.l.draft_preview, ghost)) {
        u.s.restore_draft = u.s.draft_preview;
        u.s.draft_preview = !u.s.draft_preview;
        u.redraw();
    }
    const needs_publish = m.branch_len != 0 and !m.branch_published and eq(f.head(), m.branchName());
    if (needs_publish and !u.s.draft_preview and u.button(3, u.l.publish_branch, secondary)) {
        m.previewPublish();
        u.redraw();
    }
    const ready = !needs_publish and m.branch_pending == null and f.title().len != 0 and f.head().len != 0 and !eq(f.head(), f.base());
    if (ready and u.button(2, u.l.create, primary)) {
        m.act(.create, "", .merge, f);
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
    if (m.toast) |act_done| {
        m.toast = null;
        var tbuf: [128]u8 = undefined;
        const msg = if (act_done == .create)
            std.fmt.bufPrint(&tbuf, "{s} #{d}", .{ u.l.done[@backingInt(act_done)], m.notice_number }) catch u.l.done[@backingInt(act_done)]
        else
            u.l.done[@backingInt(act_done)];
        m.notify("info", msg);
    }
    const sub_list = m.kind == .files or m.kind == .checks;
    const repo_list = m.view == .repository and m.selected == null and m.parent == 0 and !sub_list;
    // Before account restoration an editor has no selection yet. Only the
    // sidebar owns list search: Viva rejects a second page-wide shortcut.
    const list_controls = m.editor_number == 0 and m.selected == null and !sub_list;
    if (list_controls and u.shortcut(30, "f")) {
        u.s.search_open = true;
        u.s.focus_search = true;
        m.filter_open = false;
        u.redraw();
    }
    if (u.rc == c.VIVA_OK) {
        u.rc = c.viva_draw(u.s.call, u.ctx, &.{ .size = @sizeOf(c.VivaDrawArgs), .on_paint = observeSurface, .user = u.s, .owner = m.owner, .generation = u.s.generation });
    }
    if (u.s.account_open and u.dialog(account_dialog, u.l.account, accountBody, accountFooter)) {
        m.cancelAccount();
        u.s.account_open = false;
    }
    if (u.s.color_open and u.dialog(color_dialog, u.l.colors, colorBody, colorFooter)) u.s.color_open = false;
    if (m.account_error or !m.account_known or m.login_len == 0 or (m.account_pending != null and m.account_action != .status)) {
        if (m.account_pending != null) {
            u.text(u.l.loading, 14, 1, muted);
            if (!u.s.account_open and u.button(34, u.l.cancel, ghost)) {
                m.cancelAccount();
                u.redraw();
            }
        } else {
            u.text(if (m.account_error) u.l.account_failed else u.l.signed_out, 14, 0, muted);
            if (u.button(31, u.l.account, secondary)) {
                u.s.account_open = true;
                u.s.logout_confirm = false;
                u.redraw();
            }
            if (u.button(32, u.l.sync, ghost)) {
                m.account(.status);
                u.redraw();
            }
        }
        return u.rc;
    }
    if (m.prefs_error or m.sync_failed) {
        u.text(if (m.sync_failed) u.l.account_failed else u.l.prefs_error, 13, 0, c.VIVA_COLOR_DANGER);
        if (u.button(33, u.l.sync, ghost)) m.account(.status);
    }
    if (repo_list) u.rowGap(3, 4, repoBar) else u.row(2, topBar);
    u.divider();
    if (repo_list and u.s.add_open) {
        u.row(4, addForm);
        if (u.s.add_error) u.text(u.l.repo_invalid, 12, 0, c.VIVA_COLOR_DANGER);
    }
    if (list_controls and u.s.search_open) u.row(7, searchBar);
    if (m.parent != 0 and m.selected == null) u.row(8, listBack);
    if (m.selected != null) u.flow(9, actions);
    if (m.editor_failed) u.text(u.l.editor_failed, 13, 0, c.VIVA_COLOR_DANGER);
    if (m.notice != .none) u.row(10, noticeRow);
    if (m.view == .inbox and m.inbox_failed_len != 0) {
        var fbuf: [800]u8 = undefined;
        const raw_failed = m.failedRepos();
        const max_list = fbuf.len -| (u.l.failed_prefix.len + u.l.failed_suffix.len + 4);
        const clipped = if (raw_failed.len > max_list) raw_failed[0..boundary(raw_failed, max_list)] else raw_failed;
        const ellipsis: Str = if (clipped.len < raw_failed.len) "…" else "";
        const failed = std.fmt.bufPrint(&fbuf, "{s}{s}{s}{s}", .{ u.l.failed_prefix, clipped, ellipsis, u.l.failed_suffix }) catch raw_failed;
        u.text(failed, 12, 0, c.VIVA_COLOR_DANGER);
    }
    if (m.selected == null and (m.inboxStyle() or m.kind == .files)) {
        if (m.pageOf()) |page| {
            var pbuf: [512]u8 = undefined;
            var plen: usize = 0;
            var any_partial = false;
            for (page.items) |it| {
                if (!it.partial) continue;
                any_partial = true;
                const rname = if (it.repo.len != 0) it.repo else m.resolved();
                if (rname.len == 0 or std.mem.indexOf(u8, pbuf[0..plen], rname) != null) continue;
                const sep: Str = if (plen > 0) ", " else "";
                if (plen + sep.len + rname.len > pbuf.len) break;
                @memcpy(pbuf[plen .. plen + sep.len], sep);
                plen += sep.len;
                @memcpy(pbuf[plen .. plen + rname.len], rname);
                plen += rname.len;
            }
            if (any_partial and plen > 0) {
                var obuf: [640]u8 = undefined;
                const warn = std.fmt.bufPrint(&obuf, "{s}{s}{s}", .{ u.l.partial_prefix, pbuf[0..plen], u.l.partial_suffix }) catch pbuf[0..plen];
                u.text(warn, 12, 0, c.VIVA_COLOR_WARNING);
            }
        }
    }
    var buf: [256]u8 = undefined;
    const repo = m.resolved();
    const title = if (m.kind == .files and m.parent != 0)
        std.fmt.bufPrint(&buf, "{s}  ·  PR #{d}  ·  {s}", .{ repo, m.parent, u.l.files }) catch unreachable
    else if (m.kind == .checks and m.parent != 0)
        std.fmt.bufPrint(&buf, "{s}  ·  PR #{d}  ·  {s}", .{ repo, m.parent, u.l.checks }) catch unreachable
    else
        "";
    if (title.len != 0) u.text(title, 13, 1, muted);
    u.divider();
    switch (m.phase) {
        .idle, .loading => u.text(u.l.loading, 14, 1, muted),
        .cancelled => u.text(u.l.cancelled, 14, 0, muted),
        .failed => u.text(u.l.failed, 14, 0, c.VIVA_COLOR_DANGER),
        .busy => u.text(u.l.busy, 14, 0, c.VIVA_COLOR_WARNING),
        .invalid => u.text(u.l.invalid, 14, 0, c.VIVA_COLOR_DANGER),
        .malformed => u.text(u.l.malformed, 14, 0, c.VIVA_COLOR_DANGER),
        .ready => if (m.detail) |d| {
            if (u.s.body_seq != m.detail_seq) {
                u.s.body_seq = m.detail_seq;
                u.s.commits_open = false;
                u.s.metadata_open = false;
                u.s.body_start = 0;
            }
            if (m.kind == .files and u.s.wide_detail) {
                u.flex();
                if (u.rc == c.VIVA_OK) u.rc = c.viva_row(u.s.call, ctx, 19, 0, 12, fileColumns, u.s);
                // Selecting another file or page invalidates the borrowed detail.
                return u.rc;
            }
            detailScroll(&u);
            // Do not release the detail while its scroll callback is borrowing it.
            if (u.s.next_section) |section| {
                u.s.next_section = null;
                u.resetFilter();
                m.load(m.detailRepo(), section, 1, m.editor_number);
                u.redraw();
                return u.rc;
            }
            if (u.s.commits_open) return u.rc;
            const kind = m.detailKind();
            if (d.value.body.len > chunk_bytes and (m.kind == .files or (kind != .issues and kind != .pulls))) u.row(12, parts);
            if (m.kind != .files and (kind == .pulls or kind == .issues)) {
                if (m.review_empty_error) u.text(u.l.review_needs_body, 12, 0, c.VIVA_COLOR_DANGER);
                u.column(11, composer);
            }
        } else {
            if (m.kind == .files) fileFilter(&u);
            showList(&u);
        },
    }
    if (m.preview != null and u.dialog(checkout_dialog, u.l.checkout_title, checkoutBody, checkoutFooter)) m.preview = null;
    if (m.merge_open and u.dialog(merge_dialog, u.l.merge_title, mergeBody, mergeFooter)) m.merge_open = false;
    if (u.s.create_open and u.dialog(create_dialog, if (m.publication != null) u.l.publish_branch else u.l.new_pr, createBody, createFooter)) {
        if (m.notice == .previewing) m.cancelAct();
        m.publication = null;
        m.clearComparison();
        u.s.compare_open = false;
        u.s.create_open = false;
    }
    return u.rc;
}
fn draw(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    const m = &u.s.model;
    if (m.stopped or m.invoke == null) return c.VIVA_ERR_NOT_ACTIVE;
    model.sync(u.s);
    refreshVisible(u.s);
    u.layout(.{ .mask = c.VIVA_LAYOUT_PAD_TOP | c.VIVA_LAYOUT_PAD_LEFT | c.VIVA_LAYOUT_PAD_RIGHT | c.VIVA_LAYOUT_PAD_BOTTOM | c.VIVA_LAYOUT_CLIP, .pad_top = 8, .pad_left = 10, .pad_right = 10, .pad_bottom = 8, .clip = 1 });
    if (u.rc != c.VIVA_OK) return u.rc;
    return c.viva_column(u.s.call, ctx, 1, 1, 8, body, raw);
}
fn stop(raw: ?*anyopaque) callconv(.c) Status {
    model.detach(Instance.from(raw));
    Instance.from(raw).model.stop();
    return c.VIVA_OK;
}
fn destroy(raw: ?*anyopaque) callconv(.c) Status {
    const s = Instance.from(raw);
    model.detach(s);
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
    for (icon_specs, 0..) |spec, i| {
        s.paint_icons[i] = .{ .call = call, .cmds = spec.cmds, .view_box = spec.view_box, .stroke = spec.stroke, .size = spec.size };
    }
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
