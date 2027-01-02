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
const device = @import("device.zig");
const review = @import("review.zig");
const cache = @import("cache.zig");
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
    host_op: enum { none, start, waiting, poll, get_secret, api, save, remove, open_editor, open_page, open_url, open_file_ctx, open_file, notify, show_diff, avatar } = .none,
    host_arg: Str = "",
    flow: device.Flow = .{},
    secret: [2048]u8 = @splat(0),
    secret_len: usize = 0,
    account_change: bool = false,
    previous_login: ?Str = null,
    host_line: i64 = 1,
    query: gh.Query = undefined,
    // The state of the cache when this job began to read, and whether it changes what GitHub has.
    epoch: u64 = 0,
    writes: bool = false,
    child: ?Child = null,

    fn setSecret(j: *Job, value: Str) !void {
        if (!device.validSecret(value)) return error.Auth;
        @memcpy(j.secret[0..value.len], value);
        j.secret_len = value.len;
    }

    fn elapsed(j: *Job) u64 {
        return sys.millis() - j.started;
    }
    fn cleanup(j: *Job) void {
        if (j.child) |*c| c.stop();
        std.crypto.secureZero(u8, &j.secret);
        std.crypto.secureZero(u8, &j.flow.code);
        j.arena.deinit();
        j.active = false;
    }
};

// An object this backend wrote before. The view asks again behind one that is stale.
const Written = struct {
    body: Str,
    stale: bool = false,

    pub fn jsonStringify(w: Written, stream: *std.json.Stringify) !void {
        try stream.beginWriteRaw();
        try stream.writer.writeAll(if (w.stale) "{\"stale\":true," else "{");
        try stream.writer.writeAll(w.body[1..]);
        stream.endWriteRaw();
    }
};

// What the sidebar asked the pull request page of a project to show. The page
// collects it, because a page that is already open gets no new title.
const PageTarget = struct {
    context: [128]u8 = undefined,
    context_len: usize,
    repo: [140]u8 = undefined,
    repo_len: usize,
    pull: bool,
    number: i64,
    // What the list knew of it, which the page shows until it has read the rest.
    item: [8192]u8 = undefined,
    item_len: usize = 0,
};

const Session = struct {
    phase: enum { fresh, ready, stopped } = .fresh,
    zh: bool = false,
    jobs: [max_jobs]Job = @splat(.{ .arena = undefined, .started = 0, .id = undefined, .op = undefined, .function = undefined, .context = undefined }),
    sequence: i64 = 0,
    ticket: u64 = 0,
    challenge: device.Flow = .{},
    challenge_context: [128]u8 = undefined,
    challenge_generation: i64 = 0,
    challenge_context_len: usize = 0,
    checkout_key: [32]u8 = undefined,
    page_target: ?PageTarget = null,
    reviews: review.Pool = .{},
    cache: cache.Cache = .{},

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
        if (j.host_op == .open_page) s.page_target = null;
        // A write that was given up may have arrived.
        try s.written(j);
        if (j.host_id) |id| try rpc.send(.{ .jsonrpc = "2.0", .method = "$/cancelRequest", .params = .{ .id = id } });
        try rpc.failure(j.id, j.function, j.op, j.elapsed(), err, s.zh);
    }
    fn ask(s: *Session, j: *Job, method: Str, params: anytype) !void {
        s.sequence += 1;
        j.host_id = s.sequence;
        try rpc.send(.{ .jsonrpc = "2.0", .id = s.sequence, .method = method, .params = params });
    }
    // No workspace, credentials or view state in an invalidation. The host may
    // coalesce events or decline the method; never retry a completed mutation.
    // Use the same monotonic ID space as ask, but no pending job: its reply
    // cannot complete a different operation and is discarded by the RPC loop.
    fn invalidate(s: *Session, topic: Str) !void {
        s.sequence += 1;
        try rpc.send(.{ .jsonrpc = "2.0", .id = s.sequence, .method = "lithe/host/views/notify", .params = .{ .topic = topic } });
    }
    fn written(s: *Session, j: *Job) !void {
        if (j.writes) s.cache.forget(try j.query.itemKey(j.arena.allocator()));
    }
    // The sign-in is gone or GitHub refuses it. Nothing it read may show again.
    fn revoked(s: *Session, j: *Job) !void {
        s.cache.forget("");
        cache.forgetLogin() catch |err| try logCache(j, err);
    }
    // The cache only saves time: GitHub is asked when it cannot be read or written.
    fn logCache(j: *Job, err: anyerror) !void {
        try rpc.logFailure(j.function, j.op, j.elapsed(), err);
    }
    // Answers from memory what may be answered so, once the sign-in is known.
    fn remembered(s: *Session, j: *Job) !bool {
        const a = j.arena.allocator();
        const secret = j.secret[0..j.secret_len];
        s.cache.own(&s.checkout_key, secret);
        j.epoch = s.cache.epoch;
        if (j.query.mode == .account) {
            // The user asks for the truth by refreshing, which names the login that is shown.
            if (j.previous_login != null or j.account_change) return false;
            const login = cache.knownLogin(a, secret) catch |err| none: {
                try logCache(j, err);
                break :none "";
            };
            if (!gh.validLogin(login)) return false;
            try s.identity(j, login);
            return true;
        }
        if (!j.query.cached) return false;
        const hit = s.cache.find(try j.query.cacheKey(a), sys.millis()) orelse return false;
        // An old patch has no newer one to wait for: it is read again instead.
        if (hit.stale and j.query.kind == .patches) return false;
        try finish(j, Written{ .body = hit.body, .stale = hit.stale });
        return true;
    }
    // Ends a job, and keeps what it read unless something was written meanwhile.
    fn complete(s: *Session, j: *Job, result: anytype) !void {
        try s.written(j);
        const a = j.arena.allocator();
        const key = if (j.writes or j.epoch != s.cache.epoch) "" else try j.query.cacheKey(a);
        if (key.len == 0) return finish(j, result);
        const body = try std.json.Stringify.valueAlloc(a, result, .{});
        s.cache.put(key, body, sys.millis(), j.query.lasts(result));
        return finish(j, Written{ .body = body });
    }
    fn identity(s: *Session, j: *Job, login: Str) !void {
        // Initial loads and notification-triggered rechecks omit previousLogin.
        if (j.previous_login) |old| {
            if (!std.ascii.eqlIgnoreCase(old, login)) try s.invalidate("account");
        }
        return finish(j, .{ .login = login });
    }
    fn finish(j: *Job, result: anytype) !void {
        try rpc.send(.{ .jsonrpc = "2.0", .id = j.id, .result = result });
        j.cleanup();
    }
    fn oauth(s: *Session, j: *Job, path: Str, params: anytype) !void {
        const payload = try std.json.Stringify.valueAlloc(j.arena.allocator(), params, .{});
        defer std.crypto.secureZero(u8, payload);
        return s.ask(j, device.network, .{
            .context = j.context,
            .url = path,
            .method = "POST",
            .headers = .{ .Accept = "application/json", .@"Content-Type" = "application/json", .@"User-Agent" = "Lithe-GitHub" },
            .body = payload,
            .maximumResponseBytes = 8192,
        });
    }
    // A pending device login is the only deadline that wakes an idle session.
    fn deadline(s: *Session) !?i32 {
        const now = sys.millis();
        if (s.challenge.len != 0 and now >= s.challenge.expires) s.challenge = .{};
        var next: ?u64 = if (s.challenge.len == 0) null else s.challenge.expires;
        for (&s.jobs) |*j| {
            if (!j.active or (j.host_op != .waiting and j.host_op != .poll)) continue;
            if (now >= j.flow.expires) {
                try s.fail(j, error.Auth);
                continue;
            }
            if (j.host_op == .waiting and now >= j.flow.due) {
                j.host_op = .poll;
                try s.oauth(j, "https://github.com/login/oauth/access_token", .{ .client_id = device.client, .device_code = j.flow.code[0..j.flow.len], .grant_type = "urn:ietf:params:oauth:grant-type:device_code" });
            }
            const due = if (j.host_op == .waiting) @min(j.flow.expires, j.flow.due) else j.flow.expires;
            next = @min(next orelse due, due);
        }
        return if (next) |time| @intCast(time - now) else null;
    }
    fn avatarReply(j: *Job, reply: Value) !void {
        const data = text(get(reply, "body"));
        const found = rpc.sameID(get(reply, "status"), .{ .integer = 200 }) and eq(text(get(reply, "encoding")), "base64") and data.len <= 128 * 1024;
        return finish(j, .{ .ok = found, .data = if (found) data else "" });
    }
    fn networkReply(s: *Session, j: *Job, reply: Value) !void {
        const status = get(reply, "status");
        const body = get(reply, "body");
        if (status != .integer or status.integer < 100 or status.integer > 599 or body != .string or !eq(text(get(reply, "encoding")), "utf8")) return error.Response;
        if (body.string.len > 128 * 1024) return error.Limit;
        const a = j.arena.allocator();
        const failed = status.integer < 200 or status.integer >= 300;
        if (j.host_op == .start or j.host_op == .poll) {
            if (failed) return error.Auth;
            if (body.string.len > 8192) return error.Limit;
            var scratch = std.heap.ArenaAllocator.init(std.heap.page_allocator);
            defer scratch.deinit();
            const value = try rpc.parse(scratch.allocator(), body.string);
            if (j.host_op == .start) {
                s.challenge = try device.Flow.start(value, j.started, sys.millis());
                const context_id = text(get(j.context, "contextID"));
                @memcpy(s.challenge_context[0..context_id.len], context_id);
                s.challenge_context_len = context_id.len;
                s.challenge_generation = get(j.context, "generation").integer;
                return finish(j, .{ .userCode = s.challenge.user[0..s.challenge.user_len] });
            }
            if (try j.flow.answer(value, sys.millis())) |token| {
                try j.setSecret(token);
                return s.api(j);
            }
            j.host_op = .waiting;
            return;
        }
        if (status.integer == 401 and !j.account_change) {
            try s.revoked(j);
            if (j.query.mode == .account) return s.identity(j, "");
            try s.invalidate("account");
            return finish(j, .{ .signedOut = true });
        }
        if (std.mem.indexOf(u8, body.string, j.secret[0..j.secret_len]) != null) return error.Response;
        if (j.query.mode == .account) {
            if (failed) return error.Upstream;
            const login = text(get(try rpc.parse(a, body.string), "login"));
            if (!gh.validLogin(login)) return error.Response;
            if (j.flow.len != 0) {
                j.host_op = .save;
                return s.ask(j, device.credentials ++ "set", .{ .key = device.key, .secret = j.secret[0..j.secret_len] });
            }
            if (j.query.logout_user.len == 0) {
                cache.rememberLogin(a, j.secret[0..j.secret_len], login) catch |err| try logCache(j, err);
                return s.identity(j, login);
            }
            if (!std.ascii.eqlIgnoreCase(login, j.query.logout_user)) return error.Auth;
            j.host_op = .remove;
            return s.ask(j, device.credentials ++ "delete", .{ .key = device.key });
        }
        if (status.integer >= 300 and status.integer < 400) return error.Upstream;
        var next = false;
        const links = get(get(reply, "headers"), "Link");
        if (links == .array) for (links.array.items) |link| {
            if (std.mem.indexOf(u8, text(link), "rel=\"next\"") != null) next = true;
        };
        // Results in Query (including previous pages) must outlive this host frame.
        const ephemeral = j.query.kind == .files and j.query.mode == .list and j.query.commit.len != 0;
        try s.consume(j, if (ephemeral) body.string else try a.dupe(u8, body.string), failed, next);
    }
    fn hostReply(s: *Session, j: *Job, message: Value) !void {
        j.host_id = null;
        if (j.host_op != .none) {
            if (get(message, "error") != .null or !message.object.contains("result")) {
                if (j.host_op == .api and (j.query.stage == .review_info or j.query.stage == .statuses or j.query.stage == .extras)) return s.consume(j, "", true, false);
                const code = text(get(get(get(message, "error"), "data"), "code"));
                if (j.host_op == .api and eq(code, "plugin.host.limitExceeded")) {
                    if (j.query.tooLarge()) |result| return finish(j, result);
                    if (j.query.shrink()) return s.api(j);
                    return error.Limit;
                }
                return error.Upstream;
            }
            const reply = get(message, "result");
            switch (j.host_op) {
                .get_secret => {
                    if (reply == .null) {
                        try s.revoked(j);
                        if (j.query.mode == .account) return s.identity(j, "");
                        try s.invalidate("account");
                        return finish(j, .{ .signedOut = true });
                    }
                    try j.setSecret(text(get(reply, "secret")));
                    if (try s.remembered(j)) return;
                    return s.api(j);
                },
                .start, .poll, .api => return s.networkReply(j, reply),
                .avatar => return avatarReply(j, reply),
                .save, .remove => {
                    if (reply != .null) return error.Response;
                    try s.revoked(j);
                    try s.invalidate("account");
                },
                .open_page => try s.invalidate("page"),
                else => {},
            }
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
            if (act.action == .publish or act.action == .publishPreview) {
                try j.query.beginPublish(j.arena.allocator(), &s.checkout_key, j.context, path);
            } else if (act.action == .checkout or act.action == .checkoutPreview) {
                try j.query.beginCheckout(j.arena.allocator(), &s.checkout_key, j.context, path);
            } else j.query.stage = .detect_git;
        } else {
            j.query.stage = .detect_git;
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
            if (j.active and (j.child != null or j.host_op == .get_secret or j.host_op == .api)) running += 1;
        }
        while (running < max_children) {
            var oldest: ?*Job = null;
            for (&s.jobs) |*j| {
                if (!j.active or j.queued == null) continue;
                if (oldest == null or j.queued.? < oldest.?.queued.?) oldest = j;
            }
            const j = oldest orelse break;
            j.queued = null;
            s.launch(j) catch |e| {
                try s.fail(j, e);
                continue;
            };
            running += 1;
        }
    }
    fn api(s: *Session, j: *Job) !void {
        const a = j.arena.allocator();
        const request = try j.query.http(a);
        if (request.body.len > 128 * 1024) return error.Limit;
        const auth = try std.fmt.allocPrint(a, "Bearer {s}", .{j.secret[0..j.secret_len]});
        defer std.crypto.secureZero(u8, auth);
        j.host_op = .api;
        return s.ask(j, device.network, .{
            .context = j.context,
            .url = try std.fmt.allocPrint(a, "https://api.github.com/{s}", .{request.path}),
            .method = request.method,
            .headers = .{ .Authorization = auth, .Accept = "application/vnd.github+json", .@"Content-Type" = "application/json", .@"User-Agent" = "Lithe-GitHub" },
            .body = request.body,
            .maximumResponseBytes = 128 * 1024,
            .timeoutMilliseconds = 30000,
        });
    }
    fn launch(s: *Session, j: *Job) !void {
        const a = j.arena.allocator();
        if (try j.query.git(a)) |cmd| {
            j.child = try Child.start(a, cmd, j.cwd);
            return;
        }
        if (j.secret_len != 0) return s.api(j);
        j.host_op = .get_secret;
        return s.ask(j, device.credentials ++ "get", .{ .key = device.key });
    }
    fn consume(s: *Session, j: *Job, bytes: Str, failed: bool, next: bool) !void {
        if (try j.query.consume(j.arena.allocator(), bytes, failed, next)) |result| {
            if (j.query.act) |act| {
                // GitHub has it by now, so a record that cannot be written must not look like a failure to send.
                if (act.review_id.len != 0 and result == .act and result.act.ok) s.reviews.sent(act.review_id, act.event, act.body) catch |err|
                    try rpc.logFailure("github.review", j.op, j.elapsed(), err);
            }
            return s.complete(j, result);
        }
        j.host_op = .none;
        // Continue in the same slot; a queued job must not strand a partial result.
        try s.launch(j);
    }
    fn advance(s: *Session, j: *Job, readable: bool) !void {
        const out = try j.child.?.step(readable) orelse return;
        j.child = null;
        try s.consume(j, out.bytes, out.failed, false);
    }
    fn invoke(s: *Session, id: Value, p: Value, arena: *std.heap.ArenaAllocator) !void {
        const func = text(get(p, "functionID"));
        const op = text(get(p, "operationID"));
        const mode = std.meta.stringToEnum(gh.Mode, if (std.mem.startsWith(u8, func, "github.")) func[7..] else "") orelse return rpc.reject(id, -32602, error.Invalid, s.zh);
        if (!rpc.token(op)) return rpc.reject(id, -32602, error.Invalid, s.zh);
        if (mode == .repos) {
            const started = sys.millis();
            const result = gh.repos(arena.allocator(), get(p, "params")) catch |e| return rpc.failure(id, func, op, sys.millis() - started, e, s.zh);
            if (!eq(text(get(get(p, "params"), "action")), "get")) try s.invalidate("preferences");
            return rpc.send(.{ .jsonrpc = "2.0", .id = id, .result = result });
        }
        if (mode == .review) {
            const started = sys.millis();
            return s.reviews.handle(id, op, p, arena) catch |e| {
                if (e == error.Invalid) return rpc.failure(id, func, op, sys.millis() - started, e, s.zh);
                // A view gets no text with an error. What the user can act on is a result.
                try rpc.logFailure(func, op, sys.millis() - started, e);
                return rpc.send(.{ .jsonrpc = "2.0", .id = id, .result = .{ .ok = false, .message = rpc.describe(e, s.zh) } });
            };
        }
        const j = for (&s.jobs) |*slot| {
            if (!slot.active) break slot;
        } else return rpc.failure(id, func, op, 0, error.Busy, s.zh);
        // Transfer this frame's storage only for an accepted invocation.
        j.* = .{ .active = true, .arena = arena.*, .started = sys.millis(), .id = id, .op = op, .function = func, .context = get(p, "context") };
        arena.* = std.heap.ArenaAllocator.init(std.heap.page_allocator);
        const action = text(get(get(p, "params"), "action"));
        j.account_change = mode == .account and (eq(action, "login") or eq(action, "wait") or eq(action, "logout"));
        if (j.account_change or mode == .act) {
            for (&s.jobs) |*other| {
                if (other.active and other != j and (other.account_change or (j.account_change and eq(other.function, "github.act")))) return s.fail(j, error.Busy);
            }
        }
        const gen = get(j.context, "generation");
        if (!rpc.token(text(get(j.context, "contextID"))) or gen != .integer or gen.integer <= 0) return s.fail(j, error.Workspace);
        j.context = try rpc.parse(j.arena.allocator(), try std.json.Stringify.valueAlloc(j.arena.allocator(), .{ .contextID = text(get(j.context, "contextID")), .generation = gen.integer }, .{}));
        if (mode == .account and eq(action, "logout")) s.challenge = .{};
        if (mode == .account and eq(action, "login")) {
            s.challenge = .{};
            j.host_op = .start;
            return s.oauth(j, "https://github.com/login/device/code", .{ .client_id = device.client, .scope = "repo read:user" });
        }
        if (mode == .avatar) {
            const login = text(get(get(p, "params"), "login"));
            if (!gh.validLogin(login)) return s.fail(j, error.Invalid);
            j.host_op = .avatar;
            // Public, so it goes without the sign-in.
            return s.ask(j, device.network, .{
                .context = j.context,
                .url = try std.fmt.allocPrint(j.arena.allocator(), "https://avatars.githubusercontent.com/{s}?s=96", .{login}),
                .method = "GET",
                .headers = .{ .Accept = "image/png, image/jpeg", .@"User-Agent" = "Lithe-GitHub" },
                .body = "",
                .maximumResponseBytes = 64 * 1024,
            });
        }
        if (mode == .openEditor or mode == .page or mode == .openUrl or mode == .openFile or mode == .notify or mode == .showDiff) {
            const generation = get(j.context, "generation");
            const ctx_id = text(get(j.context, "contextID"));
            const params = get(p, "params");
            if (params != .object) return s.fail(j, error.Invalid);
            const ctx_ref = .{ .contextID = ctx_id, .generation = generation.integer };
            if (mode == .page) {
                const target = if (s.page_target) |*t| t else return finish(j, .{ .number = 0 });
                if (!eq(target.context[0..target.context_len], ctx_id)) return finish(j, .{ .number = 0 });
                defer s.page_target = null;
                return finish(j, .{ .item = Written{ .body = if (target.item_len == 0) "{}" else target.item[0..target.item_len] }, .repo = target.repo[0..target.repo_len], .kind = if (target.pull) @as(Str, "pulls") else "issues", .number = target.number });
            }
            const on_page = get(params, "onPage");
            if (mode == .openEditor and on_page == .bool and on_page.bool) {
                if (get(params, "number") != .null) {
                    const q = gh.Query.parse(j.arena.allocator(), params, .detail) catch return s.fail(j, error.Invalid);
                    if (q.repo.len == 0 or (q.kind != .issues and q.kind != .pulls)) return s.fail(j, error.Invalid);
                    var target = PageTarget{ .context_len = ctx_id.len, .repo_len = q.repo.len, .pull = q.kind == .pulls, .number = q.n };
                    @memcpy(target.context[0..ctx_id.len], ctx_id);
                    @memcpy(target.repo[0..q.repo.len], q.repo);
                    const item = get(params, "item");
                    if (item == .object) {
                        const bytes = try std.json.Stringify.valueAlloc(j.arena.allocator(), item, .{});
                        if (bytes.len <= target.item.len) {
                            @memcpy(target.item[0..bytes.len], bytes);
                            target.item_len = bytes.len;
                        }
                    }
                    s.page_target = target;
                }
                j.host_op = .open_page;
                return s.ask(j, "lithe/host/editor/openView", .{ .context = ctx_ref, .viewID = "dev.lithe.github.window", .title = if (s.zh) @as(Str, "拉取请求") else "Pull Requests" });
            }
            if (mode == .openEditor) {
                const q = gh.Query.parse(j.arena.allocator(), params, .detail) catch return s.fail(j, error.Invalid);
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
        j.query = gh.Query.parse(j.arena.allocator(), get(p, "params"), mode) catch |e| return s.fail(j, e);
        j.query.zh = s.zh;
        if (mode == .account and eq(action, "status")) {
            const previous = get(get(p, "params"), "previousLogin");
            if (previous == .string and previous.string.len <= 39) j.previous_login = previous.string;
        }
        if (mode == .account and eq(action, "wait")) {
            if (s.challenge.len == 0 or s.challenge_generation != gen.integer or
                !eq(text(get(j.context, "contextID")), s.challenge_context[0..s.challenge_context_len]) or
                !eq(text(get(get(p, "params"), "userCode")), s.challenge.user[0..s.challenge.user_len])) return s.fail(j, error.Auth);
            j.flow = s.challenge;
            s.challenge = .{};
            j.host_op = .waiting;
            return;
        }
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
            j.writes = act.action != .checkout and act.action != .checkoutPreview and act.action != .publishPreview;
            try s.written(j);
        }
        if (j.query.stage == .capabilities) {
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
                if (id == .integer and !try s.reviews.reply(id.integer, msg)) for (&s.jobs) |*j| {
                    if (!j.active or j.host_id != id.integer) continue;
                    s.hostReply(j, msg) catch |e| try s.fail(j, e);
                    break;
                };
            } else try rpc.reject(.null, -32600, error.Invalid, s.zh);
        } else if (id == .null) {
            if (eq(method, "exit")) return false;
            if (eq(method, "$/cancelRequest")) {
                if (s.find(get(p, "id"))) |j| try s.fail(j, error.Cancelled) else try s.reviews.cancel(get(p, "id"));
            }
            if (eq(method, "lithe/host/subscriptions/notify")) try s.reviews.notified(p);
        } else if (s.find(id) != null) {
            try rpc.reject(.null, -32600, error.Invalid, s.zh);
        } else if (eq(method, "initialize")) {
            if (s.phase == .fresh) s.zh = std.ascii.startsWithIgnoreCase(text(get(p, "locale")), "zh");
            s.reviews.zh = s.zh;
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
                        .{ .id = "github.page" },
                        .{ .id = "github.act" },
                        .{ .id = "github.repos" },
                        .{ .id = "github.account" },
                        .{ .id = "github.branch" },
                        .{ .id = "github.compare" },
                        .{ .id = "github.openUrl" },
                        .{ .id = "github.openFile" },
                        .{ .id = "github.notify" },
                        .{ .id = "github.showDiff" },
                        .{ .id = "github.review" },
                        .{ .id = "github.avatar" },
                        .{ .id = "github.options" },
                        .{ .id = "github.commits" },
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
            try s.reviews.shutdown();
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
    s.reviews.sequence = &s.sequence;
    var owner: [8]u8 = undefined;
    try sys.io.randomSecure(&owner);
    s.reviews.owner = std.fmt.bytesToHex(owner, .lower);
    defer s.reviews.deinit();
    defer for (&s.jobs) |*j| {
        if (j.active) j.cleanup();
    };
    const input = try std.heap.page_allocator.create(rpc.Input);
    defer std.heap.page_allocator.destroy(input);
    defer std.crypto.secureZero(u8, &input.buf);
    defer std.crypto.secureZero(u8, &s.challenge.code);
    input.* = .{};
    try sys.platform.init();
    while (true) {
        const timeout = try s.deadline();
        try s.dispatch();
        try s.reviews.dispatch();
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
        try sys.platform.waitReadable(files.len, files[0 .. count + 1], ready[0 .. count + 1], timeout);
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
            s.advance(j, readable) catch |e| try s.fail(j, e);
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
