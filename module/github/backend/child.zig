const std = @import("std");
const c = std.c;
const sys = @import("sys.zig");
const Str = []const u8;
const Allocator = std.mem.Allocator;
const max_bytes = 2 * 1024 * 1024;

pub const Program = enum { gh, git };
pub const Command = struct {
    program: Program = .gh,
    args: []const Str,
};

// Use an absolute executable, never a relative PATH entry or a shell fallback.
fn executable(a: Allocator, program: Program) ![:0]const u8 {
    var dirs = std.mem.tokenizeScalar(u8, sys.getenv("PATH") orelse return error.Missing, ':');
    const name = @tagName(program);
    while (dirs.next()) |dir| {
        if (dir[0] != '/') continue;
        const path = try std.fmt.allocPrintSentinel(a, "{s}/{s}", .{ dir, name }, 0);
        if (sys.executable(path)) return path;
    }
    return error.Missing;
}

fn environment(a: Allocator) ![:null]?[*:0]u8 {
    const fixed = [_]Str{
        "PATH=/usr/bin:/bin:/usr/sbin:/sbin",
        "GH_HOST=github.com",
        "GH_PROMPT_DISABLED=1",
        "GH_NO_UPDATE_NOTIFIER=1",
        "GH_NO_EXTENSION_UPDATE_NOTIFIER=1",
        "GH_PAGER=",
        "GIT_TERMINAL_PROMPT=0",
        "NO_COLOR=1",
    };
    const inherited = [_][:0]const u8{ "HOME", "GH_CONFIG_DIR", "XDG_CONFIG_HOME", "SSH_AUTH_SOCK" };
    const env = try a.allocSentinel(?[*:0]u8, fixed.len + inherited.len, null);
    var n: usize = 0;
    // gh and git own their sessions. Don't enumerate the parent's environment.
    for (inherited) |key| {
        const value = sys.getenv(key) orelse continue;
        if (!std.fs.path.isAbsolute(value)) continue;
        env[n] = try std.fmt.allocPrintSentinel(a, "{s}={s}", .{ key, value }, 0);
        n += 1;
    }
    for (fixed) |entry| {
        env[n] = try a.dupeSentinel(u8, entry, 0);
        n += 1;
    }
    env[n] = null;
    return env[0..n :null];
}

fn check(rc: c_int) !void {
    if (rc != 0) return error.Spawn;
}

pub const Child = struct {
    program: Program,
    pid: sys.pid_t,
    fd: sys.fd_t,
    buf: []u8,
    used: usize = 0,

    pub fn start(a: Allocator, cmd: Command, cwd: ?Str) !Child {
        const path = try executable(a, cmd.program);
        const argv = try a.allocSentinel(?[*:0]const u8, cmd.args.len + 1, null);
        argv[0] = path.ptr;
        for (cmd.args, 1..) |arg, i| argv[i] = (try a.dupeSentinel(u8, arg, 0)).ptr;
        const env = try environment(a);
        const buf = try a.alloc(u8, max_bytes + 1);
        const pipe = try sys.pipe();
        defer sys.close(pipe[1]);
        errdefer sys.close(pipe[0]);
        try sys.nonblocking(pipe[0]);
        var attr: c.posix_spawnattr_t = undefined;
        try check(c.posix_spawnattr_init(&attr));
        defer _ = c.posix_spawnattr_destroy(&attr);
        // Default pgroup 0 means the new child leads its own group.
        try check(c.posix_spawnattr_setflags(&attr, .{ .SETPGROUP = true, .CLOEXEC_DEFAULT = true }));
        var actions: c.posix_spawn_file_actions_t = undefined;
        try check(c.posix_spawn_file_actions_init(&actions));
        defer _ = c.posix_spawn_file_actions_destroy(&actions);
        try check(c.posix_spawn_file_actions_addopen(&actions, 0, "/dev/null", 0, 0));
        try check(c.posix_spawn_file_actions_adddup2(&actions, pipe[1], 1));
        try check(c.posix_spawn_file_actions_addopen(&actions, 2, "/dev/null", 1, 0));
        try check(c.posix_spawn_file_actions_addchdir_np(&actions, (try a.dupeSentinel(u8, cwd orelse "/", 0)).ptr));
        var pid: sys.pid_t = undefined;
        try check(c.posix_spawn(&pid, path.ptr, &actions, &attr, argv.ptr, env.ptr));
        return .{ .program = cmd.program, .pid = pid, .fd = pipe[0], .buf = buf };
    }

    pub const Output = struct { bytes: Str, failed: bool };
    // Never wait for a running process just because it closed stdout.
    // Exit 1 keeps its output: `gh api --include` still prints the HTTP error.
    pub fn step(self: *Child, readable: bool) !?Output {
        if (readable and self.fd >= 0) {
            const n = sys.read(self.fd, self.buf[self.used..]) catch |e| switch (e) {
                error.WouldBlock => return null,
                else => return e,
            };
            self.used += n;
            if (self.used > max_bytes) return error.Limit;
            if (n != 0) return null;
            sys.close(self.fd);
            self.fd = -1;
        }
        if (self.fd >= 0) return null;
        const res = sys.waitpid(self.pid, true);
        if (res.pid == 0) return null;
        self.pid = 0;
        if (!res.exited) return error.Upstream;
        if (self.program == .git) {
            return .{ .bytes = self.buf[0..self.used], .failed = res.code != 0 };
        }
        return switch (res.code) {
            0 => .{ .bytes = self.buf[0..self.used], .failed = false },
            1 => .{ .bytes = self.buf[0..self.used], .failed = true },
            4 => error.Auth,
            else => error.Upstream,
        };
    }

    pub fn stop(self: *Child) void {
        if (self.fd >= 0) sys.close(self.fd);
        if (self.pid > 0) {
            sys.kill(-self.pid, .KILL) catch {
                sys.kill(self.pid, .KILL) catch {};
            };
            _ = sys.waitpid(self.pid, false);
        }
    }
};
