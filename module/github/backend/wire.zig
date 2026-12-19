const std = @import("std");
const posix = std.posix;
const Value = std.json.Value;
const Str = []const u8;

pub fn eq(x: Str, y: Str) bool {
    return std.mem.eql(u8, x, y);
}
pub fn get(v: Value, key: Str) Value {
    return if (v == .object) v.object.get(key) orelse .null else .null;
}
pub fn text(v: Value) Str {
    return if (v == .string) v.string else "";
}
pub fn token(s: Str) bool {
    if (s.len == 0 or s.len > 128) return false;
    for (s) |c| if (!std.ascii.isAlphanumeric(c) and std.mem.indexOfScalar(u8, "._:/-$", c) == null) return false;
    return true;
}
pub fn sameID(a: Value, b: Value) bool {
    return switch (a) {
        .integer => b == .integer and a.integer == b.integer,
        .string => b == .string and eq(a.string, b.string),
        else => false,
    };
}
pub fn offered(exp: Value, name: Str) bool {
    const versions = get(get(exp, name), "versions");
    if (versions == .array) for (versions.array.items) |v| {
        if (v == .integer and v.integer == 0) return true;
    };
    return false;
}

// Bound both nesting and the cost of expanding JSON into dynamic Values.
pub fn parse(a: std.mem.Allocator, bytes: Str) !Value {
    var depth: usize = 0;
    var fields: usize = 0;
    var quoted = false;
    var escaped = false;
    for (bytes) |c| {
        if (escaped) {
            escaped = false;
        } else if (c == '"') {
            quoted = !quoted;
        } else if (quoted) {
            escaped = c == '\\';
        } else switch (c) {
            '{', '[' => {
                depth += 1;
                if (depth > 48) return error.Limit;
            },
            '}', ']' => depth -|= 1,
            ',', ':' => {
                fields += 1;
                if (fields > 60000) return error.Limit;
            },
            else => {},
        }
    }
    return std.json.parseFromSliceLeaky(Value, a, bytes, .{});
}

pub const Input = struct {
    const max_header = 8192;
    const max_body = 256 * 1024;
    buf: [max_header + max_body]u8 = undefined,
    used: usize = 0,
    start: usize = 0,
    end: usize = 0,

    pub fn read(in: *Input) !bool {
        const n = try posix.read(0, in.buf[in.used..]);
        if (n == 0 and in.used != 0) return error.Incomplete;
        in.used += n;
        return n != 0;
    }
    pub fn next(in: *Input) !?Str {
        if (in.start == 0) {
            var length: ?usize = null;
            var i: usize = 0;
            while (true) {
                const lf = std.mem.indexOfScalarPos(u8, in.buf[0..@min(in.used, max_header)], i, '\n') orelse {
                    if (in.used >= max_header) return error.Header;
                    return null;
                };
                const line = std.mem.trimEnd(u8, in.buf[i..lf], "\r");
                i = lf + 1;
                if (line.len == 0) break;
                const colon = std.mem.indexOfScalar(u8, line, ':') orelse return error.Header;
                if (std.ascii.eqlIgnoreCase(line[0..colon], "Content-Length")) {
                    if (length != null) return error.Header;
                    const digits = std.mem.trim(u8, line[colon + 1 ..], " \t");
                    for (digits) |d| if (!std.ascii.isDigit(d)) return error.Header;
                    length = try std.fmt.parseInt(usize, digits, 10);
                }
            }
            const n = length orelse return error.Header;
            if (n > max_body) return error.Limit;
            in.start = i;
            in.end = i + n;
        }
        if (in.used < in.end) return null;
        return in.buf[in.start..in.end];
    }
    pub fn discard(in: *Input) void {
        std.mem.copyForwards(u8, &in.buf, in.buf[in.end..in.used]);
        in.used -= in.end;
        in.start = 0;
    }
};

pub fn nonblocking(fd: posix.fd_t) !void {
    const flags = try posix.fcntl(fd, posix.F.GETFL, 0);
    _ = try posix.fcntl(fd, posix.F.SETFL, flags | @as(usize, 1) << @bitOffsetOf(posix.O, "NONBLOCK"));
}
fn write(timer: *std.time.Timer, bytes: Str) !void {
    var rest = bytes;
    while (rest.len > 0) {
        if (timer.read() >= 500 * std.time.ns_per_ms) return error.Transport;
        const n = posix.write(1, rest) catch |err| switch (err) {
            error.WouldBlock => {
                var fds = [_]posix.pollfd{.{ .fd = 1, .events = posix.POLL.OUT, .revents = 0 }};
                _ = try posix.poll(&fds, 25);
                continue;
            },
            else => return error.Transport,
        };
        if (n == 0) return error.Transport;
        rest = rest[n..];
    }
}
pub fn send(msg: anytype) !void {
    const a = std.heap.page_allocator;
    const bytes = try std.json.Stringify.valueAlloc(a, msg, .{});
    defer a.free(bytes);
    if (bytes.len > 1024 * 1024) return error.Limit;
    var buf: [64]u8 = undefined;
    var timer = try std.time.Timer.start();
    try write(&timer, try std.fmt.bufPrint(&buf, "Content-Length: {d}\r\n\r\n", .{bytes.len}));
    try write(&timer, bytes);
}

const Description = struct { code: Str, en: Str, zh: Str };
fn describe(err: anyerror) Description {
    return switch (err) {
        error.Invalid => .{ .code = "github.invalid", .en = "Invalid GitHub request.", .zh = "GitHub 请求参数无效。" },
        error.Workspace => .{ .code = "github.workspace", .en = "Cannot identify the repository. Enter owner/name.", .zh = "无法识别当前仓库，请输入 owner/name。" },
        error.Missing => .{ .code = "github.missing", .en = "Install GitHub CLI (gh) and make it available on PATH.", .zh = "请安装 GitHub CLI (gh) 并将其加入 PATH。" },
        error.Auth => .{ .code = "github.auth", .en = "Check your GitHub CLI sign-in and permissions.", .zh = "请检查 GitHub CLI 的登录状态和权限。" },
        error.Cancelled => .{ .code = "github.cancelled", .en = "Cancelled.", .zh = "已取消。" },
        error.Busy => .{ .code = "github.busy", .en = "A GitHub request is running. Try again shortly.", .zh = "GitHub 请求正在进行，请稍后再试。" },
        error.Limit => .{ .code = "github.limit", .en = "GitHub response exceeds the size limit.", .zh = "GitHub 响应超过大小限制。" },
        error.Response => .{ .code = "github.response", .en = "Unexpected GitHub response.", .zh = "GitHub 响应格式异常。" },
        else => .{ .code = "github.unavailable", .en = "GitHub request failed. Check gh, access and connectivity.", .zh = "GitHub 请求失败，请检查 gh、访问权限和网络。" },
    };
}
pub fn reject(id: Value, code: i32, err: anyerror, zh: bool) !void {
    const d = describe(err);
    try send(.{ .jsonrpc = "2.0", .id = id, .@"error" = .{ .code = code, .message = if (zh) d.zh else d.en, .data = .{ .code = d.code } } });
}
pub fn failure(id: Value, function: Str, op: Str, ms: u64, err: anyerror, zh: bool) !void {
    if (err == error.Cancelled) return reject(id, -32800, err, zh);
    try send(.{ .jsonrpc = "2.0", .method = "lithe/log", .params = .{
        .kind = "operationFailed",
        .operation = function,
        .operationId = op,
        .durationMs = ms,
        .code = describe(err).code,
    } });
    try reject(id, if (err == error.Invalid) -32602 else -32000, err, zh);
}
