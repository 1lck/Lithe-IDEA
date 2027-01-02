const std = @import("std");
const os = @import("builtin").os.tag;
const Str = []const u8;
const Io = std.Io;
pub const windows = os == .windows;
pub const platform = if (windows) @import("windows.zig") else @import("posix.zig");

// One runtime per stdio session. Only the session thread dispatches requests.
pub var io: Io = undefined;
pub var environ: std.process.Environ = undefined;

pub fn getenv(a: std.mem.Allocator, comptime key: Str) !?Str {
    if (!windows) return environ.getPosix(key);
    const value = environ.getWindows(std.unicode.utf8ToUtf16LeStringLiteral(key)) orelse return null;
    return try std.unicode.wtf16LeToWtf8Alloc(a, value);
}

fn absoluteWindows(path: Str) bool {
    // A rooted path like \repo still depends on the current drive. Accept
    // extended drive/UNC names, but not arbitrary device namespaces.
    if (std.mem.startsWith(u8, path, "\\\\?\\")) {
        if (std.ascii.startsWithIgnoreCase(path[4..], "UNC\\")) return share(path[8..]);
        return std.fs.path.getWin32PathType(u8, path[4..]) == .drive_absolute and std.ascii.isAlphabetic(path[4]);
    }
    return switch (std.fs.path.getWin32PathType(u8, path)) {
        .drive_absolute => std.ascii.isAlphabetic(path[0]),
        .unc_absolute => share(path[2..]),
        else => false,
    };
}

fn share(path: Str) bool {
    var parts = std.mem.splitAny(u8, path, "\\/");
    for (0..2) |_| {
        const part = parts.next() orelse return false;
        if (part.len == 0 or std.mem.eql(u8, part, ".") or std.mem.eql(u8, part, "..")) return false;
    }
    return true;
}

pub fn absolute(path: Str) bool {
    if (std.mem.indexOfScalar(u8, path, 0) != null) return false;
    return if (windows) absoluteWindows(path) else std.fs.path.isAbsolutePosix(path);
}

test "Windows workspace paths are fully qualified" {
    for ([_]Str{ "C:\\项目 x", "d:/repo", "\\\\host\\share", "\\\\?\\C:\\repo", "\\\\?\\UNC\\host\\share" }) |path|
        try std.testing.expect(absoluteWindows(path));
    for ([_]Str{ "", "repo", "C:repo", "\\repo", "/repo", "\\\\host", "\\\\.\\pipe\\name", "\\\\?\\GLOBALROOT\\Device" }) |path|
        try std.testing.expect(!absoluteWindows(path));
}

pub fn millis() u64 {
    return @intCast(Io.Clock.awake.now(io).toMilliseconds());
}

pub fn read(file: Io.File, buf: []u8) !usize {
    return file.readStreaming(io, &.{buf}) catch |e| switch (e) {
        error.EndOfStream => 0,
        else => return e,
    };
}

pub const write_timeout_ms = 500;

pub fn writeFrame(header: Str, body: Str) !void {
    platform.writeFrame(header, body) catch return error.Transport;
}

// The host launches us in the writable plugin state directory. Never chdir
// the backend when starting a workspace command.
pub fn writeAtomic(path: Str, bytes: Str) !void {
    var file = try Io.Dir.cwd().createFileAtomic(io, path, .{
        .replace = true,
        .permissions = if (windows) .default_file else .fromMode(0o600),
    });
    defer file.deinit(io);
    try file.file.writeStreamingAll(io, bytes);
    try file.replace(io);
}

/// lockFile takes the lock at path, or fails with error.Busy while another backend has it.
pub fn lockFile(path: Str) !Io.File {
    const dir = Io.Dir.cwd();
    return dir.createFile(io, path, .{
        .exclusive = true,
        .lock = .exclusive,
        .lock_nonblocking = true,
        .permissions = if (windows) .default_file else .fromMode(0o600),
    }) catch |err| switch (err) {
        error.PathAlreadyExists => blk: {
            if ((try dir.statFile(io, path, .{ .follow_symlinks = false })).kind != .file) return error.Invalid;
            break :blk dir.openFile(io, path, .{
                .mode = .read_write,
                .follow_symlinks = false,
                .lock = .exclusive,
                .lock_nonblocking = true,
            }) catch |open_err| return if (open_err == error.WouldBlock) error.Busy else open_err;
        },
        error.WouldBlock => return error.Busy,
        else => return err,
    };
}
