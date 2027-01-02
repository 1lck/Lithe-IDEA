//! The dialogs, the composer and the AI review, shared by the list and the page.
const std = @import("std");
const model = @import("model.zig");
const document = @import("document.zig");
const tr = @import("i18n.zig");
const ui = @import("ui.zig");
const c = ui.c;
const colors = ui.colors;
const Str = ui.Str;
const Ui = ui.Ui;
const Instance = ui.Instance;
const Status = ui.Status;
const tok = ui.tok;
const str = ui.str;
const snapshot = ui.snapshot;
const eq = ui.eq;
const live = ui.live;
const muted = ui.muted;
const fg = ui.fg;
const ghost = ui.ghost;
const primary = ui.primary;
const secondary = ui.secondary;
const merge_dialog = 1;
const create_dialog = 2;
const checkout_dialog = 3;
const account_dialog = 6;
const color_dialog = 7;
const review_dialog = 8;
const close_dialog = 10;

// The states whose color the user may choose, in the order of the color dialog.
const color_keys = [_]Str{ "reviewRequested", "reReviewRequested", "waitingForAuthor", "updatedSinceReview", "reviewed", "draft", "unknown", "ready", "issueOpen", "closed", "merged" };
fn parseColor(value: Str) ?ui.Color {
    if (value.len != 7 or value[0] != '#') return null;
    for (value[1..]) |ch| if (!std.ascii.isHex(ch)) return null;
    const rgb = std.fmt.parseInt(u32, value[1..], 16) catch return null;
    return ui.rgba(@truncate(rgb >> 16), @truncate(rgb >> 8), @truncate(rgb), 255);
}
/// statusColor is the color of the icon of a row: the chosen one, or that of its state.
pub fn statusColor(u: *Ui, item: *const model.Item) ui.Color {
    const key = if (eq(item.state, "merged") or eq(item.state, "closed")) item.state else if (item.review() != .any) @tagName(item.review()) else if (item.pull) "ready" else "issueOpen";
    return parseColor(u.s.root().model.color(key)) orelse ui.stateColor(item.state);
}
fn accountBody(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    const m = &u.s.model;
    u.text(if (m.login_len == 0) u.l.signed_out else m.login(), 16, 1, fg);
    if (m.account_error) u.text(u.l.account_failed, 13, 0, ui.danger);
    if (m.account_pending != null) {
        if (m.account_action == .wait and m.code_len != 0) {
            const code = m.code[0..m.code_len];
            u.text(u.l.login_hint, 13, 0, muted);
            u.text(code, 22, 1, fg);
            if (u.button(5, u.l.copy_command, secondary)) u.copy(code);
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
    var defaults: [color_keys.len]ui.Color = undefined;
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
        u.icon(if (s.color_index == 8) .issue else .pull, 20, col);
    } else u.text(u.l.invalid_color, 12, 0, ui.danger);
    if (s.model.prefs_error) u.text(u.l.prefs_error, 12, 0, ui.danger);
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
/// notice says what became of the last action.
pub fn notice(u: *Ui, _: void) void {
    const m = &u.s.model;
    var buf: [800]u8 = undefined;
    const token: u32 = switch (m.notice) {
        .done => c.VIVA_COLOR_SUCCESS,
        .previewing, .working => muted,
        .busy, .unknown => c.VIVA_COLOR_WARNING,
        else => ui.danger,
    };
    u.flex();
    u.text(noticeText(u, &buf), 13, 0, token);
    if (m.acting != null) {
        if (u.button(1, u.l.cancel, ghost)) {
            m.cancelAct();
            u.redraw();
        }
    } else if (u.iconButton(2, .close, u.l.close)) {
        m.notice = .none;
        u.redraw();
    }
}
pub fn reviewColor(state: model.ReviewState) ui.Color {
    return switch (state) {
        .queued, .cancelled => tok(muted),
        .running => ui.blue,
        .waiting => ui.amber,
        .ready => ui.purple,
        .posted => ui.green,
        .failed => ui.red,
    };
}
// The AI review of the shown pull request, until the user discards it.
const Shown = struct { record: model.ReviewRecord, body: Str = "" };
/// reviewCard is the AI review of the shown pull request, until the user discards it.
pub fn reviewCard(u: *Ui, r: model.ReviewRecord) void {
    const s = u.s;
    const m = &s.model;
    u.middle();
    u.call(.row, 1, 8, reviewHead, r);
    if (r.active()) u.text(u.l.review_progress[@backingInt(r.state)], 13, 0, muted);
    if (r.reason.len != 0) u.text(r.reason, 13, 0, if (r.state == .failed) ui.danger else c.VIVA_COLOR_WARNING);
    const head = m.detail.?.value.headSha;
    if (r.state == .ready and r.headSha.len == 40 and head.len == 40 and !eq(r.headSha, head)) u.text(u.fmt("{s}{s}{s}", .{ u.l.outdated_prefix, r.headSha[0..7], u.l.outdated_suffix }), 13, 0, c.VIVA_COLOR_WARNING);
    const editing = r.state == .ready and eq(s.review_edit_buf[0..s.review_edit_len], r.id);
    var body: Str = "";
    if (r.state == .ready or (r.state == .posted and s.review_shown)) {
        if (m.reviewText(r)) |content| {
            body = content;
            if (editing) {
                u.layout(.{ .mask = c.VIVA_LAYOUT_HEIGHT, .height = 260 });
                const text = snapshot(u.input(true, 3, u.l.ai_review, u.l.ai_review, if (s.review_restore) s.review_body[0..s.review_body_len] else null));
                s.review_restore = false;
                if (text.len <= s.review_body.len) {
                    @memcpy(s.review_body[0..text.len], text);
                    s.review_body_len = text.len;
                    body = s.review_body[0..text.len];
                } else {
                    body = "";
                    u.text(u.l.form_limit, 12, 0, ui.danger);
                }
            } else {
                u.divider();
                document.draw(u, 2, content, m.repo(), 13.5);
                u.divider();
            }
        } else if (!m.review_text_failed) u.text(u.l.loading, 13, 1, muted);
    }
    u.call(.flow, 4, 5, reviewActions, Shown{ .record = r, .body = body });
}
fn reviewHead(u: *Ui, r: model.ReviewRecord) void {
    u.line(u.l.ai_review, &.{ ui.glyph(.ai, 15, tok(fg)), ui.label(u.l.ai_review, 13.5, ui.semibold, tok(fg)) }, .{ .pad = 0, .height = 24 });
    const color = reviewColor(r.state);
    const name = u.l.review_states[@backingInt(r.state)];
    u.line(name, &.{.{ .text = name, .font = 11, .weight = ui.medium, .color = color, .chip = ui.withAlpha(color, 32) }}, .{ .pad = 0, .height = 20 });
    u.spacer();
    if (u.iconButton(2, .settings, u.l.review_settings)) openReviewSettings(u);
}
fn reviewActions(u: *Ui, data: Shown) void {
    const s = u.s;
    const m = &s.model;
    const r = data.record;
    const editing = eq(s.review_edit_buf[0..s.review_edit_len], r.id);
    if (r.state == .ready and !model.blank(data.body) and m.acting == null and m.account_pending == null and !m.sync_failed) {
        if (u.button(1, u.l.send_review, primary)) m.sendReview(r, .comment, data.body);
        if (live(m.detail.?.value.state)) {
            if (u.button(2, u.l.request_changes, secondary)) m.sendReview(r, .request_changes, data.body);
            if (u.button(3, u.l.approve, secondary)) m.sendReview(r, .approve, data.body);
        }
        if (!editing and u.button(4, u.l.edit_draft, ghost)) {
            s.review_edit_len = r.id.len;
            @memcpy(s.review_edit_buf[0..r.id.len], r.id);
            s.review_body_len = data.body.len;
            @memcpy(s.review_body[0..data.body.len], data.body);
            s.review_restore = true;
            u.redraw();
        }
    }
    if (editing and r.state == .ready and u.button(5, u.l.cancel, ghost)) {
        s.review_edit_len = 0;
        u.redraw();
    }
    if (r.state == .posted and u.button(6, if (s.review_shown) u.l.hide_review else u.l.show_review, ghost)) {
        s.review_shown = !s.review_shown;
        u.redraw();
    }
    if (m.review_pending != null) return;
    if (r.run.len != 0 and u.button(7, u.l.view_chat, if (r.state == .waiting) primary else ghost)) m.openReview(r);
    if (r.active()) {
        if (u.button(8, u.l.stop_review, ghost)) m.stopReview(r);
    } else {
        if (live(m.detail.?.value.state) and u.button(9, u.l.again, ghost)) m.startReview(m.detail.?.value.title);
        if (u.button(10, u.l.discard, ghost)) m.removeReview(r);
    }
}
pub fn openReviewSettings(u: *Ui) void {
    u.s.review_settings_open = true;
    u.s.review_settings_reset = true;
    u.s.model.loadAgents();
    u.redraw();
}
pub fn agentName(u: *Ui, buf: []u8, id: Str) Str {
    const m = &u.s.model;
    const list = m.agents orelse return if (id.len == 0) u.l.agent_auto else id;
    if (id.len != 0) {
        for (list.value.agents) |agent| if (eq(agent.id, id)) return agent.name;
        return std.fmt.bufPrint(buf, "{s} ({s})", .{ id, u.l.agent_none }) catch id;
    }
    const first = if (list.value.agents.len == 0) u.l.agent_none else list.value.agents[0].name;
    return std.fmt.bufPrint(buf, "{s} ({s})", .{ u.l.agent_auto, first }) catch u.l.agent_auto;
}
/// hasReviewNote tells whether an action on an AI review has something to say.
pub fn hasReviewNote(u: *Ui) bool {
    const s = u.s;
    return (s.model.review_note != .none and !s.review_settings_open) or (s.model.review_pending != null and switch (s.model.review_call) {
        .ask, .explain, .fix => true,
        else => false,
    });
}
pub fn reviewNote(u: *Ui, _: void) void {
    const m = &u.s.model;
    u.flex();
    if (m.review_note != .none) {
        u.text(if (m.review_note == .text) m.review_note_buf[0..m.review_note_len] else u.l.review_failed, 13, 0, ui.danger);
        if (u.iconButton(1, .close, u.l.close)) {
            m.review_note = .none;
            u.redraw();
        }
    } else {
        u.text(u.l.opening_chat, 13, 1, muted);
        if (u.button(2, u.l.cancel, ghost)) {
            m.cancelReviewCall();
            u.redraw();
        }
    }
}
fn heading(u: *Ui, key: u32, name: Str, help: Str) void {
    u.middle();
    u.call(.row, key, 2, struct {
        fn run(inner: *Ui, value: [2]Str) void {
            inner.text(value[0], 13, 1, muted);
            _ = inner.iconButton(1, .info, value[1]);
        }
    }.run, .{ name, help });
}
fn reviewSettingsBody(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    const s = u.s;
    const m = &s.model;
    const v = (m.reviews orelse return u.rc).value;
    const reset = s.review_settings_reset;
    const fill = reset or s.review_defaults;
    if (reset) {
        s.review_settings_reset = false;
        s.review_auto = v.settings.auto;
        s.review_agent = 0;
    }
    const was = s.review_agent;
    const place = reset or (m.agents != null and !s.review_agents and was != 0);
    s.review_agents = m.agents != null;
    // Automatic first, then the agents. One that is gone keeps its place until another is chosen.
    var names: [2][600]u8 = undefined;
    var options: [34]c.VivaStr = undefined;
    options[0] = str(agentName(&u, &names[0], ""));
    var count: usize = 1;
    var found = v.settings.agent.len == 0;
    if (m.agents) |list| for (list.value.agents[0..@min(list.value.agents.len, 32)]) |agent| {
        options[count] = str(agent.name);
        count += 1;
        if (!eq(agent.id, v.settings.agent)) continue;
        found = true;
        if (place) s.review_agent = count - 1;
    };
    if (!found) {
        options[count] = str(agentName(&u, &names[1], v.settings.agent));
        count += 1;
        if (place) s.review_agent = count - 1;
    }
    u.text("Agent", 13, 1, muted);
    const picked = u.select(1, "Agent", options[0..count], @intCast(s.review_agent));
    if (picked >= 0 and picked < count) s.review_agent = @intCast(picked);
    heading(&u, 2, u.l.prompt, u.l.prompt_help);
    const prompt: Str = if (s.review_defaults or v.settings.prompt.len == 0) v.defaults.prompt else v.settings.prompt;
    u.layout(.{ .mask = c.VIVA_LAYOUT_HEIGHT, .height = 120 });
    const prompt_text = snapshot(u.input(true, 3, u.l.prompt, u.l.prompt, if (fill) prompt else null));
    heading(&u, 4, u.l.format, u.l.format_help);
    const format: Str = if (s.review_defaults or v.settings.format.len == 0) v.defaults.format else v.settings.format;
    u.layout(.{ .mask = c.VIVA_LAYOUT_HEIGHT, .height = 100 });
    const format_text = snapshot(u.input(true, 5, u.l.format, u.l.format, if (fill) format else null));
    s.review_defaults = false;
    s.review_limit = prompt_text.len > s.prompt_buf.len or format_text.len > s.format_buf.len;
    if (s.review_limit) {
        u.text(u.l.form_limit, 12, 0, ui.danger);
    } else {
        s.prompt_len = prompt_text.len;
        @memcpy(s.prompt_buf[0..prompt_text.len], prompt_text);
        s.format_len = format_text.len;
        @memcpy(s.format_buf[0..format_text.len], format_text);
    }
    heading(&u, 6, u.l.after_review, u.l.after_help);
    const modes = [_]c.VivaStr{ str(u.l.after_modes[0]), str(u.l.after_modes[1]) };
    u.layout(.{ .mask = c.VIVA_LAYOUT_ITEMS, .items = c.VIVA_ALIGN_START });
    const mode = u.choice(true, 7, u.l.after_review, &modes, if (reset) @intFromBool(s.review_auto) else null);
    if (mode >= 0) s.review_auto = mode == 1;
    if (m.review_note != .none) u.text(if (m.review_note == .text) m.review_note_buf[0..m.review_note_len] else u.l.review_failed, 12, 0, ui.danger);
    return u.rc;
}
fn reviewSettingsFooter(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    const s = u.s;
    const m = &s.model;
    if (u.button(1, u.l.defaults, ghost)) {
        s.review_defaults = true;
        u.redraw();
    }
    if (u.button(2, u.l.cancel, ghost)) {
        s.review_settings_open = false;
        u.redraw();
    }
    const v = (m.reviews orelse return u.rc).value;
    if (!s.review_limit and m.review_pending == null and u.button(3, u.l.save, primary)) {
        // The place after the agents is the chosen one that is gone.
        const list = if (m.agents) |a| a.value.agents[0..@min(a.value.agents.len, 32)] else &.{};
        const agent = if (s.review_agent == 0) "" else if (s.review_agent <= list.len) list[s.review_agent - 1].id else v.settings.agent;
        m.saveReviewSettings(.{ .prompt = s.prompt_buf[0..s.prompt_len], .format = s.format_buf[0..s.format_len], .agent = agent, .auto = s.review_auto });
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
    document.draw(&u, 1, source, u.s.model.repo(), 13);
    return u.rc;
}
fn previewDraft(u: *Ui) void {
    u.layout(.{ .mask = c.VIVA_LAYOUT_HEIGHT | c.VIVA_LAYOUT_CLIP, .height = 116, .clip = 1 });
    if (u.rc == c.VIVA_OK) u.rc = c.viva_scroll(u.s.call, u.ctx, &.{ .size = @sizeOf(c.VivaScrollArgs), .key = 710, .flags = c.VIVA_SCROLL_FLAG_SCROLLBARS, .direction = c.VIVA_SCROLL_DIRECTION_VERTICAL, .gap = 5, .children = draftContent, .user = u.s }, null);
}
/// composer writes a comment, or a review of a pull request that is still open.
/// What was typed outlives the popover it is in.
pub fn composer(u: *Ui, _: void) void {
    const s = u.s;
    const m = &s.model;
    if (s.clear_compose) {
        s.draft_preview = false;
        s.form.set(.body, "");
    }
    if (s.draft_preview) {
        previewDraft(u);
        u.middle();
        u.call(.row, 3, 6, struct {
            fn run(inner: *Ui, _: void) void {
                if (inner.tool(3, .pencil, inner.l.edit_draft, .{})) {
                    inner.s.draft_preview = false;
                    inner.s.restore_draft = true;
                    inner.redraw();
                }
            }
        }.run, {});
        return;
    }
    u.layout(.{ .mask = c.VIVA_LAYOUT_HEIGHT, .height = 110 });
    const text = snapshot(u.input(true, 1, u.l.compose, u.l.compose, if (s.clear_compose or s.restore_draft) s.form.body() else null));
    s.restore_draft = false;
    s.clear_compose = false;
    if (text.len <= model.max_body) s.form.set(.body, text);
    if (m.review_empty_error) u.text(u.l.review_needs_body, 12, 0, ui.danger);
    if (m.acting != null or m.sync_failed or m.account_pending != null) return;
    u.middle();
    u.call(.flow, 2, 6, composerButtons, {});
    if (u.rc != c.VIVA_OK) return;
    if (text.len > model.max_body) {
        s.pressed = null;
        s.draft_preview = false;
        return u.text(u.l.form_limit, 12, 0, ui.danger);
    }
    if (s.draft_preview) return u.redraw();
    const pressed = s.pressed orelse return;
    s.pressed = null;
    // Comments and change requests need text; an approval may be empty.
    if (pressed != .approve and model.blank(text)) {
        m.review_empty_error = pressed == .request_changes;
        return u.redraw();
    }
    m.review_empty_error = false;
    m.act(pressed, text, .merge, &s.form);
    u.redraw();
}
fn composerButtons(u: *Ui, _: void) void {
    const s = u.s;
    const m = &s.model;
    if (u.tool(1, .comment, if (m.kind == .issues) u.l.send_reply else u.l.comment, .{ .main = true })) s.pressed = .comment;
    // A review that waits to be read has its own verdict buttons. Two sets with
    // the same names would send different texts.
    const record = m.reviewOf(m.repo(), m.editor_number);
    if (m.kind == .pulls and live(m.detail.?.value.state) and (record == null or record.?.state != .ready)) {
        if (u.tool(2, .check, u.l.approve, .{})) s.pressed = .approve;
        if (u.tool(3, .pencil, u.l.request_changes, .{})) s.pressed = .request_changes;
    }
    if (u.tool(4, .eye, u.l.draft_preview, .{ .border = false })) s.draft_preview = true;
}
fn mergeBody(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    const m = &u.s.model;
    const item = m.item() orelse return u.rc;
    var buf: [1024]u8 = undefined;
    u.text(u.fmt("#{d}  {s}", .{ item.number, item.title }), 13, 2, fg);
    u.text(u.fmt("{s} ← {s}", .{ item.baseRef, item.headRef }), 12, 1, muted);
    var options: [3]c.VivaStr = undefined;
    for (u.l.merge_methods, &options) |name, *option| option.* = str(name);
    const set: ?i32 = if (u.s.merge_reset) @backingInt(u.s.merge_method) else null;
    u.s.merge_reset = false;
    u.layout(.{ .mask = c.VIVA_LAYOUT_ITEMS, .items = c.VIVA_ALIGN_START });
    const value = u.choice(true, 1, u.l.merge_title, &options, set);
    if (value >= 0 and value < 3) u.s.merge_method = @fromBackingInt(@intCast(value));
    const method = u.l.merge_methods[@backingInt(u.s.merge_method)];
    u.text(std.fmt.bufPrint(&buf, "{s}{d}{s}{s}{s}{s}{s}", .{ u.l.merge_prefix, item.number, u.l.merge_into, item.baseRef, u.l.merge_using, method, u.l.merge_end }) catch u.l.merge_title, 13, 0, fg);
    return u.rc;
}
fn checkoutBody(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    const m = &u.s.model;
    const item = m.item() orelse return u.rc;
    var buf: [512]u8 = undefined;
    u.text(u.fmt("#{d}  {s}", .{ item.number, item.title }), 13, 2, fg);
    u.text(u.fmt("{s} ← {s}", .{ item.baseRef, item.headRef }), 12, 1, muted);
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
        if (m.compare_failed) u.text(u.l.compare_failed, 13, 0, ui.danger) else if (m.compare_pending != null) u.text(u.l.loading, 13, 1, muted) else {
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
    if (f.overflow) u.text(u.l.form_limit, 12, 0, ui.danger);
    if (f.head().len != 0 and eq(f.head(), f.base())) u.text(u.l.same_branch, 12, 0, ui.danger);
    if (m.branch_len != 0 and !m.branch_published and eq(f.head(), m.branchName())) {
        var wbuf: [384]u8 = undefined;
        const warn = std.fmt.bufPrint(&wbuf, "{s}{s}{s}", .{ u.l.branch_unpublished_prefix, m.branchName(), u.l.branch_unpublished_suffix }) catch u.l.branch_unpublished_suffix;
        u.text(warn, 12, 0, c.VIVA_COLOR_WARNING);
    }
    if ((m.action == .create or m.action == .publish) and m.notice != .none) {
        var buf: [800]u8 = undefined;
        u.text(noticeText(&u, &buf), 13, 0, if (m.notice == .working) muted else if (m.notice == .done) c.VIVA_COLOR_SUCCESS else ui.danger);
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
fn closeBody(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    const item = u.s.model.item() orelse return u.rc;
    u.text(u.fmt("#{d}  {s}", .{ item.number, item.title }), 13, 2, fg);
    u.text(u.l.close_question, 13, 0, muted);
    return u.rc;
}
fn closeFooter(ctx: c.VivaCtx, raw: ?*anyopaque) callconv(.c) Status {
    var u = Ui.init(ctx, raw);
    const m = &u.s.model;
    if (u.button(1, u.l.cancel, ghost)) {
        u.s.close_open = false;
        u.redraw();
    } else if (u.button(2, if (m.kind == .pulls) u.l.close_pull else u.l.close_issue, c.VIVA_BUTTON_DANGER)) {
        u.s.close_open = false;
        m.act(.close, "", .merge, &u.s.form);
        u.redraw();
    }
    return u.rc;
}
/// pullRequest shows the dialogs that ask before something happens to the shown one.
pub fn pullRequest(u: *Ui) void {
    const s = u.s;
    const m = &s.model;
    if (m.preview != null and u.dialog(checkout_dialog, u.l.checkout_title, checkoutBody, checkoutFooter)) m.preview = null;
    if (m.merge_open and u.dialog(merge_dialog, u.l.merge_title, mergeBody, mergeFooter)) m.merge_open = false;
    if (s.close_open and u.dialog(close_dialog, if (m.kind == .pulls) u.l.close_pull else u.l.close_issue, closeBody, closeFooter)) s.close_open = false;
}
/// create is the dialog of a new pull request.
pub fn create(u: *Ui) void {
    const s = u.s;
    const m = &s.model;
    if (!s.create_open or !u.dialog(create_dialog, if (m.publication != null) u.l.publish_branch else u.l.new_pr, createBody, createFooter)) return;
    if (m.notice == .previewing) m.cancelAct();
    m.publication = null;
    m.clearComparison();
    s.compare_open = false;
    s.create_open = false;
}
/// common shows the dialogs every surface has.
pub fn common(u: *Ui) void {
    const s = u.s;
    const m = &s.model;
    if (s.account_open and u.dialog(account_dialog, u.l.account, accountBody, accountFooter)) {
        m.cancelAccount();
        s.account_open = false;
    }
    if (m.review_saved) {
        m.review_saved = false;
        s.review_settings_open = false;
    }
    if (s.review_settings_open and m.reviews != null and u.dialog(review_dialog, u.l.review_settings, reviewSettingsBody, reviewSettingsFooter)) s.review_settings_open = false;
    if (s.color_open and u.dialog(color_dialog, u.l.colors, colorBody, colorFooter)) s.color_open = false;
}
/// signedIn is false while there is no account to show anything for. It says so.
pub fn signedIn(u: *Ui) bool {
    const m = &u.s.model;
    if (!m.account_error and m.account_known and m.login_len != 0 and (m.account_pending == null or m.account_action == .status)) return true;
    u.pad(16, 16);
    u.call(.column, 30, 10, struct {
        fn run(inner: *Ui, _: void) void {
            const mm = &inner.s.model;
            if (mm.account_pending == null) inner.text(if (mm.account_error) inner.l.account_failed else inner.l.signed_out, 13.5, 0, muted) else inner.text(inner.l.loading, 13.5, 1, muted);
            inner.middle();
            inner.call(.flow, 1, 8, signButtons, {});
        }
    }.run, {});
    return false;
}
fn signButtons(u: *Ui, _: void) void {
    const s = u.s;
    const m = &s.model;
    if (m.account_pending != null) {
        if (!s.account_open and u.tool(34, .close, u.l.cancel, .{})) {
            m.cancelAccount();
            u.redraw();
        }
        return;
    }
    if (u.tool(31, .user, u.l.account, .{})) {
        s.account_open = true;
        s.logout_confirm = false;
        u.redraw();
    }
    if (u.tool(32, .refresh, u.l.sync, .{ .border = false })) {
        m.account(.status);
        u.redraw();
    }
}
pub fn showToast(u: *Ui, m: *model.Model) void {
    const action = m.toast orelse return;
    m.toast = null;
    const text = u.l.done[@backingInt(action)];
    m.notify("info", if (action == .create) u.fmt("{s} #{d}", .{ text, m.notice_number }) else text);
}
