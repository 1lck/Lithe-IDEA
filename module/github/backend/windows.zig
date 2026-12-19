const std = @import("std");
const sys = @import("sys.zig");
const win = std.os.windows;
const HANDLE = win.HANDLE;
const File = std.Io.File;
const Str = []const u8;

extern "kernel32" fn PeekNamedPipe(HANDLE, ?*anyopaque, u32, ?*u32, *u32, ?*u32) callconv(.winapi) win.BOOL;
extern "kernel32" fn SetHandleInformation(HANDLE, u32, u32) callconv(.winapi) win.BOOL;
extern "kernel32" fn CreateJobObjectW(?*win.SECURITY_ATTRIBUTES, ?[*:0]const u16) callconv(.winapi) ?HANDLE;
extern "kernel32" fn SetInformationJobObject(HANDLE, u32, *const JobLimits, u32) callconv(.winapi) win.BOOL;
extern "kernel32" fn AssignProcessToJobObject(HANDLE, HANDLE) callconv(.winapi) win.BOOL;
extern "kernel32" fn ResumeThread(HANDLE) callconv(.winapi) u32;
extern "kernel32" fn GetExitCodeProcess(HANDLE, *u32) callconv(.winapi) win.BOOL;

// JOBOBJECT_EXTENDED_LIMIT_INFORMATION, same ABI on both 64-bit targets.
const JobLimits = extern struct {
    basic: extern struct {
        process_time: i64,
        job_time: i64,
        flags: u32,
        working_set_min: usize,
        working_set_max: usize,
        active_processes: u32,
        affinity: usize,
        priority: u32,
        scheduling: u32,
    },
    io_counters: [6]u64,
    memory_limits_and_peaks: [4]usize,
};

pub fn init() !void {
    // Only the NUL device and the current child's pipe writer may be inherited.
    const inherit = 1;
    for ([_]File{ File.stdin(), File.stdout(), File.stderr() }) |file| {
        if (file.handle == win.INVALID_HANDLE_VALUE or @intFromPtr(file.handle) == 0) continue;
        if (SetHandleInformation(file.handle, inherit, 0) == .FALSE) return error.Transport;
    }
}

fn write(done: *std.Io.Event, header: Str, body: Str) !void {
    defer done.set(sys.io);
    const out = File.stdout();
    try out.writeStreamingAll(sys.io, header);
    try out.writeStreamingAll(sys.io, body);
}

// Inherited anonymous pipes are synchronous. Threaded cancels an outstanding
// NtWriteFile on timeout and joins the writer before either buffer is freed.
pub fn writeFrame(header: Str, body: Str) !void {
    var done: std.Io.Event = .unset;
    var writer = try sys.io.concurrent(write, .{ &done, header, body });
    done.waitTimeout(sys.io, .{ .duration = .{ .clock = .awake, .raw = .fromMilliseconds(sys.write_timeout_ms) } }) catch |err| {
        writer.cancel(sys.io) catch return error.Transport;
        return err;
    };
    try writer.await(sys.io);
}

pub fn waitReadable(comptime _: usize, files: []const ?File, ready: []bool) !void {
    // With no children a blocking stdin read is exactly what we want. Otherwise
    // never read an empty pipe: a slow CLI must not block cancellation frames.
    if (files.len == 1) {
        ready[0] = true;
        return;
    }
    var any = false;
    for (files, ready) |file, *r| {
        r.* = false;
        const f = file orelse continue;
        var available: u32 = 0;
        // Broken pipes are readable EOF; propagate other errors via the read.
        r.* = PeekNamedPipe(f.handle, null, 0, null, &available, null) == .FALSE or available != 0;
        any = any or r.*;
    }
    if (!any) try sys.io.sleep(.fromMilliseconds(10), .awake);
}

fn feed(file: File, input: Str) File.Writer.Error!void {
    defer file.close(sys.io);
    try file.writeStreamingAll(sys.io, input);
}

pub const Process = struct {
    child: std.process.Child,
    job: ?HANDLE,
    stdout: ?File,
    writer: ?std.Io.Future(File.Writer.Error!void),
    code: ?u32 = null,

    pub fn spawn(args: []const Str, env: *const std.process.Environ.Map, cwd: ?Str, input: ?Str) !Process {
        const job = CreateJobObjectW(null, null) orelse return error.Spawn;
        errdefer win.CloseHandle(job);
        var limits = std.mem.zeroes(JobLimits);
        limits.basic.flags = 0x2000; // JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
        const extended_limit_information = 9;
        if (SetInformationJobObject(job, extended_limit_information, &limits, @sizeOf(JobLimits)) == .FALSE) return error.Spawn;

        // Let Zig encode argv and the allowlisted environment as UTF-16.
        // No CLI code runs before assignment, even with an enclosing host job.
        var child = try std.process.spawn(sys.io, .{
            .argv = args,
            .cwd = if (cwd orelse env.get("SystemRoot")) |dir| .{ .path = dir } else .inherit,
            .environ_map = env,
            .stdin = if (input == null) .ignore else .pipe,
            .stdout = .pipe,
            .stderr = .ignore,
            .start_suspended = true,
            .create_no_window = true,
        });
        errdefer child.kill(sys.io);
        if (AssignProcessToJobObject(job, child.id.?) == .FALSE or ResumeThread(child.thread_handle) != 1) return error.Spawn;
        // The writer owns the pipe; the job arena owns input until join.
        const writer = if (input) |bytes| try sys.io.concurrent(feed, .{ child.stdin.?, bytes }) else null;
        child.stdin = null;
        const stdout = child.stdout;
        child.stdout = null; // Drain it independently of the leader's lifetime.
        return .{ .child = child, .job = job, .stdout = stdout, .writer = writer };
    }

    pub fn poll(self: *Process) !?u32 {
        const handle = self.child.id orelse return self.code;
        const immediate: win.LARGE_INTEGER = 0;
        switch (win.ntdll.NtWaitForSingleObject(handle, .FALSE, &immediate)) {
            win.NTSTATUS.WAIT_0 => {},
            .TIMEOUT => return null,
            else => return error.System,
        }
        // Do not truncate exception codes to successful 8-bit exit codes.
        var code: u32 = undefined;
        if (GetExitCodeProcess(handle, &code) == .FALSE) return error.System;
        _ = try self.child.wait(sys.io);
        self.code = code;
        win.CloseHandle(self.job.?);
        self.job = null;
        if (self.writer) |*writer| {
            // Preserve gh's own error response if it rejected the request early.
            writer.await(sys.io) catch if (code == 0) return error.Upstream;
            self.writer = null;
        }
        return code;
    }

    pub fn stop(self: *Process) void {
        if (self.stdout) |f| f.close(sys.io);
        self.stdout = null;
        if (self.job) |job| win.CloseHandle(job);
        self.job = null;
        self.child.kill(sys.io);
        // log-exempt: 同因收尾失败：the cancelled tree may have closed stdin mid-write.
        if (self.writer) |*writer| writer.cancel(sys.io) catch {};
        self.writer = null;
    }
};
