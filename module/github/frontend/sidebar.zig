//! The tool window: the pull requests to choose from. Reading one happens on
//! the page in the editor.
const std = @import("std");
const model = @import("model.zig");
const tr = @import("i18n.zig");
const ui = @import("ui.zig");
const dialogs = @import("dialogs.zig");
const c = ui.c;
const Str = ui.Str;
const Ui = ui.Ui;
const Piece = ui.Piece;
const tok = ui.tok;
const muted = ui.muted;
const fg = ui.fg;
const eq = ui.eq;
const edge = 10;
const filter_menu = 4;
const source_menu = 5;
const sort_menu = 14;
const view_menu = 15;
const more_menu = 9;
const control = 32;
const head_height = 30;
const row_height = 58;

pub fn draw(u: *Ui) void {
    const s = u.s;
    if (u.shortcut(30, 0, "f")) {
        s.focus_search = true;
        u.redraw();
    }
    dialogs.common(u);
    if (!dialogs.signedIn(u)) return;
    const wide = s.width >= 680;
    u.layout(.{ .mask = c.VIVA_LAYOUT_PAD_LEFT | c.VIVA_LAYOUT_PAD_RIGHT | c.VIVA_LAYOUT_PAD_TOP | c.VIVA_LAYOUT_PAD_BOTTOM | c.VIVA_LAYOUT_ITEMS, .pad_left = edge, .pad_right = edge, .pad_top = 10, .pad_bottom = 8, .items = if (wide) c.VIVA_ALIGN_CENTER else c.VIVA_ALIGN_STRETCH });
    if (wide) u.call(.row, 1, 8, controls, {}) else u.call(.column, 1, 8, controls, {});
    messages(u);
    list(u);
    dialogs.create(u);
}
fn controls(u: *Ui, _: void) void {
    const wide = u.s.width >= 680;
    u.layout(.{ .mask = @as(u32, c.VIVA_LAYOUT_ITEMS) | @as(u32, if (wide) c.VIVA_LAYOUT_BASIS | c.VIVA_LAYOUT_GROW | c.VIVA_LAYOUT_MIN_WIDTH else 0), .grow = 1, .items = c.VIVA_ALIGN_CENTER });
    u.call(.row, 1, 4, searchRow, {});
    u.middle();
    u.call(.row, 2, 6, buttons, {});
}
fn searchRow(u: *Ui, _: void) void {
    const s = u.s;
    const m = &s.model;
    u.flex();
    if (s.apart) u.call(.column, 1, 0, searchField, {}) else u.over(1, .{ .corner = false, .x = 11 }, searchBox);
    if (m.reviews != null and u.tool(2, .ai, u.l.ai_review, .{ .named = false, .border = false, .on = m.picking, .height = control })) {
        if (m.picking) m.endPicking() else {
            m.picking = true;
            m.loadAgents();
        }
        u.redraw();
    }
    if (u.tool(3, .more, u.l.more, .{ .named = false, .border = false, .height = control })) {
        s.menu_open = !s.menu_open;
        u.redraw();
    }
    if (s.menu_open and u.popover(more_menu, 3, .{ .width = 240, .padding = ui.menu_padding }, moreRows)) {
        s.menu_open = false;
        u.redraw();
    }
}
fn searchBox(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) ui.Status {
    var u = Ui.init(ctx, raw);
    searchField(&u, {});
    u.icon(.search, 15, tok(muted));
    return u.rc;
}
fn searchField(u: *Ui, _: void) void {
    const s = u.s;
    const m = &s.model;
    if (s.focus_search) {
        u.focusNext();
        s.focus_search = false;
    }
    u.layout(.{ .mask = c.VIVA_LAYOUT_HEIGHT | c.VIVA_LAYOUT_PAD_LEFT | c.VIVA_LAYOUT_PAD_RIGHT, .height = 34, .pad_left = if (s.apart) 10 else 32, .pad_right = 10 });
    const input = u.field(7, u.l.search, u.l.search_hint, if (s.clear_filter) m.filter[0..m.filter_len] else null);
    s.clear_filter = false;
    if (input.flags & c.VIVA_INPUT_CHANGED != 0) m.search(ui.snapshot(input));
}
// What is shown: everything, one repository or that of the project.
fn sourceName(u: *Ui) Str {
    const m = &u.s.model;
    if (m.view == .inbox) return u.l.source_all;
    const name = if (m.selectedRepo().len != 0) m.selectedRepo() else m.resolved();
    return if (name.len == 0) u.l.origin else name[if (std.mem.indexOfScalar(u8, name, '/')) |slash| slash + 1 else 0..];
}
fn buttons(u: *Ui, _: void) void {
    const s = u.s;
    const m = &s.model;
    const names = [_]Str{ u.l.sort, u.l.filter_button, u.l.view, sourceName(u) };
    // The names go one after the other where they do not fit.
    var named: [4]bool = @splat(true);
    const room = (if (s.width >= 680) s.width * 0.6 else s.width) - 2 * edge;
    for ([_]usize{ 0, 2, 1, 3 }) |next| {
        var sum: f32 = control + 4 * 6;
        for (names, named, 0..) |name, on, i| sum += if (on) @min(160, 15 + 6 + 18 + u.measure(name, 13, ui.medium, false) + @as(f32, if (i == 2) 19 else 0)) else @as(f32, control + @as(f32, if (i == 2) 19 else 0));
        if (sum <= room) break;
        named[next] = false;
    }
    if (control_(u, 1, .sort, names[0], named[0], m.sort != .updated, false)) open(u, &s.sort_open);
    if (s.sort_open and u.popover(sort_menu, 1, .{ .width = 200, .padding = ui.menu_padding, .start = true }, sortRows)) open(u, &s.sort_open);
    const filtered = m.activeFilters() - @intFromBool(m.filter_len != 0) != 0 or (m.view == .repository and m.state != .open);
    if (control_(u, 2, .filter, names[1], named[1], filtered, false)) {
        m.filter_reset = true;
        open(u, &m.filter_open);
    }
    if (m.filter_open and u.popover(filter_menu, 2, .{ .width = 270, .start = true }, filters)) open(u, &m.filter_open);
    if (control_(u, 3, .bookmark, names[2], named[2], false, true)) open(u, &s.preset_open);
    if (s.preset_open and u.popover(view_menu, 3, .{ .width = 210, .padding = ui.menu_padding, .start = true }, viewRows)) open(u, &s.preset_open);
    if (control_(u, 4, .plug, names[3], named[3], false, false)) open(u, &s.repo_open);
    if (s.repo_open and u.popover(source_menu, 4, .{ .width = 300, .padding = ui.menu_padding }, sourceRows)) open(u, &s.repo_open);
    if (m.pending != null or m.inbox_pending != 0) {
        if (u.tool(5, .close, u.l.cancel, .{ .named = false, .height = control })) {
            m.cancelPending();
            u.redraw();
        }
    } else if (u.tool(5, .refresh, u.l.refresh, .{ .named = false, .height = control })) {
        if (m.view == .inbox) m.inboxRefresh() else m.loadRepoList(m.page);
        u.redraw();
    }
}
// One menu at a time.
fn open(u: *Ui, which: *bool) void {
    const s = u.s;
    const next = !which.*;
    for ([_]*bool{ &s.sort_open, &s.model.filter_open, &s.preset_open, &s.repo_open, &s.menu_open }) |flag| flag.* = false;
    which.* = next;
    s.add_error = false;
    u.redraw();
}
fn control_(u: *Ui, key: u32, icon: ui.Icon, name: Str, named: bool, on: bool, menu: bool) bool {
    return u.tool(key, icon, name, .{ .named = named, .menu = menu, .on = on, .height = control });
}
fn sortRows(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) ui.Status {
    var u = Ui.init(ctx, raw);
    const m = &u.s.model;
    for (u.l.sorts, 0..) |name, i| if (u.item(@intCast(i + 1), null, name, .{ .on = @backingInt(m.sort) == i })) {
        m.setSort(@fromBackingInt(@intCast(i)));
        u.s.sort_open = false;
        u.redraw();
    };
    return u.rc;
}
fn viewRows(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) ui.Status {
    var u = Ui.init(ctx, raw);
    const m = &u.s.model;
    const now = if (m.view == .repository and m.state != .open) model.Preset.other else m.preset();
    for (u.l.presets[0..6], [_]ui.Icon{ .pull, .pencil, .eye, .draft, .issue, .mail }, 0..) |name, icon, i| if (u.item(@intCast(i + 1), icon, name, .{ .on = @backingInt(now) == i })) {
        m.setPreset(@fromBackingInt(@intCast(i)));
        u.s.clear_filter = true;
        u.s.preset_open = false;
        u.redraw();
    };
    return u.rc;
}
fn sourceRows(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) ui.Status {
    var u = Ui.init(ctx, raw);
    const s = u.s;
    const m = &s.model;
    if (u.item(1, .plug, u.l.source_all, .{ .on = m.view == .inbox })) {
        s.repo_open = false;
        s.clear_filter = true;
        m.resetFilters();
        m.enterInbox();
        u.redraw();
    }
    const names = if (m.repos) |repos| repos.value.registered else &.{};
    u.layout(.{ .mask = c.VIVA_LAYOUT_HEIGHT, .height = @as(f32, @floatFromInt(@min(names.len + 1, 9))) * 30 });
    if (u.rc == c.VIVA_OK) u.rc = c.viva_list(s.call, ctx, &.{ .size = @sizeOf(c.VivaListArgs), .key = 2, .row_count = @intCast(names.len + 1), .row_height = 30, .row_callback = repoRow, .user = s });
    u.divider();
    u.bar(4, 4);
    u.call(.row, 3, 6, addForm, {});
    if (s.add_error) u.text(u.l.repo_invalid, 12, 0, ui.danger);
    return u.rc;
}
fn repoRow(ctx: c.VivaCtx, raw: ?*anyopaque, index: u32, _: u32) callconv(.c) ui.Status {
    var u = Ui.init(ctx, raw);
    u.fillRow(.{ .mask = c.VIVA_LAYOUT_ITEMS, .items = c.VIVA_ALIGN_CENTER });
    u.call(.row, 1, 2, repoLine, index);
    return u.rc;
}
fn repoLine(u: *Ui, index: u32) void {
    const s = u.s;
    const m = &s.model;
    const names = if (m.repos) |repos| repos.value.registered else &.{};
    if (index > names.len) return;
    const name = if (index == 0) "" else names[index - 1];
    const on = m.view == .repository and std.ascii.eqlIgnoreCase(name, m.selectedRepo());
    const text = if (index != 0) name else if (m.selectedRepo().len == 0 and m.resolved().len != 0) u.fmt("{s}{s}", .{ u.l.origin_prefix, m.resolved() }) else u.l.origin;
    var title = ui.label(text, 13, 0, tok(fg));
    title.shrink = 1;
    if (u.press(1, text, &.{ ui.glyph(.folder, 15, tok(muted)), ui.gap(3), title, ui.fill, if (on) ui.glyph(.check, 14, tok(fg)) else ui.gap(0) }, .{ .height = 29, .pad = 8, .grow = true, .radius = 6 }) and m.repos_pending == null) {
        s.repo_open = false;
        s.clear_filter = true;
        if (!eq(name, m.selectedRepo())) {
            m.repoSelect(name);
        } else if (m.view == .inbox) m.leaveInbox();
        u.redraw();
    }
    if (index != 0 and u.iconButton(2, .close, u.fmt("{s} {s}", .{ u.l.remove, name })) and m.repos_pending == null) {
        s.repo_open = false;
        m.repoRemove(name);
        u.redraw();
    }
}
fn addForm(u: *Ui, _: void) void {
    const s = u.s;
    u.flex();
    const input = u.field(30, u.l.add_label, u.l.hint, if (s.add_reset) "" else null);
    s.add_reset = false;
    if (!u.tool(31, .plus, u.l.add_confirm, .{ .height = 30 }) and input.flags & c.VIVA_INPUT_SUBMITTED == 0) return;
    s.add_error = !s.model.repoAdd(ui.snapshot(input));
    if (!s.add_error) {
        s.add_reset = true;
        s.repo_open = false;
    }
    u.redraw();
}
fn moreRows(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) ui.Status {
    var u = Ui.init(ctx, raw);
    const s = u.s;
    const m = &s.model;
    var picked = false;
    if (m.view == .repository and m.selectedRepo().len == 0 and m.resolved().len != 0 and !m.sync_failed and m.acting == null and m.account_pending == null and m.repos_pending == null and u.item(1, .pull, u.l.new_pr, .{})) {
        s.draft_preview = false;
        m.publication = null;
        s.create_open = true;
        s.restore_draft = false;
        s.create_reset = true;
        u.clearNotice();
        m.loadBranch();
        picked = true;
    }
    if (m.reviews != null and u.item(2, .ai, u.l.review_settings, .{})) {
        dialogs.openReviewSettings(&u);
        picked = true;
    }
    if (m.repos != null and u.item(3, .palette, u.l.colors, .{})) {
        s.color_open = true;
        s.color_reset = true;
        picked = true;
    }
    if (m.acting == null and u.item(4, .user, u.l.account, .{})) {
        s.logout_confirm = false;
        s.account_open = true;
        picked = true;
    }
    if (picked) {
        s.menu_open = false;
        u.redraw();
    }
    return u.rc;
}

fn caption(u: *Ui, text: Str) void {
    u.text(text, 12, 1, muted);
}
fn filters(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) ui.Status {
    var u = Ui.init(ctx, raw);
    const s = u.s;
    const m = &s.model;
    if (m.inboxStyle()) {
        caption(&u, u.l.kind_label);
        var options: [3]c.VivaStr = undefined;
        for (u.l.kinds, [3]usize{ m.all_count, m.issue_count, m.pr_count }, &options) |name, count, *option| option.* = ui.str(u.fmt("{s} {d}", .{ name, count }));
        const current: i32 = @backingInt(m.kind_filter);
        const picked = u.select(10, u.l.kind_label, &options, current);
        if (picked != current and picked >= 0 and picked <= 2) {
            m.setKindFilter(@fromBackingInt(@intCast(picked)));
            u.redraw();
        }
    }
    if (m.view == .repository) {
        caption(&u, u.l.filter_label);
        var options: [3]c.VivaStr = undefined;
        for (u.l.states, &options) |name, *option| option.* = ui.str(name);
        const current: i32 = @backingInt(m.state);
        const picked = u.select(9, u.l.filter_label, &options, current);
        if (picked != current and picked >= 0 and picked <= 2) {
            s.clear_filter = true;
            m.setState(@fromBackingInt(@intCast(picked)));
            u.clearNotice();
            u.redraw();
            return u.rc;
        }
    }
    const fresh = m.filter_reset;
    if (m.inboxStyle()) {
        for ([_]model.FilterField{ .author, .repo, .label, .assignee, .reviewer }, [_]Str{ u.l.f_author, u.l.f_repo, u.l.f_label, u.l.f_assignee, u.l.f_reviewer }, 11..) |which, name, key| {
            if (which == .repo and m.view != .inbox) continue;
            if (which == .reviewer and m.kind_filter == .issues) continue;
            const state = u.field(@intCast(key), name, name, if (fresh) m.filterText(which) else null);
            if (state.flags & c.VIVA_INPUT_CHANGED != 0) m.setFilterText(which, ui.snapshot(state));
        }
        if (m.kind_filter != .issues) {
            var options: [8]c.VivaStr = undefined;
            for (u.l.review_options, &options) |name, *option| option.* = ui.str(name);
            const current: i32 = @backingInt(m.review_filter);
            const picked = u.select(3, u.l.f_review, &options, current);
            if (picked >= 0 and picked < 8 and picked != current) m.setReviewFilter(@fromBackingInt(@intCast(picked)));
        }
        const mine = u.choice(false, 7, u.l.f_mine, &.{}, if (fresh) @intFromBool(m.mine) else null);
        if (mine >= 0 and (mine != 0) != m.mine) m.setMine(mine != 0);
    }
    m.filter_reset = false;
    u.divider();
    u.middle();
    u.call(.row, 8, 6, filterActions, {});
    return u.rc;
}
fn filterActions(u: *Ui, _: void) void {
    const s = u.s;
    const m = &s.model;
    if (u.button(1, u.l.reset, ui.ghost)) {
        s.clear_filter = true;
        if (m.view == .repository and m.state != .open) {
            m.setState(.open);
            m.filter_open = true;
        } else m.resetFilters();
        u.clearNotice();
        u.redraw();
        return;
    }
    u.spacer();
    if (u.button(2, if (m.phase == .ready) u.fmt("{s}{d}{s}", .{ u.l.show_prefix, m.count, u.l.show_suffix }) else u.l.close, ui.primary)) {
        m.filter_open = false;
        u.redraw();
    }
}

fn messages(u: *Ui) void {
    const s = u.s;
    const m = &s.model;
    if (m.picking and m.reviews != null) {
        u.bar(edge, 4);
        u.call(.row, 10, 6, pickBar, {});
        u.pad(edge + 1, 2);
        u.call(.column, 11, 0, pickSummary, {});
    }
    if (dialogs.hasReviewNote(u)) {
        u.bar(edge, 4);
        u.call(.row, 12, 6, dialogs.reviewNote, {});
    }
    if (m.notice != .none and !s.create_open) {
        u.bar(edge, 4);
        u.call(.row, 13, 6, dialogs.notice, {});
    }
    u.pad(edge, 0);
    u.call(.column, 14, 4, warnings, {});
}
fn pickBar(u: *Ui, _: void) void {
    const m = &u.s.model;
    u.text(if (m.pick_count == 0) u.l.pick_hint else u.fmt("{s}{d}{s}", .{ u.l.picked_prefix, m.pick_count, u.l.picked_suffix }), 13, 1, fg);
    u.spacer();
    if (m.pick_count != 0 and m.review_pending == null and u.tool(1, .ai, u.l.start_review, .{ .main = true })) {
        m.startPicked();
        u.redraw();
    }
    if (u.iconButton(2, .settings, u.l.review_settings)) dialogs.openReviewSettings(u);
    if (u.iconButton(3, .close, u.l.cancel)) {
        m.endPicking();
        u.redraw();
    }
}
// Who reviews and what happens then, so that nothing is posted by surprise.
fn pickSummary(u: *Ui, _: void) void {
    const settings = u.s.model.reviews.?.value.settings;
    var name: [600]u8 = undefined;
    u.text(u.fmt("{s}  ·  {s}", .{ dialogs.agentName(u, &name, settings.agent), u.l.after_modes[@intFromBool(settings.auto)] }), 12, 1, if (settings.auto) c.VIVA_COLOR_WARNING else muted);
}
fn warnings(u: *Ui, _: void) void {
    const m = &u.s.model;
    if (m.prefs_error or m.sync_failed) {
        u.text(if (m.sync_failed) u.l.account_failed else u.l.prefs_error, 12.5, 0, ui.danger);
        u.middle();
        u.call(.row, 1, 0, struct {
            fn run(inner: *Ui, _: void) void {
                if (inner.tool(33, .refresh, inner.l.sync, .{})) inner.s.model.account(.status);
            }
        }.run, {});
    }
    if (m.editor_failed) u.text(u.l.editor_failed, 12.5, 0, ui.danger);
    if (m.view == .inbox and m.inbox_failed_len != 0) u.text(u.fmt("{s}{s}{s}", .{ u.l.failed_prefix, m.failedRepos(), u.l.failed_suffix }), 12, 3, ui.danger);
    const page = if (m.inboxStyle()) m.pageOf() orelse return else return;
    var names: std.ArrayList(Str) = .empty;
    next: for (page.items) |it| {
        if (!it.partial) continue;
        const name = m.itemRepo(it);
        for (names.items) |known| if (eq(known, name)) continue :next;
        if (name.len != 0) names.append(u.memory(), name) catch return;
    }
    if (names.items.len != 0) u.text(u.fmt("{s}{s}{s}", .{ u.l.partial_prefix, std.mem.join(u.memory(), ", ", names.items) catch "", u.l.partial_suffix }), 12, 3, c.VIVA_COLOR_WARNING);
}

const Slot = union(enum) { own, other, item: usize };
// A heading comes before each group that has something in it.
fn slot(m: *const model.Model, row: usize) ?Slot {
    var at = row;
    if (m.own_count != 0) {
        if (at == 0) return .own;
        at -= 1;
        if (at < m.own_count) return .{ .item = at };
        at -= m.own_count;
    }
    if (m.count == m.own_count) return null;
    if (at == 0) return .other;
    at = at - 1 + m.own_count;
    return if (at < m.count) .{ .item = at } else null;
}
fn list(u: *Ui) void {
    const m = &u.s.model;
    const page = m.pageOf();
    const message: Str = if (m.filter_too_long) u.l.too_long else if (page == null) switch (m.phase) {
        .idle, .loading => u.l.loading,
        .cancelled => u.l.cancelled,
        .failed => u.l.failed,
        .busy => u.l.busy,
        .invalid => u.l.invalid,
        .malformed => u.l.malformed,
        .ready => if (m.view == .inbox) u.l.inbox_empty else u.l.loading,
    } else if (m.count != 0) "" else if (page.?.items.len == 0) (if (m.kind == .inbox) u.l.inbox_empty else u.l.empty[@backingInt(m.kind)]) else u.l.no_match;
    if (message.len != 0) {
        u.pad(edge + 2, 10);
        u.call(.column, 20, 0, struct {
            fn run(inner: *Ui, value: struct { Str, bool }) void {
                inner.text(value[0], 13, 0, if (value[1]) ui.danger else muted);
            }
        }.run, .{ message, page == null and (m.phase == .failed or m.phase == .malformed or m.phase == .invalid) });
    } else {
        const rows = m.count + @intFromBool(m.own_count != 0) + @intFromBool(m.count != m.own_count);
        if (u.rc == c.VIVA_OK) u.rc = c.viva_list(u.s.call, u.ctx, &.{ .size = @sizeOf(c.VivaListArgs), .key = m.list_key, .row_count = @intCast(rows), .grow = 1, .row_height = head_height, .row_callback = listRow, .user = u.s });
    }
    if (m.kind == .inbox or page == null or (m.page == 1 and !page.?.hasNext)) return;
    u.divider();
    u.bar(edge, 5);
    u.call(.row, 21, 6, pager, page.?.hasNext);
}
fn pager(u: *Ui, more: bool) void {
    const m = &u.s.model;
    const back = m.page > 1 and u.tool(1, .left, u.l.previous, .{});
    u.spacer();
    u.text(u.fmt("{s} {d}", .{ u.l.page, m.page }), 12, 1, muted);
    u.spacer();
    const next = more and u.tool(2, .right, u.l.next, .{});
    if (!back and !next) return;
    m.loadRepoList(if (back) m.page - 1 else m.page + 1);
    u.redraw();
}
fn listRow(ctx: c.VivaCtx, raw: ?*anyopaque, index: u32, _: u32) callconv(.c) ui.Status {
    var u = Ui.init(ctx, raw);
    const m = &u.s.model;
    switch (slot(m, index) orelse return c.VIVA_ERR_INVALID_ARG) {
        .own => heading(&u, .pencil, u.l.own_group, m.own_count),
        .other => heading(&u, .users, u.l.other_group, m.count - m.own_count),
        .item => |at| {
            const which = m.matches[at];
            const next = slot(m, index + 1);
            u.fillRow(.{ .mask = c.VIVA_LAYOUT_PAD_LEFT | c.VIVA_LAYOUT_PAD_RIGHT, .pad_left = 6, .pad_right = 6 });
            u.call(.row, 1, 0, item, .{ which, next != null and next.? == .item });
        },
    }
    return u.rc;
}
fn heading(u: *Ui, icon: ui.Icon, name: Str, count: usize) void {
    u.fillRow(.{});
    u.call(.row, 1, 0, struct {
        fn run(inner: *Ui, value: struct { ui.Icon, Str }) void {
            inner.line(value[1], &.{ ui.glyph(value[0], 14, ui.faint), ui.label(value[1], 12, 0, ui.faint), ui.rule }, .{ .height = head_height, .pad = edge + 4, .grow = true });
        }
    }.run, .{ icon, u.fmt("{s}  {d}", .{ name, count }) });
}
fn item(u: *Ui, value: struct { usize, bool }) void {
    const which, const more = value;
    const s = u.s;
    const m = &s.model;
    const it = &m.pageOf().?.items[which];
    const pull = m.kind == .pulls or it.pull;
    const repo = m.itemRepo(it.*);
    const choosing = m.picking and m.reviewable(it.*);
    const ticked = choosing and m.picked(it.*);
    const shown = if (m.opened) |*o| o.number == it.number and o.pull == pull and std.ascii.eqlIgnoreCase(o.repo(), repo) else false;

    var first: std.ArrayList(Piece) = .empty;
    var second: std.ArrayList(Piece) = .empty;
    const a = u.memory();
    const state = if (it.draft) "draft" else it.state;
    add(a, &first, if (choosing) ui.glyph(if (ticked) .checked else .box, 16, tok(if (ticked) fg else muted)) else ui.glyph(ui.stateIcon(state, pull), 16, dialogs.statusColor(u, it)));
    add(a, &first, .{ .text = it.title, .font = 13.5, .weight = if (shown) ui.medium else 0, .color = tok(fg), .shrink = 1, .min = 40 });
    add(a, &first, ui.code(u.fmt("#{d}", .{it.number}), 12, tok(muted)));
    add(a, &first, ui.fill);
    if (it.additions + it.deletions != 0) for (ui.changes(u, it.additions, it.deletions, 12)) |piece| add(a, &first, piece);

    add(a, &second, u.face(it.author, 14));
    add(a, &second, .{ .text = it.author, .shrink = 0.6, .min = 44 });
    if (repo.len != 0) add(a, &second, .{ .text = repo, .shrink = 2, .min = 50, .optional = true });
    for (it.labels[0..@min(it.labels.len, 2)], 0..) |name, i| {
        var chip = u.chip(name, if (i < it.labelColors.len) it.labelColors[i] else "");
        chip.shrink = 1.2;
        chip.min = 60;
        chip.optional = true;
        chip.space = 4;
        add(a, &second, chip);
    }
    add(a, &second, ui.fill);
    const review = if (pull) m.reviewOf(repo, it.number) else null;
    const pill = if (review) |r| u.l.review_pills[@backingInt(r.state)] else "";
    if (pill.len != 0) {
        const color = dialogs.reviewColor(review.?.state);
        add(a, &second, .{ .kind = .icon, .icon = .ai, .size = 13, .color = color, .space = 3 });
        add(a, &second, .{ .text = pill, .color = color, .shrink = 0.3, .min = 48 });
    }
    const status: struct { ui.Icon, ui.Color, Str } = if (pull and ui.live(it.state) and eq(it.checks, "failure"))
        .{ .failed, ui.red, u.l.checks_failed }
    else if (it.conflict)
        .{ .alert, ui.red, u.fmt("{s}{s}{s}", .{ u.l.conflict_with, it.baseRef, u.l.conflict_end }) }
    else if (eq(state, "draft"))
        .{ .draft, tok(muted), tr.state("draft", s.zh) }
    else if (it.review() != .any or eq(state, "closed") or eq(state, "merged"))
        .{ ui.stateIcon(state, pull), dialogs.statusColor(u, it), tr.statusText(it.*, s.zh) }
    else
        .{ .pull, ui.nothing, "" };
    if (status[2].len != 0) {
        add(a, &second, .{ .kind = .icon, .icon = status[0], .size = 13, .color = status[1], .space = 4 });
        add(a, &second, .{ .text = status[2], .shrink = 0.3, .min = 48 });
    }
    const when = u.ago(it.updatedAt);
    add(a, &second, ui.label(when, 12, 0, tok(muted)));

    const name = u.fmt("{s} #{d} {s} {s} {s} {s} {s}", .{ it.title, it.number, it.author, repo, pill, status[2], when });
    u.layout(.{ .mask = c.VIVA_LAYOUT_BASIS | c.VIVA_LAYOUT_GROW | c.VIVA_LAYOUT_MIN_WIDTH | c.VIVA_LAYOUT_HEIGHT, .grow = 1, .height = row_height });
    if (!u.canvas(1, name, &.{
        .{ .y = 8, .height = 20, .left = 8, .right = 8, .pieces = first.items },
        .{ .y = 31, .height = 18, .left = 30, .right = 8, .pieces = second.items },
    }, .{ .radius = 7, .on = if (m.picking) ticked else shown, .line = more and !shown and !ticked })) return;
    if (choosing) m.togglePick(it.*) else if (!m.picking) m.activate(which);
    u.redraw();
}
fn add(a: std.mem.Allocator, to: *std.ArrayList(Piece), piece: Piece) void {
    to.append(a, piece) catch {};
}
