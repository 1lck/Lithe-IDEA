const std = @import("std");
const gh = @import("github.zig");
const rpc = @import("wire.zig");
const Child = @import("child.zig").Child;
const Str = []const u8;
const Value = std.json.Value;
const get = rpc.get;
const text = rpc.text;
const eq = rpc.eq;
const sys = @import("sys.zig");
const context_method = "lithe/host/workspace/getContext";
const capabilities_method = "lithe/host/getCapabilities";
const browser_open_method = "lithe/host/browser/openExternal";
const editor_open_method = "lithe/host/editor/open";
const editor_diff_method = "lithe/host/editor/showDiff";
const window_info_method = "lithe/host/window/showInformation";
const window_warn_method = "lithe/host/window/showWarning";
const window_err_method = "lithe/host/window/showError";

fn validSingleLine(s: Str, limit: usize) bool {
    if (s.len > limit or !std.unicode.utf8ValidateSlice(s)) return false;
    for (s) |ch| if (ch == 0 or ch == '\n' or ch == '\r') return false;
    return true;
}

fn validRelPath(path: Str) bool {
    if (path.len == 0 or path.len > 1024 or path[0] == '/') return false;
    if (path.len >= 2 and path[1] == ':') return false;
    if (!std.unicode.utf8ValidateSlice(path)) return false;
    for (path) |ch| if (ch == 0 or ch == '\\') return false;
    var it = std.mem.splitScalar(u8, path, '/');
    while (it.next()) |seg| {
        if (eq(seg, ".") or eq(seg, "..")) return false;
    }
    return true;
}

const max_jobs = 64;
const max_children = 4;

const Job = struct {
    active: bool = false,
    queued: ?u64 = null,
    cwd: ?Str = null,
    arena: std.heap.ArenaAllocator,
    started: u64,
    id: Value,
    op: Str,
    function: Str,
    context: Value,
    host_id: ?i64 = null,
    host_op: enum { none, open_editor, open_url, open_file_ctx, open_file, notify, show_diff } = .none,
    host_arg: Str = "",
    host_line: i64 = 1,
    query: gh.Query = undefined,
    child: ?Child = null,

    fn elapsed(j: *Job) u64 {
        return sys.millis() - j.started;
    }
    fn cleanup(j: *Job) void {
        if (j.child) |*c| c.stop();
        j.arena.deinit();
        j.active = false;
    }
};

const Session = struct {
    phase: enum { fresh, ready, stopped } = .fresh,
    zh: bool = false,
    jobs: [max_jobs]Job = @splat(.{ .arena = undefined, .started = 0, .id = undefined, .op = undefined, .function = undefined, .context = undefined }),
    sequence: i64 = 0,
    ticket: u64 = 0,
    checkout_key: [32]u8 = undefined,

    fn find(s: *Session, id: Value) ?*Job {
        for (&s.jobs) |*j| {
            if (j.active and rpc.sameID(j.id, id)) return j;
        }
        return null;
    }
    fn fail(s: *Session, j: *Job, err: anyerror) !void {
        defer j.cleanup();
        if (j.child) |*c| c.stop();
        j.child = null;
        if (j.host_id) |id| try rpc.send(.{ .jsonrpc = "2.0", .method = "$/cancelRequest", .params = .{ .id = id } });
        try rpc.failure(j.id, j.function, j.op, j.elapsed(), err, s.zh);
    }
    fn ask(s: *Session, j: *Job, method: Str, params: anytype) !void {
        s.sequence += 1;
        j.host_id = s.sequence;
        try rpc.send(.{ .jsonrpc = "2.0", .id = s.sequence, .method = method, .params = params });
    }
    fn hostReply(s: *Session, j: *Job, message: Value) !void {
        j.host_id = null;
        if (j.host_op != .none) {
            if (get(message, "error") != .null) return error.Upstream;
            if (j.host_op == .open_file_ctx) {
                const result = get(message, "result");
                const folders = get(result, "folders");
                if (folders != .array or folders.array.items.len == 0) return error.Workspace;
                const folder = folders.array.items[0];
                var root_id = text(get(folder, "rootID"));
                if (root_id.len == 0) root_id = text(get(folder, "id"));
                if (root_id.len == 0) return error.Workspace;
                j.host_op = .open_file;
                const line = if (j.host_line > 0) j.host_line else 1;
                return s.ask(j, editor_open_method, .{
                    .context = .{
                        .contextID = text(get(j.context, "contextID")),
                        .generation = get(j.context, "generation").integer,
                    },
                    .resource = .{ .rootID = root_id, .path = j.host_arg },
                    .range = .{
                        .start = .{ .line = line, .column = 1 },
                        .end = .{ .line = line, .column = 1 },
                    },
                });
            }
            try rpc.send(.{ .jsonrpc = "2.0", .id = j.id, .result = .{ .ok = true } });
            j.cleanup();
            return;
        }
        if (get(message, "error") != .null) return error.Workspace;
        const result = get(message, "result");
        if (j.query.stage == .capabilities) {
            const methods = get(get(get(result, "services"), "workspace"), "methods");
            if (methods == .array) for (methods.array.items) |name| {
                if (eq(text(name), context_method)) {
                    j.query.stage = .context;
                    return s.ask(j, context_method, .{ .context = .{
                        .contextID = text(get(j.context, "contextID")),
                        .generation = get(j.context, "generation").integer,
                    } });
                }
            };
            return error.Workspace;
        }
        if (!eq(text(get(result, "contextID")), text(get(j.context, "contextID"))) or
            !rpc.sameID(get(result, "generation"), get(j.context, "generation")) or
            !eq(text(get(get(result, "authority"), "kind")), "local")) return error.Workspace;
        const folders = get(result, "folders");
        if (folders != .array or folders.array.items.len != 1) return error.Workspace;
        const path = text(get(folders.array.items[0], "path"));
        if (path.len > 4096 or !sys.absolute(path)) return error.Workspace;
        if (j.query.mode == .branch) {
            j.query.stage = .branch_head;
        } else if (j.query.act) |act| {
            if (act.action == .publish) {
                j.query.stage = .publish_remote;
            } else if (act.action == .checkout or act.action == .checkoutPreview) {
                try j.query.beginCheckout(j.arena.allocator(), &s.checkout_key, j.context, path);
            } else j.query.stage = .detect;
        } else {
            j.query.stage = .detect;
        }
        // The host reply frame is discarded before a queued job may start.
        s.enqueue(j, try j.arena.allocator().dupe(u8, path));
    }
    fn enqueue(s: *Session, j: *Job, cwd: ?Str) void {
        s.ticket += 1;
        j.queued = s.ticket;
        j.cwd = cwd;
    }
    fn dispatch(s: *Session) !void {
        var running: usize = 0;
        for (&s.jobs) |*j| {
            if (j.active and j.child != null) running += 1;
        }
        while (running < max_children) {
            var oldest: ?*Job = null;
            for (&s.jobs) |*j| {
                if (!j.active or j.queued == null) continue;
                if (oldest == null or j.queued.? < oldest.?.queued.?) oldest = j;
            }
            const j = oldest orelse break;
            j.queued = null;
            launch(j, j.cwd) catch |e| {
                try s.fail(j, e);
                continue;
            };
            running += 1;
        }
    }
    fn launch(j: *Job, cwd: ?Str) !void {
        const a = j.arena.allocator();
        j.child = try Child.start(a, try j.query.command(a), cwd);
    }
    fn advance(j: *Job, readable: bool) !void {
        const out = try j.child.?.step(readable) orelse return;
        j.child = null;
        const a = j.arena.allocator();
        if (try j.query.consume(a, out.bytes, out.failed)) |result| {
            try rpc.send(.{ .jsonrpc = "2.0", .id = j.id, .result = result });
            j.cleanup();
        } else {
            launch(j, j.cwd) catch |e| {
                if (e == error.Missing) {
                    if (try j.query.consume(a, "", true)) |result| {
                        try rpc.send(.{ .jsonrpc = "2.0", .id = j.id, .result = result });
                        j.cleanup();
                        return;
                    }
                }
                return e;
            };
        }
    }
    fn invoke(s: *Session, id: Value, p: Value, arena: *std.heap.ArenaAllocator) !void {
        const func = text(get(p, "functionID"));
        const op = text(get(p, "operationID"));
        const mode = std.meta.stringToEnum(gh.Mode, if (std.mem.startsWith(u8, func, "github.")) func[7..] else "") orelse return rpc.reject(id, -32602, error.Invalid, s.zh);
        if (!rpc.token(op)) return rpc.reject(id, -32602, error.Invalid, s.zh);
        if (mode == .repos) {
            const started = sys.millis();
            const result = gh.repos(arena.allocator(), get(p, "params")) catch |e| return rpc.failure(id, func, op, sys.millis() - started, e, s.zh);
            return rpc.send(.{ .jsonrpc = "2.0", .id = id, .result = result });
        }
        const j = for (&s.jobs) |*slot| {
            if (!slot.active) break slot;
        } else return rpc.failure(id, func, op, 0, error.Busy, s.zh);
        // Transfer this frame's storage only for an accepted invocation.
        j.* = .{ .active = true, .arena = arena.*, .started = sys.millis(), .id = id, .op = op, .function = func, .context = get(p, "context") };
        arena.* = std.heap.ArenaAllocator.init(std.heap.page_allocator);
        if (mode == .openEditor or mode == .openUrl or mode == .openFile or mode == .notify or mode == .showDiff) {
            const generation = get(j.context, "generation");
            const ctx_id = text(get(j.context, "contextID"));
            if (!rpc.token(ctx_id) or generation != .integer or generation.integer <= 0) return s.fail(j, error.Workspace);
            const params = get(p, "params");
            if (params != .object) return s.fail(j, error.Invalid);
            const ctx_ref = .{ .contextID = ctx_id, .generation = generation.integer };
            if (mode == .openEditor) {
                const q = gh.Query.parse(params, .detail) catch return s.fail(j, error.Invalid);
                if (q.repo.len == 0 or (q.kind != .issues and q.kind != .pulls)) return s.fail(j, error.Invalid);
                var repo: [140]u8 = undefined;
                var buf: [192]u8 = undefined;
                const title = std.fmt.bufPrint(&buf, "{s} #{d} · {s}", .{
                    if (q.kind == .issues) "Issue" else "PR", q.n, std.ascii.lowerString(&repo, q.repo),
                }) catch return s.fail(j, error.Invalid);
                j.host_op = .open_editor;
                return s.ask(j, "lithe/host/editor/openView", .{ .context = ctx_ref, .viewID = "dev.lithe.github.window", .title = title });
            }
            if (mode == .openUrl) {
                const url = text(get(params, "url"));
                if (url.len == 0 or url.len > 4096 or (!std.mem.startsWith(u8, url, "https://") and !std.mem.startsWith(u8, url, "http://"))) return s.fail(j, error.Invalid);
                j.host_op = .open_url;
                return s.ask(j, browser_open_method, .{ .context = ctx_ref, .url = url });
            } else if (mode == .openFile) {
                const path = text(get(params, "path"));
                if (!validRelPath(path)) return s.fail(j, error.Invalid);
                const line_v = get(params, "line");
                const line: i64 = if (line_v == .integer and line_v.integer > 0) line_v.integer else 1;
                j.host_op = .open_file_ctx;
                j.host_arg = path;
                j.host_line = line;
                return s.ask(j, context_method, .{ .context = ctx_ref });
            } else if (mode == .showDiff) {
                const title = text(get(params, "title"));
                const patch = text(get(params, "patch"));
                const orig_title = text(get(params, "originalTitle"));
                const mod_title = text(get(params, "modifiedTitle"));
                if (title.len == 0 or !validSingleLine(title, 256)) return s.fail(j, error.Invalid);
                if (patch.len == 0 or patch.len > 200 * 1024 or !std.unicode.utf8ValidateSlice(patch)) return s.fail(j, error.Invalid);
                if (!validSingleLine(orig_title, 256) or !validSingleLine(mod_title, 256)) return s.fail(j, error.Invalid);
                const sides = gh.splitPatch(j.arena.allocator(), patch) catch |e| return s.fail(j, e);
                j.host_op = .show_diff;
                return s.ask(j, editor_diff_method, .{
                    .context = ctx_ref,
                    .title = title,
                    .original = sides.original,
                    .modified = sides.modified,
                    .originalTitle = if (orig_title.len != 0) orig_title else "Base",
                    .modifiedTitle = if (mod_title.len != 0) mod_title else "Head",
                });
            } else {
                const msg = text(get(params, "text"));
                if (msg.len == 0 or msg.len > 2000 or !std.unicode.utf8ValidateSlice(msg)) return s.fail(j, error.Invalid);
                const level = text(get(params, "level"));
                const method: Str = if (eq(level, "warning")) window_warn_method else if (eq(level, "error")) window_err_method else window_info_method;
                j.host_op = .notify;
                return s.ask(j, method, .{ .context = ctx_ref, .text = msg });
            }
        }
        j.query = gh.Query.parse(get(p, "params"), mode) catch |e| return s.fail(j, e);
        j.query.zh = s.zh;
        // Reserve writes through the entire preflight, including host round trips.
        if (j.query.act) |act| {
            for (&s.jobs) |*other| {
                if (!other.active or other == j or !eq(other.function, "github.act")) continue;
                const pending = other.query.act orelse continue;
                if (act.action == .merge and pending.action == .merge and j.query.n == other.query.n and
                    std.ascii.eqlIgnoreCase(j.query.repo, other.query.repo)) return s.fail(j, error.Busy);
                if ((act.action == .checkout or act.action == .publish) and
                    (pending.action == .checkout or pending.action == .publish)) return s.fail(j, error.Busy);
            }
        }
        if (j.query.stage == .capabilities) {
            const generation = get(j.context, "generation");
            if (!rpc.token(text(get(j.context, "contextID"))) or generation != .integer or generation.integer <= 0) {
                if (j.query.mode == .list and j.query.kind == .inbox and j.query.repo.len == 0) {
                    j.query.graphql = false;
                    j.query.stage = .fetch;
                    s.enqueue(j, null);
                    return;
                }
                return s.fail(j, error.Workspace);
            }
            // An empty tuple serializes as [], but Core requires an object.
            return s.ask(j, capabilities_method, struct {}{});
        }
        s.enqueue(j, null);
    }
    fn frame(s: *Session, bytes: Str) !bool {
        var arena = std.heap.ArenaAllocator.init(std.heap.page_allocator);
        defer arena.deinit();
        const msg = rpc.parse(arena.allocator(), bytes) catch {
            try rpc.reject(.null, -32700, error.Invalid, s.zh);
            return true;
        };
        const id = get(msg, "id");
        const method = text(get(msg, "method"));
        const p = get(msg, "params");
        if (!eq(text(get(msg, "jsonrpc")), "2.0") or (id != .null and id != .integer and (id != .string or id.string.len > 128))) {
            try rpc.reject(.null, -32600, error.Invalid, s.zh);
        } else if (method.len == 0) {
            if (msg.object.contains("result") or msg.object.contains("error")) {
                if (id == .integer) for (&s.jobs) |*j| {
                    if (!j.active or j.host_id != id.integer) continue;
                    s.hostReply(j, msg) catch |e| {
                        if (j.query.mode == .list and j.query.kind == .inbox and j.query.repo.len == 0) {
                            j.query.graphql = false;
                            j.query.stage = .fetch;
                            s.enqueue(j, null);
                        } else try s.fail(j, e);
                    };
                    break;
                };
            } else try rpc.reject(.null, -32600, error.Invalid, s.zh);
        } else if (id == .null) {
            if (eq(method, "exit")) return false;
            if (eq(method, "$/cancelRequest")) {
                if (s.find(get(p, "id"))) |j| try s.fail(j, error.Cancelled);
            }
        } else if (s.find(id) != null) {
            try rpc.reject(.null, -32600, error.Invalid, s.zh);
        } else if (eq(method, "initialize")) {
            if (s.phase == .fresh) s.zh = std.ascii.startsWithIgnoreCase(text(get(p, "locale")), "zh");
            const exp = get(get(p, "capabilities"), "experimental");
            if (s.phase != .fresh or !rpc.offered(exp, "litheFunctions") or !rpc.offered(exp, "litheLogging")) {
                try rpc.reject(id, -32600, error.Invalid, s.zh);
            } else {
                try rpc.send(.{ .jsonrpc = "2.0", .id = id, .result = .{ .capabilities = .{ .experimental = .{
                    .litheLogging = .{ .version = 0 },
                    .litheFunctions = .{ .version = 0, .functions = .{
                        .{ .id = "github.list" },
                        .{ .id = "github.detail" },
                        .{ .id = "github.openEditor" },
                        .{ .id = "github.act" },
                        .{ .id = "github.repos" },
                        .{ .id = "github.branch" },
                        .{ .id = "github.openUrl" },
                        .{ .id = "github.openFile" },
                        .{ .id = "github.notify" },
                        .{ .id = "github.showDiff" },
                    } },
                } } } });
                s.phase = .ready;
            }
        } else if (s.phase != .ready) {
            try rpc.reject(id, -32002, error.Invalid, s.zh);
        } else if (eq(method, "shutdown")) {
            for (&s.jobs) |*j| {
                if (j.active) try s.fail(j, error.Cancelled);
            }
            s.phase = .stopped;
            try rpc.send(.{ .jsonrpc = "2.0", .id = id, .result = null });
        } else if (eq(method, "lithe/function/invoke")) {
            try s.invoke(id, p, &arena);
        } else try rpc.reject(id, -32601, error.Invalid, s.zh);
        return true;
    }
};

fn run() !void {
    var s = Session{};
    try sys.io.randomSecure(&s.checkout_key);
    defer for (&s.jobs) |*j| {
        if (j.active) j.cleanup();
    };
    var input = rpc.Input{};
    try sys.platform.init();
    while (true) {
        try s.dispatch();
        var files: [1 + max_children]?std.Io.File = undefined;
        var ready: [1 + max_children]bool = undefined;
        var owners: [max_children]*Job = undefined;
        files[0] = .stdin();
        var count: usize = 0;
        for (&s.jobs) |*j| {
            if (!j.active) continue;
            if (j.child) |*c| {
                owners[count] = j;
                count += 1;
                files[count] = c.process.stdout;
            }
        }
        try sys.platform.waitReadable(files.len, files[0 .. count + 1], ready[0 .. count + 1]);
        if (ready[0]) {
            if (!try input.read()) return;
            while (try input.next()) |bytes| {
                if (!try s.frame(bytes)) return;
                input.discard();
            }
        }
        // Frames may reuse a cancelled slot, but only dispatch starts new jobs.
        for (owners[0..count], ready[1 .. count + 1]) |j, readable| {
            if (!j.active or j.child == null) continue;
            Session.advance(j, readable) catch |e| try s.fail(j, e);
        }
    }
}

pub fn main(init: std.process.Init.Minimal) u8 {
    var runtime = std.Io.Threaded.init(std.heap.page_allocator, .{});
    defer runtime.deinit();
    sys.io = runtime.io();
    sys.environ = init.environ;
    run() catch return 1;
    return 0;
}
