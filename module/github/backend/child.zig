const std = @import("std");
const c = std.c;
const posix = std.posix;
const Str = []const u8;
const Allocator = std.mem.Allocator;
const max_bytes = 2 * 1024 * 1024;

// Use an absolute executable, never a relative PATH entry or a shell fallback.
fn executable(a: Allocator) ![:0]const u8 {
    var dirs = std.mem.tokenizeScalar(u8, posix.getenvZ("PATH") orelse return error.Missing, ':');
    while (dirs.next()) |dir| {
        if (dir[0] != '/') continue;
        const path = try std.fmt.allocPrintSentinel(a, "{s}/gh", .{dir}, 0);
        posix.accessZ(path, posix.X_OK) catch continue;
        return path;
    }
    return error.Missing;
}

fn environment(a: Allocator) ![:null]?[*:0]u8 {
    var env = std.process.EnvMap.init(a);
    // gh alone owns its session. Don't enumerate the parent's environment.
    for ([_][:0]const u8{ "HOME", "GH_CONFIG_DIR", "XDG_CONFIG_HOME" }) |key| {
        if (posix.getenvZ(key)) |value| {
            if (std.fs.path.isAbsolute(value)) try env.put(key, value);
        }
    }
    try env.put("PATH", "/usr/bin:/bin:/usr/sbin:/sbin");
    try env.put("GH_HOST", "github.com");
    try env.put("GH_PROMPT_DISABLED", "1");
    try env.put("GH_NO_UPDATE_NOTIFIER", "1");
    try env.put("GH_NO_EXTENSION_UPDATE_NOTIFIER", "1");
    try env.put("GH_PAGER", "");
    try env.put("GIT_TERMINAL_PROMPT", "0");
    try env.put("NO_COLOR", "1");
    return std.process.createEnvironFromMap(a, &env, .{});
}

fn check(rc: c_int) !void {
    if (rc != 0) return error.Spawn;
}

pub const Child = struct {
    pid: posix.pid_t,
    fd: posix.fd_t,
    buf: []u8,
    used: usize = 0,

    pub fn start(a: Allocator, args: []const Str, cwd: ?Str) !Child {
        const path = try executable(a);
        const argv = try a.allocSentinel(?[*:0]const u8, args.len + 1, null);
        argv[0] = path.ptr;
        for (args, 1..) |arg, i| argv[i] = (try a.dupeZ(u8, arg)).ptr;
        const env = try environment(a);
        const buf = try a.alloc(u8, max_bytes + 1);
        const pipe = try posix.pipe();
        defer posix.close(pipe[1]);
        errdefer posix.close(pipe[0]);
        try @import("wire.zig").nonblocking(pipe[0]);
        var attr: c.posix_spawnattr_t = undefined;
        try check(c.posix_spawnattr_init(&attr));
        defer _ = c.posix_spawnattr_destroy(&attr);
        // Default pgroup 0 means the new child leads its own group.
        try check(c.posix_spawnattr_setflags(&attr, c.POSIX_SPAWN.SETPGROUP | c.POSIX_SPAWN.CLOEXEC_DEFAULT));
        var actions: c.posix_spawn_file_actions_t = undefined;
        try check(c.posix_spawn_file_actions_init(&actions));
        defer _ = c.posix_spawn_file_actions_destroy(&actions);
        try check(c.posix_spawn_file_actions_addopen(&actions, 0, "/dev/null", 0, 0));
        try check(c.posix_spawn_file_actions_adddup2(&actions, pipe[1], 1));
        try check(c.posix_spawn_file_actions_addopen(&actions, 2, "/dev/null", 1, 0));
        try check(c.posix_spawn_file_actions_addchdir_np(&actions, (try a.dupeZ(u8, cwd orelse "/")).ptr));
        var pid: posix.pid_t = undefined;
        try check(c.posix_spawn(&pid, path.ptr, &actions, &attr, argv.ptr, env.ptr));
        return .{ .pid = pid, .fd = pipe[0], .buf = buf };
    }

    // Never wait for a running process just because it closed stdout.
    pub fn step(self: *Child, readable: bool) !?Str {
        if (readable and self.fd >= 0) {
            const n = posix.read(self.fd, self.buf[self.used..]) catch |e| switch (e) {
                error.WouldBlock => return null,
                else => return e,
            };
            self.used += n;
            if (self.used > max_bytes) return error.Limit;
            if (n != 0) return null;
            posix.close(self.fd);
            self.fd = -1;
        }
        if (self.fd >= 0) return null;
        const res = posix.waitpid(self.pid, posix.W.NOHANG);
        if (res.pid == 0) return null;
        self.pid = 0;
        if (!posix.W.IFEXITED(res.status)) return error.Upstream;
        return switch (posix.W.EXITSTATUS(res.status)) {
            0 => self.buf[0..self.used],
            4 => error.Auth,
            else => error.Upstream,
        };
    }

    pub fn stop(self: *Child) void {
        if (self.fd >= 0) posix.close(self.fd);
        if (self.pid > 0) {
            posix.kill(-self.pid, posix.SIG.KILL) catch {
                posix.kill(self.pid, posix.SIG.KILL) catch {};
            };
            _ = posix.waitpid(self.pid, 0);
        }
    }
};
