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
const merge_dialog = 1;
const create_dialog = 2;

fn str(value: Str) c.VivaStr {
    return .{ .data = value.ptr, .len = @intCast(value.len) };
}
fn snapshot(input: c.VivaInputState) Str {
    return if (input.value.len == 0) "" else input.value.data[0..input.value.len];
}
fn color(value: Str) u32 {
    for ([_]Str{ "failure", "timed_out", "action_required", "removed", "closed" }) |name| if (std.ascii.eqlIgnoreCase(value, name)) return c.VIVA_COLOR_DANGER;
    for ([_]Str{ "open", "success", "added" }) |name| if (std.ascii.eqlIgnoreCase(value, name)) return c.VIVA_COLOR_SUCCESS;
    for ([_]Str{ "queued", "pending", "in_progress" }) |name| if (std.ascii.eqlIgnoreCase(value, name)) return c.VIVA_COLOR_WARNING;
    for ([_]Str{ "unread", "merged", "reviewed", "updatedSinceReview" }) |name| if (std.ascii.eqlIgnoreCase(value, name)) return c.VIVA_COLOR_INFO;
    return muted;
}
// Inbox status colors mirror the old sidebar: red needs review, orange
// re-review, yellow waiting, purple updated since review, blue reviewed.
fn statusColor(status: Str, pull: bool) u32 {
    if (eq(status, "reviewRequested")) return c.VIVA_COLOR_DANGER;
    if (eq(status, "reReviewRequested") or eq(status, "waitingForAuthor")) return c.VIVA_COLOR_WARNING;
    if (eq(status, "updatedSinceReview") or eq(status, "reviewed")) return c.VIVA_COLOR_INFO;
    if (eq(status, "draft") or eq(status, "unknown")) return muted;
    return if (pull) c.VIVA_COLOR_SUCCESS else c.VIVA_COLOR_SUCCESS;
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
    fn select(u: *Ui, key: u32, name: Str, options: []const c.VivaStr, set: ?i32) i32 {
        var state: c.VivaChoiceState = .{ .size = @sizeOf(c.VivaChoiceState) };
        if (u.rc != c.VIVA_OK) return -1;
        const label = str(name);
        const args = c.VivaChoiceArgs{ .size = @sizeOf(c.VivaChoiceArgs), .key = key, .flags = if (set != null) c.VIVA_CHOICE_SET_VALUE else 0, .value = set orelse 0, .label = &label, .options = if (options.len == 0) null else options.ptr, .count = @intCast(options.len), .owner = u.s.model.owner, .generation = u.s.generation };
        u.rc = c.viva_select(u.s.call, u.ctx, &args, &state);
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
// The inbox filter popover: author, repository, review state, label,
// assignee, requested reviewer and "related to me".
fn inboxFilters(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    const m = &u.s.model;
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
        const state = u.field(item.key, item.label, item.label, initial);
        if (state.flags & c.VIVA_INPUT_CHANGED != 0) m.setFilterText(item.field, snapshot(state));
    }
    var options: [8]c.VivaStr = undefined;
    for (u.l.review_options, &options) |name, *option| option.* = str(name);
    const current: i32 = @backingInt(m.review_filter);
    const picked = u.select(3, u.l.f_review, &options, current);
    if (picked >= 0 and picked < 8 and picked != current) m.setReviewFilter(@fromBackingInt(@intCast(@as(u4, @intCast(picked)))));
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
        m.resetFilters();
        u.s.clear_filter = true;
        u.clearNotice();
        u.redraw();
        return u.rc;
    }
    u.flex();
    var buf: [96]u8 = undefined;
    const show = std.fmt.bufPrint(&buf, "{s}{d}{s}", .{ u.l.show_prefix, m.count, u.l.show_suffix }) catch unreachable;
    if (u.button(2, show, primary)) {
        m.filter_open = false;
        u.redraw();
    }
    m.filter_reset = false;
    return u.rc;
}
fn topBar(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    const m = &u.s.model;
    if (m.view == .inbox) {
        if (u.button(1, u.l.back, ghost)) {
            u.resetDetail();
            m.leaveInbox();
            u.redraw();
            return u.rc;
        }
        u.text(u.l.inbox, 14, 1, fg);
        var sbuf: [512]u8 = undefined;
        if (m.activeFilters() != 0) {
            const summary = inboxSummary(&u, &sbuf);
            u.text(summary, 12, 1, muted);
            if (u.button(2, u.l.clear, ghost)) {
                m.resetFilters();
                u.s.clear_filter = true;
                u.clearNotice();
                u.redraw();
            }
        }
        if (m.inbox_pending != 0) u.text(u.l.refreshing, 12, 1, muted);
        u.flex();
        if (u.button(3, u.l.read, ghost)) {
            m.markAllRead();
            u.redraw();
        }
        if (u.button(4, u.l.refresh, ghost)) {
            u.resetDetail();
            m.inboxRefresh();
            u.redraw();
        }
    } else {
        if (u.button(1, u.l.inbox, secondary)) {
            u.resetDetail();
            m.enterInbox();
            u.redraw();
            return u.rc;
        }
        const list_view = m.selected == null and m.parent == 0 and m.kind != .files and m.kind != .checks;
        if (list_view or m.pending != null or m.acting == null) {
            u.flex();
            if (list_view and u.button(2, u.l.new_pr, secondary)) {
                u.s.create_open = true;
                u.s.create_reset = true;
                u.clearNotice();
                u.redraw();
            }
            if (m.pending != null) {
                if (u.button(4, u.l.cancel, secondary)) {
                    m.cancelPending();
                    u.redraw();
                }
            } else if (m.acting == null and u.button(3, u.l.refresh, ghost)) {
                if (m.selected) |index| {
                    u.resetDetail();
                    m.open(index);
                } else if (m.kind == .files or m.kind == .checks) {
                    m.load(m.repo(), m.kind, m.page, m.parent);
                } else {
                    m.loadRepoList(m.page);
                }
                u.redraw();
            }
        }
    }
    return u.rc;
}
// Repository switcher: follow the project origin or a registered repository.
fn repoBar(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    const m = &u.s.model;
    const selected = m.selectedRepo();
    var options: [model.max_repos + 1]c.VivaStr = undefined;
    var origin_buf: [model.max_repo + 64]u8 = undefined;
    const origin_label = if (selected.len == 0 and m.resolved().len != 0)
        std.fmt.bufPrint(&origin_buf, "{s}{s}", .{ u.l.origin_prefix, m.resolved() }) catch u.l.origin
    else
        u.l.origin;
    options[0] = str(origin_label);
    var count: usize = 1;
    if (m.repos) |r| {
        for (r.value.registered) |repo| {
            if (count > model.max_repos) break;
            options[count] = str(repo);
            count += 1;
        }
    }
    var current: i32 = 0;
    if (selected.len != 0) {
        if (m.repos) |r| {
            for (r.value.registered, 0..) |repo, i| {
                if (i >= model.max_repos) break;
                if (std.ascii.eqlIgnoreCase(repo, selected)) {
                    current = @intCast(i + 1);
                    break;
                }
            }
        }
    }
    u.layout(.{ .mask = c.VIVA_LAYOUT_GROW | c.VIVA_LAYOUT_MIN_WIDTH, .grow = 1, .min_width = 110 });
    const value = u.select(20, u.l.repo, options[0..count], current);
    if (value != current and value >= 0 and value < count and m.repos_pending == null) {
        const opt = options[@intCast(value)];
        m.repoSelect(opt.data[0..@intCast(opt.len)]);
        u.redraw();
    }
    if (u.button(21, u.l.add, ghost)) {
        u.s.add_open = true;
        u.s.add_reset = true;
        u.s.add_error = false;
        u.redraw();
    }
    if (selected.len != 0 and u.button(22, u.l.remove, ghost)) {
        m.repoRemove();
        u.redraw();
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
fn filterBar(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    const m = &u.s.model;
    const options = [_]c.VivaStr{ str(u.l.states[0]), str(u.l.states[1]), str(u.l.states[2]) };
    const current: i32 = @backingInt(m.state);
    u.layout(.{ .mask = c.VIVA_LAYOUT_GROW, .grow = 1 });
    const value = u.select(25, u.l.filter_label, &options, current);
    if (value != current and value >= 0 and value <= 2) {
        m.setState(switch (value) {
            0 => .open,
            1 => .closed,
            else => .all,
        });
        u.redraw();
    }
    return u.rc;
}
fn kindBar(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    const m = &u.s.model;
    const counts = [3]usize{ m.all_count, m.issue_count, m.pr_count };
    const filters = [3]model.KindFilter{ .all, .issues, .pr };
    var buf: [128]u8 = undefined;
    for (counts, filters, 0..) |count, filter, i| {
        const label = std.fmt.bufPrint(&buf, "{s} {d}", .{ u.l.kinds[i], count }) catch unreachable;
        const active = m.kind_filter == filter;
        if (u.button(@intCast(30 + i), label, if (active) primary else ghost)) {
            m.setKindFilter(filter);
            u.redraw();
        }
    }
    return u.rc;
}
fn searchBar(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    const m = &u.s.model;
    u.flex();
    const input = u.field(7, u.l.search, u.l.search, if (u.s.clear_filter) "" else null);
    u.s.clear_filter = false;
    if (input.flags & c.VIVA_INPUT_CHANGED != 0) m.search(snapshot(input));
    if (m.view == .inbox and u.button(2, u.l.filters, ghost)) {
        m.filter_open = !m.filter_open;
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
    // Viva list rows are horizontal. Give each item a clipped column so
    // even long titles cannot push state and author out of the viewport.
    var data = RowData{ .instance = u.s, .index = m.matches[row] };
    u.layout(.{ .mask = c.VIVA_LAYOUT_MIN_WIDTH | c.VIVA_LAYOUT_CLIP, .clip = 1 });
    if (u.rc != c.VIVA_OK) return u.rc;
    return c.viva_column(u.s.call, ctx, 2, 1, 2, rowContent, &data);
}
fn rowContent(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    const data: *const RowData = @ptrCast(@alignCast(raw.?));
    var u = Ui.init(ctx, data.instance);
    const m = &u.s.model;
    const index = data.index;
    const page = m.pageOf() orelse return c.VIVA_ERR_INVALID_ARG;
    if (index >= page.items.len) return c.VIVA_ERR_INVALID_ARG;
    const item = page.items[index];
    u.layout(.{ .mask = c.VIVA_LAYOUT_SELF | c.VIVA_LAYOUT_CLIP, .self = c.VIVA_ALIGN_START, .clip = 1 });
    u.tip(item.title);
    // Bound the button label; the full title is available on hover and in detail.
    var buf: [128]u8 = undefined;
    const short = shortTitle(item.title, &buf);
    if (u.button(1, short, ghost)) {
        u.resetDetail();
        m.open(index);
        u.redraw();
    }
    var meta = RowData{ .instance = data.instance, .index = data.index };
    if (u.rc == c.VIVA_OK) u.rc = c.viva_row(u.s.call, ctx, 2, 0, 6, metaContent, &meta);
    u.divider();
    return u.rc;
}
fn metaContent(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    const data: *const RowData = @ptrCast(@alignCast(raw.?));
    var u = Ui.init(ctx, data.instance);
    const m = &u.s.model;
    const page = m.pageOf() orelse return c.VIVA_ERR_INVALID_ARG;
    if (data.index >= page.items.len) return c.VIVA_ERR_INVALID_ARG;
    const item = page.items[data.index];
    var buf: [800]u8 = undefined;
    if (m.inboxStyle()) {
        const info = if (m.view == .inbox and item.repo.len != 0) blk: {
            const dot: Str = if (m.unread(item)) "● " else "";
            break :blk std.fmt.bufPrint(&buf, "{s}{s}  ·  #{d}  ·  @{s}", .{ dot, item.repo, item.number, item.author }) catch unreachable;
        } else std.fmt.bufPrint(&buf, "#{d}  ·  @{s}", .{ item.number, item.author }) catch unreachable;
        u.text(info, 12, 1, muted);
        u.text(tr.statusText(item.reviewStatus, item.pull, u.s.zh), 12, 1, statusColor(item.reviewStatus, item.pull));
    } else {
        const info = if (item.headRef.len != 0 and item.baseRef.len != 0)
            std.fmt.bufPrint(&buf, "#{d}  ·  {s}  ·  {s} → {s}", .{ item.number, item.author, item.headRef, item.baseRef }) catch unreachable
        else
            std.fmt.bufPrint(&buf, "#{d}  ·  {s}", .{ item.number, item.author }) catch unreachable;
        u.text(info, 12, 1, muted);
        if (!eq(item.state, "open")) u.text(tr.state(item.state, u.s.zh), 12, 1, color(item.state));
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
        u.rc = c.viva_list(u.s.call, u.ctx, &.{ .size = @sizeOf(c.VivaListArgs), .key = m.list_key, .row_count = @intCast(m.count), .grow = 1, .row_height = 58, .row_callback = listRow, .user = u.s });
    }
    if (m.view == .repository and m.kind == .pulls) u.row(8, pager);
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
    if (m.kind == .issues) {
        if (m.item()) |it| if (it.labels.len != 0) {
            var lbuf: [400]u8 = undefined;
            var llen: usize = 0;
            for (it.labels) |label| {
                if (label.len == 0) continue;
                const sep: Str = "  ·  ";
                if (llen + sep.len + label.len > lbuf.len) break;
                if (llen != 0) {
                    @memcpy(lbuf[llen .. llen + sep.len], sep);
                    llen += sep.len;
                }
                @memcpy(lbuf[llen .. llen + label.len], label);
                llen += label.len;
            }
            var obuf: [440]u8 = undefined;
            u.text(std.fmt.bufPrint(&obuf, "{s}: {s}", .{ u.l.labels_label, lbuf[0..llen] }) catch unreachable, 12, 1, muted);
        };
    }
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
    var total = d.comments.len;
    for (m.more_pages[0..m.more_len]) |slot| if (slot) |page| {
        total += page.value.comments.len;
    };
    const last = m.lastPage() orelse d;
    var buf: [64]u8 = undefined;
    u.text(std.fmt.bufPrint(&buf, "{s} ({d}{s})", .{ u.l.comments, total, if (last.moreComments) "+" else "" }) catch unreachable, 13, 1, muted);
    if (total == 0) u.text(u.l.no_comments, 13, 0, muted);
    for (d.comments) |comment| drawComment(&u, comment);
    for (m.more_pages[0..m.more_len]) |slot| if (slot) |page| {
        for (page.value.comments) |comment| drawComment(&u, comment);
    };
    if (last.moreComments) {
        if (m.more_len >= m.more_pages.len) {
            u.text(u.l.more_comments, 12, 0, muted);
        } else if (u.button(1, u.l.load_more, secondary)) {
            m.loadMoreComments();
            u.redraw();
        }
    }
    if (m.more_failed) u.text(u.l.more_failed, 12, 0, c.VIVA_COLOR_DANGER);
    if (kind == .pulls) drawThreads(&u, d);
    return u.rc;
}
fn drawComment(u: *Ui, comment: model.Comment) void {
    var meta: [400]u8 = undefined;
    const date = comment.created[0..@min(comment.created.len, 10)];
    u.text(std.fmt.bufPrint(&meta, "{s}  ·  {s}", .{ comment.author, date }) catch unreachable, 12, 1, muted);
    const cut = boundary(comment.body, chunk_bytes);
    var clipped: [chunk_bytes + 4]u8 = undefined;
    const shown = if (cut < comment.body.len) std.fmt.bufPrint(&clipped, "{s}…", .{comment.body[0..cut]}) catch unreachable else comment.body;
    u.text(if (shown.len == 0) " " else shown, 14, 0, fg);
    u.divider();
}
// Review threads grouped under their file, replies indented with an arrow.
fn drawThreads(u: *Ui, d: model.Detail) void {
    u.divider();
    var roots: usize = 0;
    for (d.threads) |thread| if (thread.replyTo == 0) {
        roots += 1;
    };
    var buf: [96]u8 = undefined;
    u.text(std.fmt.bufPrint(&buf, "{s} ({d})", .{ u.l.review_threads, roots }) catch unreachable, 13, 1, muted);
    if (d.threadsFailed) {
        u.text(u.l.threads_failed, 12, 0, c.VIVA_COLOR_DANGER);
        return;
    }
    if (d.threads.len == 0) {
        u.text(u.l.no_review_threads, 13, 0, muted);
        return;
    }
    var last: Str = "";
    for (d.threads) |thread| {
        if (thread.path.len != 0 and !eq(thread.path, last)) {
            last = thread.path;
            u.text(thread.path, 13, 1, fg);
        }
        var line_buf: [48]u8 = undefined;
        const line = if (thread.line > 0)
            std.fmt.bufPrint(&line_buf, "{s}{d}", .{ u.l.thread_line_prefix, thread.line }) catch unreachable
        else
            u.l.thread_outdated;
        var meta: [600]u8 = undefined;
        const date = thread.created[0..@min(thread.created.len, 10)];
        const prefix = if (thread.replyTo != 0) "↳ " else "";
        u.text(std.fmt.bufPrint(&meta, "{s}{s}  ·  {s}  ·  {s}", .{ prefix, thread.author, date, line }) catch unreachable, 12, 1, muted);
        const cut = boundary(thread.body, chunk_bytes);
        var clipped: [chunk_bytes + 4]u8 = undefined;
        const shown = if (cut < thread.body.len) std.fmt.bufPrint(&clipped, "{s}…", .{thread.body[0..cut]}) catch unreachable else thread.body;
        u.text(if (shown.len == 0) " " else shown, 14, 0, fg);
        u.divider();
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
    var buf: [320]u8 = undefined;
    var title: [128]u8 = undefined;
    u.text(std.fmt.bufPrint(&buf, "#{d}  {s}", .{ item.number, shortTitle(item.title, &title) }) catch unreachable, 13, 2, fg);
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
    u.text(std.fmt.bufPrint(&buf, "{s}{d}{s}{s}{s}{s}{s}", .{ u.l.merge_prefix, item.number, u.l.merge_into, base, u.l.merge_using, method, u.l.merge_end }) catch unreachable, 13, 0, fg);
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
    u.row(2, topBar);
    u.divider();
    const sub_list = m.kind == .files or m.kind == .checks;
    if (m.view == .repository and m.selected == null and m.parent == 0 and !sub_list) {
        u.row(3, repoBar);
        if (u.s.add_open) {
            u.row(4, addForm);
            if (u.s.add_error) u.text(u.l.repo_invalid, 12, 0, c.VIVA_COLOR_DANGER);
        }
        u.row(5, filterBar);
    }
    if (m.selected == null and !sub_list) {
        if (m.view == .inbox or m.state == .open) u.row(6, kindBar);
        u.row(7, searchBar);
        if (m.view == .inbox and m.filter_open) u.column(13, inboxFilters);
    }
    if (m.parent != 0 and m.selected == null) u.row(8, listBack);
    if (m.selected != null) u.flow(9, actions);
    if (m.notice != .none) u.row(10, noticeRow);
    if (m.view == .inbox and m.inbox_failed_len != 0) {
        var fbuf: [800]u8 = undefined;
        const failed = std.fmt.bufPrint(&fbuf, "{s}{s}{s}", .{ u.l.failed_prefix, m.failedRepos(), u.l.failed_suffix }) catch unreachable;
        u.text(failed, 12, 0, c.VIVA_COLOR_DANGER);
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
            if (u.rc == c.VIVA_OK) u.rc = c.viva_scroll(u.s.call, ctx, &.{ .size = @sizeOf(c.VivaScrollArgs), .key = @truncate(500 +% m.seq +% u.s.body_start), .flags = c.VIVA_SCROLL_FLAG_SCROLLBARS, .direction = c.VIVA_SCROLL_DIRECTION_VERTICAL, .grow = 1, .gap = 8, .children = detailBody, .user = u.s }, null);
            if (d.value.body.len > chunk_bytes) u.row(12, parts);
            const kind = m.detailKind();
            if (m.kind != .files and (kind == .pulls or kind == .issues)) u.column(11, composer);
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
    if (m.phase == .idle and m.repos == null and m.repos_pending == null) m.loadRepos();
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
