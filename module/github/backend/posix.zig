const std = @import("std");
const sys = @import("sys.zig");
const c = std.c;
const linux = @import("builtin").os.tag == .linux;
const Str = []const u8;
const File = std.Io.File;
const Allocator = std.mem.Allocator;

pub fn init() !void {
    if (linux) {
        // Mark inherited host descriptors once; all pipes we create later use
        // O_CLOEXEC. Older kernels without close_range use procfs instead.
        const os = std.os.linux;
        if (os.errno(os.close_range(3, -1, .{ .CLOEXEC = true, .UNSHARE = false })) != .SUCCESS) {
            const dir = try std.Io.Dir.openDirAbsolute(sys.io, "/proc/self/fd", .{ .iterate = true });
            defer dir.close(sys.io);
            var entries = dir.iterate();
            while (try entries.next(sys.io)) |entry| {
                const fd = try std.fmt.parseInt(c.fd_t, entry.name, 10);
                if (fd > 2 and c.fcntl(fd, c.F.SETFD, @as(c_int, c.FD_CLOEXEC)) < 0) return error.System;
            }
        }
    }
    const flags = c.fcntl(1, c.F.GETFL);
    if (flags < 0 or c.fcntl(1, c.F.SETFL, flags | @as(c_int, @bitCast(c.O{ .NONBLOCK = true }))) < 0)
        return error.Transport;
}

pub fn writeFrame(header: Str, body: Str) !void {
    const started = sys.millis();
    const stdout = File.stdout();
    for ([_]Str{ header, body }) |bytes| {
        var rest = bytes;
        while (rest.len > 0) {
            if (sys.millis() - started >= sys.write_timeout_ms) return error.Transport;
            const n = stdout.writeStreaming(sys.io, "", &.{rest}, 1) catch |err| switch (err) {
                error.WouldBlock => {
                    var fds = [_]c.pollfd{.{ .fd = stdout.handle, .events = c.POLL.OUT, .revents = 0 }};
                    _ = try std.posix.poll(&fds, 25);
                    continue;
                },
                else => return err,
            };
            if (n == 0) return error.Transport;
            rest = rest[n..];
        }
    }
}

pub fn waitReadable(comptime capacity: usize, files: []const ?File, ready: []bool, timeout: ?i32) !void {
    var fds: [capacity]c.pollfd = undefined;
    for (files, fds[0..files.len]) |file, *fd| {
        fd.* = .{ .fd = if (file) |f| f.handle else -1, .events = c.POLL.IN, .revents = 0 };
    }
    // Check for a dead leader even if a helper still holds its stdout open.
    _ = try std.posix.poll(fds[0..files.len], if (files.len == 1) timeout orelse -1 else @min(timeout orelse 10, 10));
    for (fds[0..files.len], ready) |fd, *r| r.* = fd.revents != 0;
}

const Args = [*:null]const ?[*:0]const u8;

fn check(rc: c_int) !void {
    if (rc != 0) return error.Spawn;
}

fn spawnDarwin(argv: Args, env: Args, cwd: [*:0]const u8, out: c.fd_t) !c.pid_t {
    var attr: c.posix_spawnattr_t = undefined;
    try check(c.posix_spawnattr_init(&attr));
    defer _ = c.posix_spawnattr_destroy(&attr);
    try check(c.posix_spawnattr_setflags(&attr, .{ .SETPGROUP = true, .CLOEXEC_DEFAULT = true }));
    var actions: c.posix_spawn_file_actions_t = undefined;
    try check(c.posix_spawn_file_actions_init(&actions));
    defer _ = c.posix_spawn_file_actions_destroy(&actions);
    try check(c.posix_spawn_file_actions_addopen(&actions, 0, "/dev/null", 0, 0));
    try check(c.posix_spawn_file_actions_adddup2(&actions, out, 1));
    try check(c.posix_spawn_file_actions_addopen(&actions, 2, "/dev/null", 1, 0));
    try check(c.posix_spawn_file_actions_addchdir_np(&actions, cwd));
    var pid: c.pid_t = undefined;
    try check(c.posix_spawn(&pid, argv[0].?, &actions, &attr, argv, env));
    return pid;
}

// Avoid glibc's version-dependent spawn chdir extension. Everything is
// allocated before fork. The parent retains ownership even on exec failure.
fn spawnLinux(argv: Args, env: Args, cwd: [*:0]const u8, out: c.fd_t) !c.pid_t {
    const nul = c.open("/dev/null", .{ .ACCMODE = .RDWR, .CLOEXEC = true }, @as(c.mode_t, 0));
    if (nul < 0) return error.Spawn;
    defer _ = c.close(nul);
    const pid = c.fork();
    if (pid < 0) return error.Spawn;
    if (pid == 0) {
        if (c.setpgid(0, 0) != 0 or c.chdir(cwd) != 0 or c.dup2(nul, 0) < 0 or
            c.dup2(out, 1) < 0 or c.dup2(nul, 2) < 0) c._exit(127);
        _ = c.execve(argv[0].?, argv, env);
        c._exit(127);
    }
    // Close the race with cancellation before the child reaches setpgid.
    // EACCES after exec is benign: the child already established its group.
    _ = c.setpgid(pid, pid);
    return pid;
}

extern "c" fn waitid(kind: c_int, id: c.pid_t, info: *c.siginfo_t, options: c_int) c_int;

pub const Process = struct {
    pid: c.pid_t,
    stdout: ?File,
    code: ?u32 = null,

    pub fn spawn(a: Allocator, args: []const Str, env: *const std.process.Environ.Map, cwd: ?Str) !Process {
        const argv = try a.allocSentinel(?[*:0]const u8, args.len, null);
        for (args, argv) |arg, *z| z.* = (try a.dupeSentinel(u8, arg, 0)).ptr;
        const block = try env.createPosixBlock(a, .{});
        const dir = try a.dupeSentinel(u8, cwd orelse "/", 0);
        var pipe: [2]c.fd_t = undefined;
        try check(if (linux) c.pipe2(&pipe, .{ .CLOEXEC = true }) else c.pipe(&pipe));
        defer _ = c.close(pipe[1]);
        errdefer _ = c.close(pipe[0]);
        const start = if (linux) spawnLinux else spawnDarwin;
        const pid = try start(argv.ptr, block.slice.ptr, dir.ptr, pipe[1]);
        return .{ .pid = pid, .stdout = .{ .handle = pipe[0], .flags = .{ .nonblocking = false } } };
    }

    // WNOWAIT pins the group ID until we have killed any remaining helpers.
    // Reap only after that, then let the event loop drain buffered output.
    pub fn poll(self: *Process) !?u32 {
        if (self.pid == 0) return self.code;
        const p_pid = 1;
        const exited_nowait = if (linux) c.W.EXITED | c.W.NOWAIT else 0x04 | 0x20;
        var info = std.mem.zeroes(c.siginfo_t);
        while (waitid(p_pid, self.pid, &info, c.W.NOHANG | exited_nowait) < 0) {
            if (c.errno(-1) != .INTR) return error.System;
        }
        const exited_pid = if (linux) info.fields.common.first.piduid.pid else info.pid;
        if (exited_pid == 0) return null;
        try self.reap();
        return self.code;
    }

    fn reap(self: *Process) !void {
        const pid = self.pid;
        if (c.kill(-pid, .KILL) < 0) _ = c.kill(pid, .KILL);
        var status: c_int = 0;
        self.pid = 0;
        while (c.waitpid(pid, &status, 0) < 0) {
            if (c.errno(-1) != .INTR) return error.System;
        }
        const s: u32 = @bitCast(status);
        if (!c.W.IFEXITED(s)) return error.Upstream;
        self.code = c.W.EXITSTATUS(s);
    }

    pub fn stop(self: *Process) void {
        if (self.stdout) |f| f.close(sys.io);
        self.stdout = null;
        // log-exempt: 用户取消：terminating the group by signal has no normal exit code.
        if (self.pid != 0) self.reap() catch {};
    }
};
