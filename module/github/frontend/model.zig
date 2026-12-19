const std = @import("std");
// Generated from viva.h and lithe_native.h by `zig translate-c` in the build script.
pub const c = @import("c");
pub const Str = []const u8;
pub const Kind = enum { pulls, issues, notifications, checks };
pub const Item = struct { number: u64, title: Str, state: Str, url: Str, author: Str };
pub const Page = struct { repo: Str, items: []const Item, hasNext: bool };
pub const Detail = struct { title: Str, body: Str, state: Str, url: Str, author: Str };
pub const Phase = enum { idle, loading, ready, cancelled, failed, invalid, busy, malformed };
pub const alloc = std.heap.c_allocator;
const max_repo = 140;
const max_rows = 100;
const max_reply = 1024 * 1024;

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
    checks_for: u64 = 0,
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

    pub fn repo(m: *const Model) Str {
        return m.repo_buf[0..m.repo_len];
    }
    pub fn resolved(m: *const Model) Str {
        if (m.list) |l| if (l.value.repo.len != 0) return l.value.repo;
        return m.repo();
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
        // Keep the destination for Refresh, including a selected detail or PR checks.
        m.phase = .cancelled;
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
        m.invoke = null;
        m.cancel = null;
        m.clearPage();
    }
    fn request(m: *Model, name: Str, args: anytype) void {
        if (m.stopped) return;
        m.phase = .failed;
        const invoke = m.invoke orelse return;
        const bytes = std.json.Stringify.valueAlloc(alloc, args, .{}) catch return;
        defer alloc.free(bytes);
        m.seq +%= 1;
        const status = invoke(m.owner, m.seq, name.ptr, @intCast(name.len), bytes.ptr, @intCast(bytes.len), complete);
        switch (status) {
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
        m.checks_for = if (kind == .checks) number else 0;
        m.request("github.list", .{ .repo = m.repo(), .kind = @tagName(kind), .page = page, .number = m.checks_for });
    }
    pub fn open(m: *Model, index: usize) void {
        const list = m.list orelse return;
        if (index >= list.value.items.len) return;
        m.invalidate();
        m.clearDetail();
        m.selected = index;
        m.request("github.detail", .{ .repo = m.resolved(), .kind = @tagName(m.kind), .number = list.value.items[index].number });
    }
    pub fn back(m: *Model) void {
        if (m.selected == null) return;
        m.invalidate();
        m.clearDetail();
        m.selected = null;
        m.phase = .ready;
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
        for (list.value.items, 0..) |item, i| {
            if (query.len != 0) {
                var buf: [24]u8 = undefined;
                const number = std.fmt.bufPrint(&buf, "#{d}", .{item.number}) catch unreachable;
                if (!containsIgnoreCase(item.title, query) and !containsIgnoreCase(item.author, query) and !containsIgnoreCase(item.state, query) and std.mem.indexOf(u8, number, query) == null) continue;
            }
            m.matches[m.count] = i;
            m.count += 1;
        }
    }
    fn receive(m: *Model, id: u64, status: u32, result: [*c]const u8, len: u32) void {
        if (m.stopped or m.pending != id) return;
        m.pending = null;
        m.phase = .failed;
        if (status != c.LITHE_NATIVE_OK) return;
        m.phase = .malformed;
        if (result == null or len == 0 or len > max_reply) return;
        const options = std.json.ParseOptions{ .allocate = .alloc_always };
        if (m.selected != null) {
            const detail = std.json.parseFromSlice(Detail, alloc, result[0..len], options) catch return;
            if (detail.value.title.len > 4096 or detail.value.author.len > 256 or detail.value.state.len > 256 or detail.value.url.len > 4096) {
                detail.deinit();
                return;
            }
            m.detail = detail;
        } else {
            const list = std.json.parseFromSlice(Page, alloc, result[0..len], options) catch return;
            if (list.value.items.len > max_rows or !validRepo(list.value.repo)) {
                list.deinit();
                return;
            }
            for (list.value.items) |item| {
                if (item.title.len > 4096 or item.author.len > 256 or item.state.len > 256 or item.url.len > 4096) {
                    list.deinit();
                    return;
                }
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
    pub fn from(raw: ?*anyopaque) *Instance {
        return @ptrCast(@alignCast(raw.?));
    }
};
fn complete(raw: ?*anyopaque, id: u64, status: u32, result: [*c]const u8, len: u32) callconv(.c) void {
    if (raw != null) Instance.from(raw).model.receive(id, status, result, len);
}
