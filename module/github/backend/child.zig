const std = @import("std");
const sys = @import("sys.zig");
const Str = []const u8;
const Allocator = std.mem.Allocator;
const max_bytes = 2 * 1024 * 1024;

pub const Command = struct { args: []const Str };

// Use an absolute executable, never a relative PATH entry or a shell fallback.
fn executable(a: Allocator) !Str {
    const path = try sys.getenv(a, "PATH") orelse return error.Missing;
    var dirs = std.mem.tokenizeScalar(u8, path, std.fs.path.delimiter);
    const name: Str = if (sys.windows) "git.exe" else "git";
    while (dirs.next()) |entry| {
        const dir = if (sys.windows and entry.len >= 2 and entry[0] == '"' and entry[entry.len - 1] == '"') entry[1 .. entry.len - 1] else entry;
        if (!sys.absolute(dir)) continue;
        const candidate = try std.fs.path.join(a, &.{ dir, name });
        const stat = std.Io.Dir.cwd().statFile(sys.io, candidate, .{}) catch continue;
        if (stat.kind != .file) continue;
        if (!sys.windows) std.Io.Dir.accessAbsolute(sys.io, candidate, .{ .execute = true }) catch continue;
        return candidate;
    }
    return error.Missing;
}

fn environment(a: Allocator, path: Str) !std.process.Environ.Map {
    var env = std.process.Environ.Map.init(a);
    const inherited = .{ "HOME", "XDG_CONFIG_HOME", "SSH_AUTH_SOCK" };
    const extra = if (sys.windows)
        .{ "USERPROFILE", "APPDATA", "LOCALAPPDATA", "SystemRoot", "TEMP", "TMP", "ComSpec" }
    else if (@import("builtin").os.tag == .linux)
        .{"XDG_RUNTIME_DIR"}
    else
        .{};
    inline for (inherited ++ extra) |key| {
        if (try sys.getenv(a, key)) |value| {
            if (sys.absolute(value)) try env.put(key, value);
        }
    }
    if (sys.windows) {
        const tool_dir = std.fs.path.dirname(path) orelse return error.Missing;
        var search: std.ArrayList(u8) = .empty;
        try search.appendSlice(a, tool_dir);
        if (env.get("SystemRoot")) |root| {
            try env.put("WINDIR", root);
            try search.print(a, ";{s}\\System32;{s}", .{ root, root });
        }
        try env.put("PATH", search.items);
        try env.put("PATHEXT", ".EXE");
        try env.put("NoDefaultCurrentDirectoryInExePath", "1");
    } else {
        try env.put("PATH", "/usr/bin:/bin:/usr/sbin:/sbin");
    }
    try env.put("GIT_TERMINAL_PROMPT", "0");
    try env.put("NO_COLOR", "1");
    return env;
}

pub const Child = struct {
    process: sys.platform.Process,
    buf: []u8,
    used: usize = 0,

    pub fn start(a: Allocator, cmd: Command, cwd: ?Str) !Child {
        var scratch = std.heap.ArenaAllocator.init(std.heap.page_allocator);
        defer scratch.deinit();
        const tmp = scratch.allocator();
        const argv = try tmp.alloc(Str, cmd.args.len + 1);
        argv[0] = try executable(tmp);
        @memcpy(argv[1..], cmd.args);
        const env = try environment(tmp, argv[0]);
        const buf = try a.alloc(u8, max_bytes + 1);
        const process = if (sys.windows)
            try sys.platform.Process.spawn(argv, &env, cwd)
        else
            try sys.platform.Process.spawn(tmp, argv, &env, cwd);
        return .{ .process = process, .buf = buf };
    }

    pub const Output = struct { bytes: Str, failed: bool };
    pub fn step(self: *Child, readable: bool) !?Output {
        const status = try self.process.poll();
        if (self.process.stdout) |out| {
            if (!readable) return null;
            const n = try sys.read(out, self.buf[self.used..]);
            self.used += n;
            if (self.used > max_bytes) return error.Limit;
            if (n != 0) return null;
            out.close(sys.io);
            self.process.stdout = null;
        }
        const code = status orelse return null;
        const bytes = self.buf[0..self.used];
        return .{ .bytes = bytes, .failed = code != 0 };
    }

    pub fn stop(self: *Child) void {
        self.process.stop();
    }
};
