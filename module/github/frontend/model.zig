const std = @import("std");
// Generated from viva.h and lithe_native.h by `zig translate-c` in the build script.
pub const c = @import("c");
pub const Str = []const u8;
pub const Kind = enum { pulls, issues, notifications, checks, files, inbox };
pub const Item = struct { number: u64, title: Str, state: Str, url: Str, author: Str, repo: Str = "", pull: bool = false };
pub const Page = struct { repo: Str, items: []const Item, hasNext: bool };
pub const Comment = struct { author: Str, body: Str, created: Str };
pub const Detail = struct { title: Str, body: Str, state: Str, url: Str, author: Str, branch: Str = "", comments: []const Comment = &.{}, moreComments: bool = false };
pub const Outcome = struct { ok: bool, number: u64 = 0, url: Str = "", message: Str = "" };
pub const Phase = enum { idle, loading, ready, cancelled, failed, invalid, busy, malformed };
pub const Action = enum { comment, approve, request_changes, merge, create, checkout };
// The state of the latest write. `unknown` means it was cancelled after it was sent.
pub const Notice = enum { none, working, done, rejected, failed, busy, unknown };
pub const MergeMethod = enum { merge, squash, rebase };
pub const alloc = std.heap.c_allocator;
pub const max_body = 65536;
const max_repo = 140;
const max_rows = 100;
const max_comments = 100;
const max_reply = 1024 * 1024;
const max_message = 512;

fn containsIgnoreCase(haystack: Str, needle: Str) bool {
    if (needle.len > haystack.len) return false;
    for (0..haystack.len - needle.len + 1) |i| {
        if (std.ascii.eqlIgnoreCase(haystack[i..][0..needle.len], needle)) return true;
    }
    return false;
}
fn validRepo(text: Str) bool {
    if (text.len == 0) return true;
    if (text.len > max_repo) return false;
    const slash = std.mem.indexOfScalar(u8, text, '/') orelse return false;
    if (slash == 0 or slash > 39 or slash + 1 == text.len or text.len - slash - 1 > 100) return false;
    if (text[0] == '-' or text[slash - 1] == '-') return false;
    const name = text[slash + 1 ..];
    if (std.mem.eql(u8, name, ".") or std.mem.eql(u8, name, "..")) return false;
    for (text, 0..) |ch, i| {
        if (i == slash or std.ascii.isAlphanumeric(ch) or ch == '-') continue;
        if (i > slash and (ch == '.' or ch == '_')) continue;
        return false;
    }
    return true;
}
fn short(item: anytype) bool {
    return item.title.len <= 4096 and item.author.len <= 256 and item.state.len <= 256 and item.url.len <= 4096;
}
pub fn blank(text: Str) bool {
    return std.mem.trim(u8, text, " \t\r\n").len == 0;
}

// Fields of the new pull request form, copied out of host snapshots each paint.
pub const Form = struct {
    title_buf: [256]u8 = undefined,
    title_len: usize = 0,
    head_buf: [255]u8 = undefined,
    head_len: usize = 0,
    base_buf: [255]u8 = undefined,
    base_len: usize = 0,
    body_buf: [max_body]u8 = undefined,
    body_len: usize = 0,
    draft: bool = false,
    fn put(buf: []u8, len: *usize, text: Str) void {
        len.* = @min(text.len, buf.len);
        @memcpy(buf[0..len.*], text[0..len.*]);
    }
    pub fn set(f: *Form, field: enum { title, head, base, body }, text: Str) void {
        switch (field) {
            .title => put(&f.title_buf, &f.title_len, text),
            .head => put(&f.head_buf, &f.head_len, text),
            .base => put(&f.base_buf, &f.base_len, text),
            .body => put(&f.body_buf, &f.body_len, text),
        }
    }
    pub fn title(f: *const Form) Str {
        return std.mem.trim(u8, f.title_buf[0..f.title_len], " \t\r\n");
    }
    pub fn head(f: *const Form) Str {
        return std.mem.trim(u8, f.head_buf[0..f.head_len], " \t\r\n");
    }
    pub fn base(f: *const Form) Str {
        return std.mem.trim(u8, f.base_buf[0..f.base_len], " \t\r\n");
    }
    pub fn body(f: *const Form) Str {
        return f.body_buf[0..f.body_len];
    }
};

// One visible destination per instance. Retain the page while drilling down;
// never use the native callback's borrowed bytes as backing storage.
pub const Model = struct {
    owner: u64,
    invoke: c.LitheNativeInvoke = null,
    cancel: c.LitheNativeCancel = null,
    stopped: bool = false,
    seq: u64 = 0,
    pending: ?u64 = null,
    repo_buf: [max_repo]u8 = undefined,
    repo_len: usize = 0,
    kind: Kind = .pulls,
    page: u32 = 1,
    // PR number for the checks and files lists; 0 for repository-wide lists.
    parent: u64 = 0,
    phase: Phase = .idle,
    list: ?std.json.Parsed(Page) = null,
    selected: ?usize = null,
    detail: ?std.json.Parsed(Detail) = null,
    matches: [max_rows]usize = undefined,
    count: usize = 0,
    filter: [128]u8 = undefined,
    filter_len: usize = 0,
    filter_too_long: bool = false,
    list_key: u32 = 100,
    // A write runs beside the view request so the detail stays visible.
    acting: ?u64 = null,
    action: Action = .comment,
    notice: Notice = .none,
    notice_number: u64 = 0,
    message_buf: [max_message]u8 = undefined,
    message_len: usize = 0,
    // Set after a successful comment or review so the composer clears.
    sent: bool = false,
    // Set after a successful create so the form closes.
    created: bool = false,

    pub fn repo(m: *const Model) Str {
        return m.repo_buf[0..m.repo_len];
    }
    pub fn resolved(m: *const Model) Str {
        if (m.list) |l| if (l.value.repo.len != 0) return l.value.repo;
        return m.repo();
    }
    pub fn item(m: *const Model) ?Item {
        const index = m.selected orelse return null;
        return m.list.?.value.items[index];
    }
    // Inbox rows carry their own repository and open as a PR or an issue.
    pub fn detailKind(m: *const Model) Kind {
        if (m.kind != .inbox) return m.kind;
        const it = m.item() orelse return .issues;
        return if (it.pull) .pulls else .issues;
    }
    pub fn detailRepo(m: *const Model) Str {
        if (m.item()) |it| if (it.repo.len != 0) return it.repo;
        return m.resolved();
    }
    pub fn message(m: *const Model) Str {
        return m.message_buf[0..m.message_len];
    }
    fn invalidate(m: *Model) void {
        const old = m.pending orelse return;
        m.pending = null;
        // A claimed reply may already be on its way. The ID check is decisive.
        _ = m.cancel.?(m.owner, old);
    }
    pub fn cancelPending(m: *Model) void {
        if (m.pending == null) return;
        m.invalidate();
        // Keep the destination for Refresh, including a selected detail or a PR's lists.
        m.phase = .cancelled;
    }
    pub fn cancelAct(m: *Model) void {
        const old = m.acting orelse return;
        m.acting = null;
        _ = m.cancel.?(m.owner, old);
        m.notice = .unknown;
    }
    fn clearDetail(m: *Model) void {
        if (m.detail) |value| value.deinit();
        m.detail = null;
    }
    fn clearPage(m: *Model) void {
        m.clearDetail();
        if (m.list) |value| value.deinit();
        m.list = null;
        m.count = 0;
        m.selected = null;
    }
    pub fn stop(m: *Model) void {
        // The host retires the bridge (cancelling workers) BEFORE stop.
        m.stopped = true;
        m.pending = null;
        m.acting = null;
        m.invoke = null;
        m.cancel = null;
        m.clearPage();
    }
    fn send(m: *Model, name: Str, args: anytype) ?u32 {
        if (m.stopped) return null;
        const invoke = m.invoke orelse return null;
        const bytes = std.json.Stringify.valueAlloc(alloc, args, .{}) catch return null;
        defer alloc.free(bytes);
        m.seq +%= 1;
        return @intCast(invoke(m.owner, m.seq, name.ptr, @intCast(name.len), bytes.ptr, @intCast(bytes.len), complete));
    }
    fn request(m: *Model, name: Str, args: anytype) void {
        if (m.stopped) return;
        m.phase = .failed;
        switch (m.send(name, args) orelse return) {
            c.LITHE_NATIVE_OK => {
                m.pending = m.seq;
                m.phase = .loading;
            },
            c.LITHE_NATIVE_BUSY => m.phase = .busy,
            else => {},
        }
    }
    pub fn load(m: *Model, input: Str, kind: Kind, page: u32, number: u64) void {
        if (m.stopped) return;
        m.invalidate();
        const text = std.mem.trim(u8, input, " \t\r\n");
        if (!validRepo(text)) {
            m.clearPage();
            m.phase = .invalid;
            return;
        }
        // Input may point into the previous response or repo_buf itself.
        std.mem.copyForwards(u8, &m.repo_buf, text);
        m.repo_len = text.len;
        m.clearPage();
        m.kind = kind;
        m.page = page;
        m.parent = if (kind == .checks or kind == .files) number else 0;
        m.request("github.list", .{ .repo = m.repo(), .kind = @tagName(kind), .page = page, .number = m.parent });
    }
    pub fn open(m: *Model, index: usize) void {
        const list = m.list orelse return;
        if (index >= list.value.items.len) return;
        m.invalidate();
        m.clearDetail();
        m.selected = index;
        const it = list.value.items[index];
        m.request("github.detail", .{ .repo = m.detailRepo(), .kind = @tagName(m.detailKind()), .number = it.number, .pr = m.parent });
    }
    pub fn back(m: *Model) void {
        if (m.selected == null) return;
        m.invalidate();
        m.clearDetail();
        m.selected = null;
        m.phase = .ready;
        if (m.notice != .working) m.notice = .none;
    }
    // Writes target the selected PR or issue; `create` targets the current repository.
    pub fn act(m: *Model, action: Action, body: Str, method: MergeMethod, form: *const Form) void {
        if (m.acting != null) return;
        const number = if (m.item()) |it| it.number else 0;
        const target = if (action == .create) m.resolved() else m.detailRepo();
        if (action != .create and number == 0) return;
        m.action = action;
        m.message_len = 0;
        m.notice_number = number;
        const status = switch (action) {
            .comment => m.send("github.act", .{ .repo = target, .action = "comment", .number = number, .body = body }),
            .approve, .request_changes => m.send("github.act", .{ .repo = target, .action = "review", .number = number, .event = if (action == .approve) "APPROVE" else "REQUEST_CHANGES", .body = body }),
            .merge => m.send("github.act", .{ .repo = target, .action = "merge", .number = number, .method = @tagName(method) }),
            .checkout => m.send("github.act", .{ .repo = target, .action = "checkout", .number = number }),
            .create => m.send("github.act", .{ .repo = target, .action = "create", .title = form.title(), .head = form.head(), .base = form.base(), .body = form.body(), .draft = form.draft }),
        } orelse {
            m.notice = .failed;
            return;
        };
        m.notice = switch (status) {
            c.LITHE_NATIVE_OK => .working,
            c.LITHE_NATIVE_BUSY => .busy,
            else => .failed,
        };
        if (status == c.LITHE_NATIVE_OK) m.acting = m.seq;
    }
    pub fn search(m: *Model, input: Str) void {
        const query = std.mem.trim(u8, input, " \t\r\n");
        m.filter_too_long = query.len > m.filter.len;
        m.filter_len = if (m.filter_too_long) 0 else query.len;
        @memcpy(m.filter[0..m.filter_len], query[0..m.filter_len]);
        m.project();
    }
    fn project(m: *Model) void {
        m.count = 0;
        m.list_key = if (m.list_key == std.math.maxInt(u32)) 100 else m.list_key + 1;
        const list = m.list orelse return;
        if (m.filter_too_long) return;
        const query = m.filter[0..m.filter_len];
        for (list.value.items, 0..) |it, i| {
            if (query.len != 0) {
                var buf: [24]u8 = undefined;
                const number = std.fmt.bufPrint(&buf, "#{d}", .{it.number}) catch unreachable;
                if (!containsIgnoreCase(it.title, query) and !containsIgnoreCase(it.author, query) and !containsIgnoreCase(it.state, query) and !containsIgnoreCase(it.repo, query) and std.mem.indexOf(u8, number, query) == null) continue;
            }
            m.matches[m.count] = i;
            m.count += 1;
        }
    }
    fn receiveAct(m: *Model, status: u32, result: [*c]const u8, len: u32) void {
        m.acting = null;
        if (status != c.LITHE_NATIVE_OK) {
            m.notice = .failed;
            return;
        }
        m.notice = .failed;
        if (result == null or len == 0 or len > max_reply) return;
        const parsed = std.json.parseFromSlice(Outcome, alloc, result[0..len], .{ .allocate = .alloc_always }) catch return;
        defer parsed.deinit();
        const out = parsed.value;
        if (!out.ok) {
            const text = out.message[0..@min(out.message.len, max_message)];
            if (std.unicode.utf8ValidateSlice(text)) {
                @memcpy(m.message_buf[0..text.len], text);
                m.message_len = text.len;
            }
            m.notice = .rejected;
            return;
        }
        m.notice = .done;
        if (out.number != 0) m.notice_number = out.number;
        switch (m.action) {
            .comment, .approve, .request_changes, .merge => {
                if (m.action != .merge) m.sent = true;
                // Show the new comment, review or merged state.
                if (m.selected) |index| m.open(index);
            },
            .create => {
                m.created = true;
                m.load(m.resolved(), .pulls, 1, 0);
            },
            .checkout => {},
        }
    }
    fn receive(m: *Model, id: u64, status: u32, result: [*c]const u8, len: u32) void {
        if (m.stopped) return;
        if (m.acting == id) return m.receiveAct(status, result, len);
        if (m.pending != id) return;
        m.pending = null;
        m.phase = .failed;
        if (status != c.LITHE_NATIVE_OK) return;
        m.phase = .malformed;
        if (result == null or len == 0 or len > max_reply) return;
        const options = std.json.ParseOptions{ .allocate = .alloc_always };
        if (m.selected != null) {
            const detail = std.json.parseFromSlice(Detail, alloc, result[0..len], options) catch return;
            const d = detail.value;
            var ok = short(d) and d.branch.len <= 600 and d.comments.len <= max_comments;
            for (d.comments) |comment| ok = ok and comment.author.len <= 256 and comment.created.len <= 64;
            if (!ok) {
                detail.deinit();
                return;
            }
            m.detail = detail;
        } else {
            const list = std.json.parseFromSlice(Page, alloc, result[0..len], options) catch return;
            var ok = list.value.items.len <= max_rows and validRepo(list.value.repo);
            for (list.value.items) |it| ok = ok and short(it) and validRepo(it.repo);
            if (!ok) {
                list.deinit();
                return;
            }
            m.list = list;
            m.project();
        }
        m.phase = .ready;
    }
};

// Model is the first field of the enclosing instance; use a shared wrapper
// rather than assuming Zig's automatic field layout matches a C structure.
pub const Instance = struct {
    model: Model,
    call: c.VivaCall,
    generation: u64,
    zh: bool = false,
    clear_filter: bool = false,
    copy: enum { idle, copied, failed } = .idle,
    body_start: usize = 0,
    // Composer, merge dialog and new pull request form.
    clear_compose: bool = false,
    pressed: ?Action = null,
    merge_open: bool = false,
    merge_reset: bool = false,
    merge_method: MergeMethod = .merge,
    create_open: bool = false,
    create_reset: bool = false,
    form: Form = .{},
    pub fn from(raw: ?*anyopaque) *Instance {
        return @ptrCast(@alignCast(raw.?));
    }
};
fn complete(raw: ?*anyopaque, id: u64, status: u32, result: [*c]const u8, len: u32) callconv(.c) void {
    if (raw != null) Instance.from(raw).model.receive(id, status, result, len);
}
