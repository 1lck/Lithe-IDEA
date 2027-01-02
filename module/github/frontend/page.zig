//! The page of one pull request or issue: its header, and a tab each for the
//! description, the history, the changes, the build artifacts and the checks.
const std = @import("std");
const model = @import("model.zig");
const reader = @import("reader.zig");
const tr = @import("i18n.zig");
const ui = @import("ui.zig");
const code = @import("code.zig");
const document = @import("document.zig");
const dialogs = @import("dialogs.zig");
const c = ui.c;
const Str = ui.Str;
const Ui = ui.Ui;
const Piece = ui.Piece;
const tok = ui.tok;
const muted = ui.muted;
const fg = ui.fg;
const eq = ui.eq;
const edge = 16;
const body_font = 14;
const more_menu = 9;
const checkout_menu = 12;
const write_popover = 13;

/// draw fills the surface with what this view reads.
pub fn draw(u: *Ui) void {
    const s = u.s;
    const m = &s.model;
    const pull = m.kind == .pulls;
    const r = &m.pr;
    if (pull) {
        // A commit that was picked from a menu replaces the files the menu was drawn with.
        if (s.pick_commit) |index| {
            s.pick_commit = null;
            const commits = if (m.detail) |d| d.value.commits else &.{};
            if (index == 0) r.showCommit(m, "") else if (index <= commits.len) r.showCommit(m, commits[commits.len - index].oid);
        }
        r.need(m);
    }
    u.layout(.{ .mask = c.VIVA_LAYOUT_PAD_LEFT | c.VIVA_LAYOUT_PAD_RIGHT | c.VIVA_LAYOUT_PAD_TOP | c.VIVA_LAYOUT_PAD_BOTTOM, .pad_left = edge, .pad_right = edge - 4, .pad_top = if (s.compact) 6 else 10, .pad_bottom = if (s.compact) 6 else 9 });
    u.call(.column, 1, if (s.compact) 0 else 4, header, {});
    u.divider();
    if (pull) {
        u.bar(edge, 7);
        u.call(.row, 2, 8, tabs, {});
        u.divider();
    }
    messages(u);
    if (m.detail == null) {
        u.pad(edge, 16);
        u.call(.column, 4, 8, waiting, {});
        return;
    }
    s.top_row = std.math.maxInt(u32);
    // The comment button floats over the corner of whatever is shown.
    u.layout(.{ .mask = c.VIVA_LAYOUT_GROW | c.VIVA_LAYOUT_BASIS | c.VIVA_LAYOUT_MIN_HEIGHT, .grow = 1 });
    if (s.apart) u.call(.column, 5, 0, stacked, {}) else u.over(5, .{ .corner = true, .x = 18, .y = 16 }, content);
    if (pull and r.tab != .summary and s.top_row != std.math.maxInt(u32)) setCompact(u, s.top_row != 0);
    if (m.acting == null) {
        if (pull and u.shortcut(50, c.VIVA_MODIFIER_SHIFT, "c")) u.copy(m.detail.?.value.url);
        if (pull and u.shortcut(51, c.VIVA_MODIFIER_SHIFT, "k")) u.copy(u.fmt("#{d}", .{m.editor_number}));
    }
    dialogs.pullRequest(u);
}
fn setCompact(u: *Ui, on: bool) void {
    if (u.s.compact == on) return;
    u.s.compact = on;
    u.redraw();
}
fn waiting(u: *Ui, _: void) void {
    const m = &u.s.model;
    switch (m.phase) {
        .idle, .loading, .ready => u.text(u.l.loading, 13.5, 1, muted),
        else => |phase| {
            u.text(switch (phase) {
                .cancelled => u.l.cancelled,
                .busy => u.l.busy,
                .malformed => u.l.malformed,
                else => u.l.failed,
            }, 13.5, 0, ui.danger);
            u.middle();
            u.call(.row, 1, 0, again, {});
        },
    }
}
fn again(u: *Ui, _: void) void {
    if (!u.tool(1, .refresh, u.l.refresh, .{})) return;
    u.s.model.refresh();
    u.redraw();
}
// What the last action did, under the tabs where it does not move the buttons.
fn messages(u: *Ui) void {
    const m = &u.s.model;
    if (m.notice != .none) {
        u.bar(edge, 7);
        u.call(.row, 30, 6, dialogs.notice, {});
        u.divider();
    }
    if (dialogs.hasReviewNote(u)) {
        u.bar(edge, 7);
        u.call(.row, 31, 6, dialogs.reviewNote, {});
        u.divider();
    }
    const failed: Str = if (m.editor_failed) u.l.editor_failed else if (m.viewed_failed) u.l.viewed_failed else if (m.detail != null and m.phase != .ready and m.phase != .loading) u.l.failed else return;
    u.pad(edge, 7);
    u.call(.column, 32, 0, struct {
        fn run(inner: *Ui, text: Str) void {
            inner.text(text, 13, 0, ui.danger);
        }
    }.run, failed);
    u.divider();
}

fn header(u: *Ui, _: void) void {
    if (u.s.compact) {
        u.middle();
        u.call(.row, 1, 6, compactTop, {});
        if (u.s.model.about()) |d| {
            u.middle();
            u.call(.row, 2, 7, compactMeta, d);
        }
        return;
    }
    const m = &u.s.model;
    u.middle();
    u.call(.row, 1, 6, fullTop, {});
    const d = m.about() orelse return;
    u.pad(0, 1);
    u.call(.column, 2, 0, title, d.title);
    u.layout(.{ .mask = c.VIVA_LAYOUT_MIN_HEIGHT | c.VIVA_LAYOUT_ITEMS, .min_height = 28, .items = c.VIVA_ALIGN_CENTER });
    u.call(.row, 3, 6, authorLine, d);
    if (m.kind != .pulls or d.headRef.len == 0) return;
    u.layout(.{ .mask = c.VIVA_LAYOUT_MIN_HEIGHT | c.VIVA_LAYOUT_ITEMS, .min_height = 34, .items = c.VIVA_ALIGN_CENTER });
    u.call(.row, 4, 7, branchLine, d);
}
fn title(u: *Ui, text: Str) void {
    u.textColor(text, 16, ui.semibold, 3, tok(fg));
}
fn number(u: *Ui, long: bool) void {
    const m = &u.s.model;
    const name = if (long) u.fmt("{s} #{d}", .{ m.repo(), m.editor_number }) else u.fmt("#{d}", .{m.editor_number});
    const about = m.about();
    const state = if (about) |d| d.state else "";
    const url = if (about) |d| d.url else "";
    var text = ui.label(name, 13, 0, tok(muted));
    text.shrink = 1;
    text.hot = tok(fg);
    text.space = 4;
    if (long) u.tip(url);
    if (u.press(1, name, &.{ if (state.len == 0 or ui.live(state)) ui.gap(0) else ui.glyph(ui.stateIcon(state, m.kind == .pulls), 14, ui.stateColor(state)), text, ui.glyph(.out, 11, tok(muted)) }, .{ .pad = 0, .height = 26 }) and url.len != 0) m.openUrl(url);
}
fn fullTop(u: *Ui, _: void) void {
    number(u, true);
    u.spacer();
    actions(u);
}
fn compactTop(u: *Ui, _: void) void {
    number(u, false);
    u.flex();
    if (u.s.model.about()) |d| u.textColor(d.title, 13, ui.semibold, 1, tok(fg));
    actions(u);
}
fn authorLine(u: *Ui, d: model.Detail) void {
    const m = &u.s.model;
    const when = u.fmt("· {s}{s}", .{ u.l.updated, u.ago(d.updatedAt) });
    u.line(u.fmt("{s} {s}", .{ d.author, when }), &.{ u.face(d.author, 16), ui.label(d.author, 13, ui.semibold, tok(fg)), ui.label(when, 13, 0, tok(muted)) }, .{ .pad = 0, .height = 24 });
    u.spacer();
    if (m.kind != .pulls or u.s.root().width < 480) return;
    const command = u.fmt("gh pr checkout {d}", .{m.editor_number});
    var text = ui.code(command, 12.5, tok(muted));
    text.hot = tok(fg);
    if (u.press(9, u.l.copy_checkout, &.{text}, .{ .pad = 4, .height = 24, .tip = u.l.copy_checkout })) u.copy(command);
}
fn branches(u: *Ui, key: u32, d: model.Detail) void {
    const conflict = eq(d.mergeable, "conflicting");
    var base = ui.code(d.baseRef, 12.5, if (conflict) ui.amber else tok(fg));
    base.space = 5;
    var head = ui.code(d.headRef, 12.5, ui.faint);
    head.shrink = 1;
    head.hot = tok(fg);
    if (u.press(key, u.fmt("{s} ← {s}", .{ d.baseRef, d.headRef }), &.{ base, if (conflict) ui.glyph(.alert, 14, ui.amber) else ui.gap(0), ui.glyph(.arrow_left, 13, ui.faint), head }, .{ .pad = 0, .height = 24, .tip = if (conflict) u.fmt("{s}{s}{s}", .{ u.l.conflict_with, d.baseRef, u.l.conflict_end }) else u.l.copy_branch })) u.copy(d.headRef);
}
fn size(u: *Ui, d: model.Detail, long: bool) void {
    if (u.s.model.detail == null) {
        // The list does not know how many files there are, nor always the lines.
        if (d.additions + d.deletions == 0) return;
        const counts = ui.changes(u, d.additions, d.deletions, 12.5);
        return u.line(u.fmt("{s} {s}", .{ counts[0].text, counts[1].text }), &counts, .{ .pad = 4, .height = 24 });
    }
    const counts = ui.changes(u, d.additions, d.deletions, 12.5);
    const files = if (long) u.fmt("{d}{s}", .{ d.changedFiles, if (d.changedFiles == 1) u.l.one_file else u.l.many_files }) else u.fmt("{d}", .{d.changedFiles});
    u.line(u.fmt("{s} {s} {s}", .{ files, counts[0].text, counts[1].text }), &.{ ui.glyph(.file, 14, tok(muted)), ui.label(files, 13, 0, tok(muted)), counts[0], counts[1] }, .{ .pad = 4, .height = 24 });
}
fn branchLine(u: *Ui, d: model.Detail) void {
    branches(u, 8, d);
    u.spacer();
    size(u, d, true);
}
fn compactMeta(u: *Ui, d: model.Detail) void {
    const when = u.ago(d.updatedAt);
    u.line(when, &.{ u.face(d.author, 15), ui.label(when, 12.5, 0, tok(muted)) }, .{ .pad = 0, .height = 22 });
    if (u.s.model.kind != .pulls or d.headRef.len == 0) return;
    u.line("", &.{ui.gap(1)}, .{ .pad = 0, .height = 14, .width = 1, .back = tok(c.VIVA_COLOR_BORDER) });
    branches(u, 8, d);
    u.spacer();
    size(u, d, false);
}

fn actions(u: *Ui) void {
    const s = u.s;
    const m = &s.model;
    const wide = s.root().width >= 620;
    const d = if (m.detail) |*d| &d.value else {
        if (m.pending != null and u.iconButton(28, .close, u.l.cancel)) {
            m.cancelPending();
            u.redraw();
        }
        return;
    };
    const free = m.acting == null and m.account_pending == null and !m.sync_failed;
    if (m.kind == .pulls) {
        if (eq(d.state, "draft")) {
            if (u.tool(20, .pull, u.l.mark_ready, .{ .main = true }) and free) m.act(.ready, "", .merge, &s.form);
        } else if (m.canMerge()) {
            if (u.tool(21, .merged, u.l.merge, .{ .main = true }) and free) {
                m.merge_open = true;
                s.merge_reset = true;
                u.clearNotice();
                u.redraw();
            }
        }
        if (m.reviews != null and ui.live(d.state)) if (m.reviewOf(m.repo(), m.editor_number)) |record| {
            const name = u.l.review_pills[@backingInt(record.state)];
            if (u.tool(22, .ai, if (name.len == 0) u.l.ai_review else name, .{ .named = wide, .color = dialogs.reviewColor(record.state) })) {
                m.pr.tab = .summary;
                s.scroll_top = true;
                u.redraw();
            }
        } else if (u.tool(22, .ai, u.l.ai_review, .{ .named = wide }) and m.review_pending == null) {
            m.startReview(d.title);
            m.pr.tab = .summary;
            s.scroll_top = true;
            u.redraw();
        };
        if (u.tool(23, .branch, u.l.checkout, .{ .named = wide, .menu = true })) {
            s.checkout_open = !s.checkout_open;
            u.redraw();
        }
        if (s.checkout_open and u.popover(checkout_menu, 23, .{ .width = ui.menu_width, .padding = ui.menu_padding }, checkoutRows)) {
            s.checkout_open = false;
            u.redraw();
        }
    }
    if (u.iconButton(24, .more, u.l.more)) {
        s.menu_open = !s.menu_open;
        u.redraw();
    }
    if (s.menu_open and u.popover(more_menu, 24, .{ .width = ui.menu_width, .padding = ui.menu_padding }, moreRows)) {
        s.menu_open = false;
        u.redraw();
    }
}
fn checkoutRows(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) ui.Status {
    var u = Ui.init(ctx, raw);
    const m = &u.s.model;
    var picked = false;
    if (m.canCheckout() and m.acting == null and u.item(1, .branch, u.l.checkout_here, .{ .help = u.l.checkout_here_help })) {
        m.previewCheckout();
        picked = true;
    }
    if (u.item(2, .copy, u.l.copy_checkout, .{})) {
        u.copy(u.fmt("gh pr checkout {d}", .{m.editor_number}));
        picked = true;
    }
    if (u.item(3, .copy, u.l.copy_branch, .{})) {
        u.copy(m.detail.?.value.headRef);
        picked = true;
    }
    if (picked) {
        u.s.checkout_open = false;
        u.redraw();
    }
    return u.rc;
}
fn menuLine(u: *Ui, key: u32) void {
    u.pad(0, 4);
    u.call(.column, key, 0, struct {
        fn run(inner: *Ui, _: void) void {
            inner.divider();
        }
    }.run, {});
}
fn moreRows(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) ui.Status {
    var u = Ui.init(ctx, raw);
    const s = u.s;
    const m = &s.model;
    const d = (m.detail orelse return u.rc).value;
    const pull = m.kind == .pulls;
    const free = m.acting == null and m.account_pending == null and !m.sync_failed;
    var picked = false;
    if (u.item(1, .refresh, u.l.refresh, .{})) {
        m.refresh();
        picked = true;
    }
    if (pull and m.review_pending == null) {
        if (u.item(2, .comment, u.l.ask, .{ .help = u.l.ask_help })) {
            m.converse(.ask);
            picked = true;
        }
        if (u.item(3, .book, u.l.explain, .{ .help = u.l.explain_help })) {
            m.converse(.explain);
            picked = true;
        }
        if (ui.live(d.state) and u.item(4, .wrench, u.l.fix, .{})) {
            m.converse(.fix);
            picked = true;
        }
    }
    if (pull and m.reviews != null and u.item(5, .settings, u.l.review_settings, .{})) {
        dialogs.openReviewSettings(&u);
        picked = true;
    }
    menuLine(&u, 20);
    if (u.item(6, .out, u.l.on_github, .{})) {
        m.openUrl(d.url);
        picked = true;
    }
    if (u.item(7, .link, u.l.copy, .{ .chord = if (pull) "⇧⌘C" else "" })) {
        u.copy(d.url);
        picked = true;
    }
    if (u.item(8, .hash, u.l.copy_number, .{ .chord = if (pull) "⇧⌘K" else "" })) {
        u.copy(u.fmt("#{d}", .{m.editor_number}));
        picked = true;
    }
    if (m.embedded and u.item(9, .tab, u.l.own_tab, .{})) {
        m.openTab();
        picked = true;
    }
    if (free and !eq(d.state, "merged")) {
        menuLine(&u, 21);
        if (pull and eq(d.state, "open") and u.item(10, .draft, u.l.to_draft, .{})) {
            m.act(.draft, "", .merge, &s.form);
            picked = true;
        }
        if (ui.live(d.state)) {
            if (u.item(11, .closed, if (pull) u.l.close_pull else u.l.close_issue, .{ .color = tok(ui.danger) })) {
                s.close_open = true;
                picked = true;
            }
        } else if (u.item(12, .refresh, u.l.reopen, .{})) {
            m.act(.reopen, "", .merge, &s.form);
            picked = true;
        }
    }
    if (picked) {
        s.menu_open = false;
        u.redraw();
    }
    return u.rc;
}

fn tabs(u: *Ui, _: void) void {
    const m = &u.s.model;
    u.pad(2, 2);
    u.style(.{ .mask = c.VIVA_STYLE_BACKGROUND | c.VIVA_STYLE_RADIUS, .background = tok(c.VIVA_COLOR_MUTED), .radius = 8 });
    u.call(.row, 1, 0, tabButtons, {});
    u.spacer();
    const d = (m.detail orelse return).value;
    if (d.checksTotal == 0) return;
    const on = m.pr.tab == .checks;
    const state: struct { ui.Icon, ui.Color, Str, u64 } = if (d.checksFailed != 0)
        .{ .failed, ui.red, u.l.checks_total[0], d.checksFailed }
    else if (d.checksPending != 0)
        .{ .clock, ui.amber, u.l.checks_total[1], d.checksPending }
    else
        .{ .passed, ui.green, u.l.checks_total[2], 0 };
    const name = u.counted(state[2], state[3], d.checksTotal);
    var text = ui.label(name, 13, 0, tok(if (on) fg else muted));
    text.hot = tok(fg);
    text.shrink = 1;
    if (u.press(2, name, &.{ ui.glyph(state[0], 14, state[1]), text }, .{ .pad = 8, .on = on })) {
        m.pr.tab = if (on) .summary else .checks;
        u.redraw();
    }
}
fn tabButtons(u: *Ui, _: void) void {
    const r = &u.s.model.pr;
    for (u.l.parts, 0..) |name, i| {
        const tab: reader.Tab = @fromBackingInt(@intCast(i));
        const on = r.tab == tab;
        var text = ui.label(name, 13.5, if (on) ui.medium else 0, tok(if (on) fg else muted));
        text.hot = tok(fg);
        if (u.press(@intCast(i + 1), name, &.{text}, .{ .height = 25, .pad = 12, .center = true, .radius = 6, .border = on, .back = if (on) tok(c.VIVA_COLOR_BACKGROUND) else null }) and !on) {
            r.tab = tab;
            u.redraw();
        }
    }
}

fn content(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) ui.Status {
    var u = Ui.init(ctx, raw);
    u.call(.column, 1, 0, part, {});
    u.call(.column, 2, 0, floating, {});
    return u.rc;
}
// Without a layout of its own the button has a line below.
fn stacked(u: *Ui, _: void) void {
    u.layout(.{ .mask = c.VIVA_LAYOUT_GROW | c.VIVA_LAYOUT_BASIS | c.VIVA_LAYOUT_MIN_HEIGHT, .grow = 1 });
    u.call(.column, 1, 0, part, {});
    u.layout(.{ .mask = c.VIVA_LAYOUT_JUSTIFY | c.VIVA_LAYOUT_PAD_RIGHT | c.VIVA_LAYOUT_PAD_TOP | c.VIVA_LAYOUT_PAD_BOTTOM, .justify = c.VIVA_ALIGN_END, .pad_right = 18, .pad_top = 6, .pad_bottom = 8 });
    u.call(.row, 2, 0, floating, {});
}
fn floating(u: *Ui, _: void) void {
    const s = u.s;
    if (u.press(1, u.l.compose, &.{ui.glyph(.chat, 16, tok(fg))}, .{ .height = 32, .width = 32, .pad = 0, .center = true, .radius = 16, .border = true, .back = tok(c.VIVA_COLOR_BACKGROUND), .tip = u.l.compose })) {
        s.write_open = !s.write_open;
        s.restore_draft = true;
        u.redraw();
    }
    if (s.write_open and u.popover(write_popover, 1, .{ .width = @min(440, @max(260, s.root().width - 40)), .padding = 10, .up = true }, writeBody)) {
        s.write_open = false;
        u.redraw();
    }
}
fn writeBody(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) ui.Status {
    var u = Ui.init(ctx, raw);
    u.call(.column, 1, 8, dialogs.composer, {});
    return u.rc;
}
fn part(u: *Ui, _: void) void {
    const s = u.s;
    const m = &s.model;
    if (m.kind == .pulls) switch (m.pr.tab) {
        .activity => return history(u),
        .code => return code.draw(u),
        .summary, .artifacts, .checks => {},
    };
    if (u.rc != c.VIVA_OK) return;
    var state = c.VivaScrollState{ .size = @sizeOf(c.VivaScrollState) };
    const top: u32 = if (s.scroll_top) c.VIVA_SCROLL_FLAG_SET_OFFSET else 0;
    s.scroll_top = false;
    u.rc = c.viva_scroll(u.s.call, u.ctx, &.{ .size = @sizeOf(c.VivaScrollArgs), .key = 10 + @as(u32, @backingInt(m.pr.tab)), .flags = c.VIVA_SCROLL_FLAG_SCROLLBARS | top, .direction = c.VIVA_SCROLL_DIRECTION_VERTICAL, .grow = 1, .children = scrolled, .user = s }, &state);
    if (state.offset > 48 and state.content - state.viewport > 120) setCompact(u, true) else if (state.offset < 2) setCompact(u, false);
    if (state.content - state.viewport > 0 and lookAgain(s, state.offset)) u.redraw();
}
// Viva tells the offset of the frame before, so the last step of scrolling takes
// one more frame to arrive. Two pages side by side draw each other's extra
// frames again, so there is an end to them until nothing was drawn for a while.
fn lookAgain(s: *model.Instance, offset: f32) bool {
    const now = std.Io.Clock.awake.now(std.Io.Threaded.global_single_threaded.io()).toMilliseconds();
    const moved = offset != s.offset;
    if (moved or now - s.drawn_ms > 500) s.looks = 0;
    s.offset = offset;
    s.drawn_ms = now;
    s.looked = moved or (!s.looked and s.looks < 30);
    if (s.looked and !moved) s.looks += 1;
    return s.looked;
}
fn scrolled(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) ui.Status {
    var u = Ui.init(ctx, raw);
    const m = &u.s.model;
    u.layout(.{ .mask = c.VIVA_LAYOUT_PAD_LEFT | c.VIVA_LAYOUT_PAD_RIGHT | c.VIVA_LAYOUT_PAD_TOP | c.VIVA_LAYOUT_PAD_BOTTOM, .pad_left = edge, .pad_right = edge + 4, .pad_top = 10, .pad_bottom = 64 });
    if (m.kind != .pulls) u.call(.column, 1, 14, issue, {}) else switch (m.pr.tab) {
        .artifacts => u.call(.column, 2, 0, artifacts, {}),
        .checks => u.call(.column, 3, 0, checks, {}),
        else => u.call(.column, 4, 10, summary, {}),
    }
    return u.rc;
}

fn summary(u: *Ui, _: void) void {
    const s = u.s;
    const m = &s.model;
    const d = m.detail.?.value;
    if (m.reviewOf(m.repo(), m.editor_number)) |record| {
        u.pad(14, 11);
        u.style(.{ .mask = c.VIVA_STYLE_BORDER_WIDTH | c.VIVA_STYLE_BORDER_COLOR | c.VIVA_STYLE_RADIUS, .border_width = 1, .border_color = tok(c.VIVA_COLOR_BORDER), .radius = 10 });
        u.call(.column, 1, 8, dialogs.reviewCard, record);
    }
    u.middle();
    u.call(.row, 2, 0, aboutHead, {});
    if (!s.about_closed) {
        if (model.blank(d.body)) u.text(u.l.no_body, body_font, 1, muted) else document.draw(u, 3, d.body, m.repo(), body_font);
    }
    if (d.labels.len + d.reviewers.len + d.assignees.len + d.milestone.len == 0 and (d.linkedIssues == null or d.linkedIssues.?.len == 0)) return;
    u.layout(.{ .mask = c.VIVA_LAYOUT_PAD_TOP, .pad_top = 10 });
    u.call(.column, 4, 4, facts, d);
}
fn aboutHead(u: *Ui, _: void) void {
    var text = ui.label(u.l.description, 13, 0, tok(muted));
    text.hot = tok(fg);
    if (u.press(1, u.l.description, &.{ text, ui.glyph(if (u.s.about_closed) .right else .down, 13, tok(muted)) }, .{ .pad = 0, .height = 24 })) {
        u.s.about_closed = !u.s.about_closed;
        u.redraw();
    }
}
fn facts(u: *Ui, d: model.Detail) void {
    u.divider();
    if (d.labels.len != 0) {
        u.layout(.{ .mask = c.VIVA_LAYOUT_PAD_TOP | c.VIVA_LAYOUT_ITEMS, .pad_top = 4, .items = c.VIVA_ALIGN_CENTER });
        u.call(.flow, 2, 6, labels, d);
    }
    const names = [_]Str{ u.l.reviewers, u.l.assignees, u.l.milestone };
    const values = [_]Str{ std.mem.join(u.memory(), ", ", d.reviewers) catch "", std.mem.join(u.memory(), ", ", d.assignees) catch "", d.milestone };
    for (names, values) |name, value| if (value.len != 0) u.text(u.fmt("{s}  {s}", .{ name, value }), 12.5, 0, muted);
    const issues = d.linkedIssues orelse return;
    if (issues.len == 0) return;
    const list = std.mem.join(u.memory(), ", ", issues) catch return;
    document.draw(u, 1, u.fmt("{s}  {s}", .{ u.l.linked_issues, list }), u.s.model.repo(), 12.5);
}

fn labels(u: *Ui, d: model.Detail) void {
    u.text(u.l.labels_label, 12.5, 1, muted);
    for (d.labels, 0..) |name, i| u.line(name, &.{u.chip(name, if (i < d.labelColors.len) d.labelColors[i] else "")}, .{ .pad = 0, .height = 20 });
}

fn artifacts(u: *Ui, _: void) void {
    const m = &u.s.model;
    const list = &m.pr.artifacts;
    const page = if (list.data) |d| d.value else return loading(u, list.failed);
    if (list.failed) loading(u, true);
    if (page.items.len == 0) return u.text(u.l.no_artifacts, 13.5, 1, muted);
    u.text(u.l.artifacts_hint, 12.5, 0, muted);
    for (page.items, 1..) |it, i| {
        const gone = !eq(it.state, "available");
        const facts_text = if (gone) u.l.expired else u.fmt("{B:.1}", .{it.size});
        const first = u.list(Piece, &.{ ui.glyph(.package, 16, tok(muted)), ui.gap(4), .{ .text = it.title, .font = 13.5, .color = tok(if (gone) muted else fg), .shrink = 1 }, ui.fill, ui.label(facts_text, 12.5, 0, tok(muted)) });
        const second = u.list(Piece, &.{ .{ .text = it.author, .font = 12, .shrink = 1 }, ui.fill, ui.label(u.ago(it.updatedAt), 12, 0, tok(muted)) });
        if (u.wide(@intCast(i), 50, it.title, &.{ .{ .y = 5, .height = 22, .left = 4, .right = 4, .pieces = first }, .{ .y = 26, .height = 18, .left = 30, .right = 4, .pieces = second } }, .{ .line = true, .radius = 0 }) and !gone) m.openUrl(it.url);
    }
}
fn loading(u: *Ui, failed: bool) void {
    const m = &u.s.model;
    if (!failed) return u.text(u.l.loading, 13.5, 1, muted);
    if (u.press(0xfff0, u.l.part_failed, &.{ ui.glyph(.refresh, 14, ui.red), ui.label(u.l.part_failed, 13, 0, tok(ui.danger)) }, .{ .pad = 0 })) {
        m.pr.refresh(m);
        u.redraw();
    }
}
fn checks(u: *Ui, _: void) void {
    const m = &u.s.model;
    const list = &m.pr.checks;
    const page = if (list.data) |d| d.value else return loading(u, list.failed);
    if (list.failed) loading(u, true);
    if (page.items.len == 0) return u.text(u.l.empty[@backingInt(model.Kind.checks)], 13.5, 1, muted);
    // What needs attention comes first.
    const order = u.memory().alloc(model.Item, page.items.len) catch return;
    @memcpy(order, page.items);
    std.mem.sort(model.Item, order, {}, struct {
        fn rank(it: model.Item) u8 {
            return if (bad(it.state)) 0 else if (model.isRunning(it.state)) 1 else if (eq(it.state, "success")) 2 else 3;
        }
        fn before(_: void, a: model.Item, b: model.Item) bool {
            return rank(a) < rank(b);
        }
    }.before);
    for (order, 1..) |it, i| {
        const on = m.pr.check_open == it.number;
        const icon: ui.Icon = if (bad(it.state)) .failed else if (model.isRunning(it.state)) .clock else if (eq(it.state, "success")) .passed else .stop;
        const word = tr.state(it.state, u.s.zh);
        const pieces = u.list(Piece, &.{ ui.glyph(if (on) .down else .right, 13, tok(muted)), ui.glyph(icon, 16, ui.stateColor(it.state)), ui.gap(2), .{ .text = it.title, .font = 13.5, .color = tok(fg), .shrink = 1 }, ui.fill, ui.label(word, 12.5, 0, tok(muted)), ui.label(u.ago(it.updatedAt), 12.5, 0, tok(muted)) });
        if (u.wide(@intCast(i * 2), 36, u.fmt("{s} {s}", .{ it.title, word }), &.{.{ .left = 2, .right = 4, .pieces = pieces }}, .{ .line = !on, .radius = 0 })) {
            if (on) m.pr.closeCheck(m) else m.pr.openCheck(m, it.number);
            u.redraw();
        }
        if (on and m.pr.check_open == it.number) {
            u.layout(.{ .mask = c.VIVA_LAYOUT_PAD_LEFT | c.VIVA_LAYOUT_PAD_BOTTOM | c.VIVA_LAYOUT_PAD_TOP, .pad_left = 44, .pad_bottom = 14, .pad_top = 4 });
            u.call(.column, @intCast(i * 2 + 1), 8, checkOutput, it);
        }
    }
}
fn bad(state: Str) bool {
    return ui.any(state, &.{ "failure", "error", "timed_out", "action_required", "startup_failure" });
}
fn checkOutput(u: *Ui, it: model.Item) void {
    const m = &u.s.model;
    const check = &m.pr.check;
    if (check.data) |d| {
        if (model.blank(d.value.body)) u.text(u.l.no_output, 13, 1, muted) else document.draw(u, 1, d.value.body, m.repo(), 13);
    } else if (check.failed) u.text(u.l.failed, 13, 0, ui.danger) else u.text(u.l.loading, 13, 1, muted);
    if (it.url.len == 0) return;
    u.middle();
    u.call(.row, 2, 0, struct {
        fn run(inner: *Ui, url: Str) void {
            if (inner.tool(1, .out, inner.l.on_github, .{ .height = 26 })) inner.s.model.openUrl(url);
        }
    }.run, it.url);
}

// The history: a line down the left joins everything that happened.
const rail = edge + 11;
fn history(u: *Ui) void {
    const r = &u.s.model.pr;
    const more = r.earlier().len != 0;
    const count = r.eventCount() + @intFromBool(more);
    if (r.history_len == 0 or count == 0 or r.history_failed) {
        u.pad(edge, 14);
        u.call(.column, 1, 0, struct {
            fn run(inner: *Ui, _: void) void {
                const pr = &inner.s.model.pr;
                if (pr.history_failed or pr.history_len == 0) loading(inner, pr.history_failed) else inner.text(inner.l.no_activity, 13.5, 1, muted);
            }
        }.run, {});
        if (r.history_len == 0 or count == 0) return;
    }
    if (u.rc != c.VIVA_OK) return;
    u.rc = c.viva_list(u.s.call, u.ctx, &.{ .size = @sizeOf(c.VivaListArgs), .key = 2, .row_count = @intCast(count), .grow = 1, .row_height = 34, .row_callback = eventRow, .user = u.s });
    if (u.s.show_sha_len != 0) {
        const m = &u.s.model;
        r.showCommit(m, u.s.show_sha[0..u.s.show_sha_len]);
        u.s.show_sha_len = 0;
        r.tab = .code;
        u.redraw();
    }
}
const Entry = struct { event: reader.Event, icon: ui.Icon = .pencil, color: ui.Color = tok(muted), face: ?Piece = null, first: bool, last: bool };
const RailArt = struct { s: *ui.Instance, icon: ui.Icon, color: ui.Color, face: []const Piece, first: bool, last: bool };
fn paintRail(ctx: c.VivaCtx, _: u64, _: u64, info: [*c]const c.VivaPaintInfo, raw: ?*anyopaque) callconv(.c) ui.Status {
    const art: *const RailArt = @ptrCast(@alignCast(raw orelse return c.VIVA_ERR_INVALID_ARG));
    var p = ui.Pen{ .s = art.s, .ctx = ctx };
    const height = info.*.height;
    const top: f32 = if (art.first) 17 else 0;
    p.rect(rail - 0.5, top, 1, @max(0, (if (art.last) 17 else height) - top), 0, tok(c.VIVA_COLOR_BORDER));
    p.rect(rail - 13, 4, 26, 26, 13, tok(c.VIVA_COLOR_BACKGROUND));
    if (art.face.len != 0) {
        p.strip(&.{ .y = 5, .height = 24, .left = rail - 11, .pieces = art.face }, rail + 20, false, false);
    } else p.icon(art.icon, rail - 7.5, 9.5, 15, art.color);
    return p.rc;
}
fn eventRow(ctx: c.VivaCtx, raw: ?*anyopaque, index: u32, _: u32) callconv(.c) ui.Status {
    var u = Ui.init(ctx, raw);
    const m = &u.s.model;
    const r = &m.pr;
    u.s.top_row = @min(u.s.top_row, index);
    const more = r.earlier().len != 0;
    if (more and index == 0) {
        u.bar(edge, 8);
        u.call(.row, 1, 0, struct {
            fn run(inner: *Ui, _: void) void {
                const s = inner.s;
                if (s.model.pr.history_pending != null) return inner.text(inner.l.loading, 13, 1, muted);
                if (inner.tool(1, .clock, inner.l.earlier, .{})) {
                    s.model.pr.loadHistory(&s.model, true);
                    inner.redraw();
                }
            }
        }.run, {});
        return u.rc;
    }
    const at = index - @intFromBool(more);
    const event = r.event(at) orelse return c.VIVA_ERR_INVALID_ARG;
    var entry = Entry{ .event = event, .first = index == 0, .last = at + 1 == r.eventCount() };
    const talk = eq(event.kind, "IssueComment") or eq(event.kind, "PullRequestReview");
    if (talk) entry.face = u.face(event.actor, 22) else {
        const look: struct { ui.Icon, ui.Color } = if (eq(event.kind, "PullRequestCommit"))
            .{ .commit, tok(muted) }
        else if (eq(event.kind, "MergedEvent"))
            .{ .merged, ui.purple }
        else if (eq(event.kind, "ClosedEvent"))
            .{ .closed, ui.red }
        else if (eq(event.kind, "ReopenedEvent") or eq(event.kind, "ReadyForReviewEvent"))
            .{ .pull, ui.green }
        else if (eq(event.kind, "ConvertToDraftEvent"))
            .{ .draft, tok(muted) }
        else if (std.mem.indexOf(u8, event.kind, "abeled") != null or std.mem.indexOf(u8, event.kind, "nlabeled") != null)
            .{ .tag, tok(muted) }
        else if (eq(event.kind, "HeadRefForcePushedEvent"))
            .{ .refresh, tok(muted) }
        else if (eq(event.kind, "ReviewRequestedEvent"))
            .{ .eye, tok(muted) }
        else if (eq(event.kind, "AssignedEvent"))
            .{ .user, tok(muted) }
        else
            .{ .pencil, tok(muted) };
        entry.icon, entry.color = look;
    }
    const art = u.keep(RailArt{ .s = u.s, .icon = entry.icon, .color = entry.color, .face = if (entry.face) |face| u.list(Piece, &.{face}) else &.{}, .first = entry.first, .last = entry.last });
    if (u.rc == c.VIVA_OK) u.rc = c.viva_draw(u.s.call, u.ctx, &.{ .size = @sizeOf(c.VivaDrawArgs), .on_paint = paintRail, .user = @ptrCast(art), .owner = m.owner, .generation = u.s.generation });
    u.fillRow(.{ .mask = c.VIVA_LAYOUT_PAD_LEFT | c.VIVA_LAYOUT_PAD_RIGHT | c.VIVA_LAYOUT_PAD_TOP | c.VIVA_LAYOUT_PAD_BOTTOM, .pad_left = rail + 19, .pad_right = edge + 4, .pad_top = if (talk) 5 else 4, .pad_bottom = if (entry.last) 70 else if (talk) 9 else 4 });
    if (talk) u.call(.column, 1, 6, talkBody, event) else u.call(.column, 1, 0, smallEvent, event);
    return u.rc;
}
fn smallEvent(u: *Ui, event: reader.Event) void {
    const when = u.ago(event.created);
    if (eq(event.kind, "PullRequestCommit")) {
        var mark = ui.gap(0);
        if (event.state.len != 0) mark = ui.glyph(if (bad(event.state)) .failed else if (model.isRunning(event.state)) .clock else .passed, 14, ui.stateColor(event.state));
        const pieces = u.list(Piece, &.{ u.face(event.actor, 16), .{ .text = event.text, .font = 13, .color = tok(fg), .shrink = 1 }, ui.fill, mark, ui.code(event.sha[0..@min(7, event.sha.len)], 12, tok(muted)), ui.label(when, 12.5, 0, tok(muted)) });
        if (u.wide(1, 26, event.text, &.{.{ .left = 4, .right = 4, .pieces = pieces }}, .{ .radius = 6 }) and event.sha.len == 40) {
            @memcpy(u.s.show_sha[0..40], event.sha);
            u.s.show_sha_len = 40;
        }
        return;
    }
    // The sign-in may not read the name of a team.
    const team = event.text.len == 0 and eq(event.kind, "ReviewRequestedEvent");
    const template = tr.eventText(if (team) "team" else event.kind, u.s.zh);
    const value = if (event.text.len != 0) event.text else event.sha[0..@min(7, event.sha.len)];
    const text = if (std.mem.indexOf(u8, template, "%s")) |i| u.fmt("{s}{s}{s}", .{ template[0..i], value, template[i + 2 ..] }) else template;
    const line = u.fmt("{s} {s}", .{ event.actor, text });
    u.line(line, &.{ ui.label(event.actor, 13, ui.medium, tok(fg)), .{ .text = text, .font = 13, .shrink = 1 }, ui.label("·", 13, 0, tok(muted)), ui.label(when, 12.5, 0, tok(muted)) }, .{ .height = 26, .pad = 4, .grow = false });
}
fn talkBody(u: *Ui, event: reader.Event) void {
    const review = eq(event.kind, "PullRequestReview");
    const word = tr.eventText(if (review) event.state else event.kind, u.s.zh);
    const color = if (eq(event.state, "APPROVED")) ui.green else if (eq(event.state, "CHANGES_REQUESTED")) ui.red else tok(muted);
    u.line(u.fmt("{s} {s}", .{ event.actor, word }), &.{ ui.label(event.actor, 13, ui.semibold, tok(fg)), ui.label(word, 13, 0, if (review) color else tok(muted)), ui.label("·", 13, 0, tok(muted)), ui.label(u.ago(event.created), 12.5, 0, tok(muted)) }, .{ .height = 24, .pad = 4 });
    if (!model.blank(event.body)) {
        card(u);
        u.call(.column, 2, 0, writing, .{ event.body, body_font - 0.5 });
    }
    for (event.notes, 0..) |note, i| {
        card(u);
        u.call(.column, @intCast(i + 10), 4, noteBody, note);
    }
    if (event.moreNotes) {
        u.middle();
        u.call(.row, 3, 0, struct {
            fn run(inner: *Ui, url: Str) void {
                if (inner.tool(1, .out, inner.l.more_notes, .{ .height = 26 })) inner.s.model.openUrl(url);
            }
        }.run, event.url);
    }
}
fn card(u: *Ui) void {
    u.pad(12, 9);
    u.style(.{ .mask = c.VIVA_STYLE_BORDER_WIDTH | c.VIVA_STYLE_BORDER_COLOR | c.VIVA_STYLE_RADIUS, .border_width = 1, .border_color = tok(c.VIVA_COLOR_BORDER), .radius = 8 });
}
fn writing(u: *Ui, value: struct { Str, f32 }) void {
    document.draw(u, 1, value[0], u.s.model.repo(), value[1]);
}
fn noteBody(u: *Ui, note: reader.Note) void {
    const place = if (note.line > 0) u.fmt("{s}:{d}", .{ note.path, note.line }) else note.path;
    u.middle();
    u.call(.row, 1, 0, struct {
        fn run(inner: *Ui, value: struct { Str, reader.Note }) void {
            var text = ui.code(value[0], 12, tok(muted));
            text.hot = tok(fg);
            text.shrink = 1;
            if (inner.press(1, value[0], &.{ ui.glyph(.file, 13, tok(muted)), text }, .{ .pad = 0, .height = 22 })) inner.s.model.openFile(value[1].path, value[1].line);
        }
    }.run, .{ place, note });
    u.line(note.author, &.{ u.face(note.author, 16), ui.label(note.author, 12.5, ui.medium, tok(fg)), ui.label(u.ago(note.created), 12, 0, tok(muted)) }, .{ .pad = 0, .height = 22 });
    document.draw(u, 2, note.body, u.s.model.repo(), 13);
}

fn issue(u: *Ui, _: void) void {
    const m = &u.s.model;
    const d = m.detail.?.value;
    if (model.blank(d.body)) u.text(u.l.no_body, body_font, 1, muted) else document.draw(u, 1, d.body, m.repo(), body_font);
    const page = if (m.detail_page > 1) m.comment_data.?.value else d;
    for (page.comments, 0..) |comment, i| {
        u.call(.column, @intCast(i + 10), 6, struct {
            fn run(inner: *Ui, value: model.Comment) void {
                inner.line(value.author, &.{ inner.face(value.author, 20), ui.label(value.author, 13, ui.semibold, tok(fg)), ui.label(inner.ago(value.created), 12.5, 0, tok(muted)) }, .{ .pad = 0, .height = 24 });
                card(inner);
                inner.call(.column, 1, 0, writing, .{ value.body, body_font - 0.5 });
            }
        }.run, comment);
    }
    if (m.more_failed) u.text(u.l.more_failed, 13, 0, ui.danger);
    if (m.detail_page > 1 or page.moreComments) {
        u.middle();
        u.call(.row, 2, 6, struct {
            fn run(inner: *Ui, more: bool) void {
                const mm = &inner.s.model;
                if (mm.pending != null) return inner.text(inner.l.loading, 13, 1, muted);
                if (mm.detail_page > 1 and inner.tool(1, .left, inner.l.previous_comments, .{})) {
                    mm.loadComments(mm.detail_page - 1);
                    inner.redraw();
                }
                if (more and inner.tool(2, .right, inner.l.load_more, .{})) {
                    mm.loadComments(mm.detail_page + 1);
                    inner.redraw();
                }
            }
        }.run, page.moreComments);
    }
}
