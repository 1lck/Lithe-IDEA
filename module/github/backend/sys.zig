// Thin libc wrappers. The backend only needs a few POSIX calls; going through
// libc keeps it independent of std.posix, which changes between Zig releases.
const std = @import("std");
const c = std.c;

pub const fd_t = c.fd_t;
pub const pid_t = c.pid_t;
pub const pollfd = c.pollfd;
pub const POLL = c.POLL;

fn fail(rc: anytype) !void {
    if (rc != -1) return;
    return switch (c.errno(rc)) {
        .AGAIN => error.WouldBlock,
        .INTR => error.Interrupted,
        else => error.System,
    };
}

pub fn read(fd: fd_t, buf: []u8) !usize {
    while (true) {
        const n = c.read(fd, buf.ptr, buf.len);
        fail(n) catch |e| if (e == error.Interrupted) continue else return e;
        return @intCast(n);
    }
}
pub fn write(fd: fd_t, buf: []const u8) !usize {
    while (true) {
        const n = c.write(fd, buf.ptr, buf.len);
        fail(n) catch |e| if (e == error.Interrupted) continue else return e;
        return @intCast(n);
    }
}
pub fn poll(fds: []pollfd, timeout: i32) !usize {
    while (true) {
        const n = c.poll(fds.ptr, @intCast(fds.len), timeout);
        fail(n) catch |e| if (e == error.Interrupted) continue else return e;
        return @intCast(n);
    }
}
pub fn nonblocking(fd: fd_t) !void {
    const flags = c.fcntl(fd, c.F.GETFL);
    try fail(flags);
    try fail(c.fcntl(fd, c.F.SETFL, flags | @as(c_int, @bitCast(c.O{ .NONBLOCK = true }))));
}
pub fn pipe() ![2]fd_t {
    var fds: [2]fd_t = undefined;
    try fail(c.pipe(&fds));
    return fds;
}
pub fn close(fd: fd_t) void {
    _ = c.close(fd);
}
pub fn getenv(name: [*:0]const u8) ?[]const u8 {
    const value = c.getenv(name) orelse return null;
    return std.mem.span(value);
}
pub fn executable(path: [*:0]const u8) bool {
    return c.access(path, c.X_OK) == 0;
}
pub fn kill(pid: pid_t, sig: c.SIG) !void {
    try fail(c.kill(pid, sig));
}
pub const Wait = struct { pid: pid_t, exited: bool, code: u8 };
pub fn waitpid(pid: pid_t, nohang: bool) Wait {
    var status: c_int = 0;
    while (true) {
        const rc = c.waitpid(pid, &status, if (nohang) c.W.NOHANG else 0);
        if (rc == -1 and c.errno(rc) == .INTR) continue;
        const s: u32 = @bitCast(status);
        return .{ .pid = if (rc == -1) pid else rc, .exited = rc > 0 and c.W.IFEXITED(s), .code = c.W.EXITSTATUS(s) };
    }
}
// Monotonic milliseconds, for durations in logs only.
pub fn millis() u64 {
    var ts: c.timespec = undefined;
    if (c.clock_gettime(c.CLOCK.MONOTONIC, &ts) != 0) return 0;
    return @as(u64, @intCast(ts.sec)) * 1000 + @as(u64, @intCast(ts.nsec)) / std.time.ns_per_ms;
}
pub fn exit(code: u8) noreturn {
    c.exit(code);
}
