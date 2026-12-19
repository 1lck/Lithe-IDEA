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
        if (path.len == 0 or path[0] != '/' or path.len > 4096 or std.mem.indexOfScalar(u8, path, 0) != null) return error.Workspace;
        j.query.stage = .detect;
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
        } else try launch(j, j.cwd);
    }
    fn invoke(s: *Session, id: Value, p: Value, arena: *std.heap.ArenaAllocator) !void {
        const func = text(get(p, "functionID"));
        const op = text(get(p, "operationID"));
        const mode = std.meta.stringToEnum(gh.Mode, if (std.mem.startsWith(u8, func, "github.")) func[7..] else "") orelse return rpc.reject(id, -32602, error.Invalid, s.zh);
        if (!rpc.token(op)) return rpc.reject(id, -32602, error.Invalid, s.zh);
        if (mode == .repos) {
            const result = gh.repos(arena.allocator(), get(p, "params")) catch |e| return rpc.reject(id, if (e == error.Invalid) -32602 else -32000, e, s.zh);
            return rpc.send(.{ .jsonrpc = "2.0", .id = id, .result = result });
        }
        const j = for (&s.jobs) |*slot| {
            if (!slot.active) break slot;
        } else return rpc.failure(id, func, op, 0, error.Busy, s.zh);
        // Transfer this frame's storage only for an accepted invocation.
        j.* = .{ .active = true, .arena = arena.*, .started = sys.millis(), .id = id, .op = op, .function = func, .context = get(p, "context") };
        arena.* = std.heap.ArenaAllocator.init(std.heap.page_allocator);
        j.query = gh.Query.parse(get(p, "params"), mode) catch |e| return s.fail(j, e);
        if (j.query.stage == .capabilities) {
            const generation = get(j.context, "generation");
            if (!rpc.token(text(get(j.context, "contextID"))) or generation != .integer or generation.integer <= 0) return s.fail(j, error.Workspace);
            return s.ask(j, capabilities_method, .{});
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
                    s.hostReply(j, msg) catch |e| try s.fail(j, e);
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
                    .litheFunctions = .{ .version = 0, .functions = .{ .{ .id = "github.list" }, .{ .id = "github.detail" }, .{ .id = "github.act" }, .{ .id = "github.repos" } } },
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
    defer for (&s.jobs) |*j| {
        if (j.active) j.cleanup();
    };
    var input = rpc.Input{};
    try rpc.nonblocking(1);
    while (true) {
        try s.dispatch();
        var fds: [1 + max_children]sys.pollfd = undefined;
        var owners: [max_children]*Job = undefined;
        fds[0] = .{ .fd = 0, .events = sys.POLL.IN, .revents = 0 };
        var count: usize = 0;
        // No business deadline. After stdout EOF periodically recheck waitpid.
        var wait: i32 = -1;
        for (&s.jobs) |*j| {
            if (!j.active) continue;
            if (j.child) |*c| {
                owners[count] = j;
                count += 1;
                fds[count] = .{ .fd = c.fd, .events = sys.POLL.IN, .revents = 0 };
                if (c.fd < 0) wait = 10;
            }
        }
        _ = try sys.poll(fds[0 .. count + 1], wait);
        if (fds[0].revents != 0) {
            if (!try input.read()) return;
            while (try input.next()) |bytes| {
                if (!try s.frame(bytes)) return;
                input.discard();
            }
        }
        // Frames may reuse a cancelled slot, but only dispatch starts new jobs.
        for (owners[0..count], fds[1 .. count + 1]) |j, fd| {
            if (!j.active or j.child == null) continue;
            Session.advance(j, fd.revents != 0) catch |e| try s.fail(j, e);
        }
    }
}

pub fn main() void {
    run() catch sys.exit(1);
}
