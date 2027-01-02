//! What was read from GitHub, so that what is opened again shows at once and is
//! read again behind it. Answers stay in memory and belong to one sign-in. Only
//! the login name outlives the process: it is no secret, and knowing it saves
//! every new window a round trip before it can ask for anything else.
const std = @import("std");
const rpc = @import("wire.zig");
const sys = @import("sys.zig");
const Str = []const u8;
const Hmac = std.crypto.auth.hmac.sha2.HmacSha256;
const alloc = std.heap.page_allocator;

const max_entries = 64;
const max_bytes = 8 * 1024 * 1024;
const max_entry = 512 * 1024;
// An older answer is no longer worth showing while the new one loads.
const max_age = 30 * std.time.ms_per_min;

/// Lasts is how long an answer is as good as a new one, in milliseconds.
pub const Lasts = enum(u64) { unsettled = 0, minute = 60_000, commit = 10 * 60_000 };
const Entry = struct {
    // The key, and behind it the answer.
    data: []u8,
    key_len: usize,
    at: u64,
    used: u64,
    lasts: Lasts,

    fn key(e: *const Entry) Str {
        return e.data[0..e.key_len];
    }
};
pub const Hit = struct { body: Str, stale: bool };

pub const Cache = struct {
    entries: [max_entries]?Entry = @splat(null),
    bytes: usize = 0,
    clock: u64 = 0,
    // Counts what was written or forgotten: an answer that was asked for before is not kept.
    epoch: u64 = 0,
    owner: [Hmac.mac_length]u8 = @splat(0),

    /// own binds the cache to a sign-in and forgets what another one read.
    pub fn own(c: *Cache, session: *const [32]u8, secret: Str) void {
        var mac: [Hmac.mac_length]u8 = undefined;
        Hmac.create(&mac, secret, session);
        if (std.crypto.timing_safe.eql([Hmac.mac_length]u8, mac, c.owner)) return;
        c.forget("");
        c.owner = mac;
    }
    /// find is the kept answer. Its text lasts until the cache changes.
    pub fn find(c: *Cache, key: Str, now: u64) ?Hit {
        for (&c.entries) |*slot| {
            const e = if (slot.*) |*e| e else continue;
            if (!rpc.eq(e.key(), key)) continue;
            const age = now -| e.at;
            if (age > max_age) {
                c.remove(slot);
                return null;
            }
            c.clock += 1;
            e.used = c.clock;
            return .{ .body = e.data[e.key_len..], .stale = age >= @backingInt(e.lasts) };
        }
        return null;
    }
    /// put keeps an answer. Without room or memory it is only read again.
    pub fn put(c: *Cache, key: Str, body: Str, now: u64, lasts: Lasts) void {
        var free: ?*?Entry = null;
        for (&c.entries) |*slot| {
            if (slot.*) |*e| {
                if (rpc.eq(e.key(), key)) c.remove(slot);
            }
            if (slot.* == null) free = slot;
        }
        const size = key.len + body.len;
        if (size > max_entry) return;
        while (free == null or c.bytes + size > max_bytes) free = c.evict();
        const data = alloc.alloc(u8, size) catch return;
        @memcpy(data[0..key.len], key);
        @memcpy(data[key.len..], body);
        c.bytes += size;
        c.clock += 1;
        free.?.* = .{ .data = data, .key_len = key.len, .at = now, .used = c.clock, .lasts = lasts };
    }
    /// forget drops every answer whose key starts so.
    pub fn forget(c: *Cache, prefix: Str) void {
        c.epoch += 1;
        for (&c.entries) |*slot| if (slot.*) |*e| {
            if (std.mem.startsWith(u8, e.key(), prefix)) c.remove(slot);
        };
    }
    fn evict(c: *Cache) *?Entry {
        var oldest = &c.entries[0];
        for (&c.entries) |*slot| {
            if (slot.* == null) continue;
            if (oldest.* == null or slot.*.?.used < oldest.*.?.used) oldest = slot;
        }
        c.remove(oldest);
        return oldest;
    }
    fn remove(c: *Cache, slot: *?Entry) void {
        const e = slot.* orelse return;
        c.bytes -= e.data.len;
        alloc.free(e.data);
        slot.* = null;
    }
};

const identity_file = "github-identity.json";
// Tells sign-ins apart. Too short to say anything about the token.
fn mark(secret: Str) [16]u8 {
    var digest: [std.crypto.hash.sha2.Sha256.digest_length]u8 = undefined;
    var hash = std.crypto.hash.sha2.Sha256.init(.{});
    hash.update("lithe-github-identity\x00");
    hash.update(secret);
    hash.final(&digest);
    return std.fmt.bytesToHex(digest[0..8], .lower);
}
/// knownLogin is whose sign-in this was when GitHub was last asked, or empty.
/// A sign-in that was revoked since is noticed by the next request.
pub fn knownLogin(a: std.mem.Allocator, secret: Str) !Str {
    const bytes = std.Io.Dir.cwd().readFileAlloc(sys.io, identity_file, a, .limited(1024)) catch |err| return if (err == error.FileNotFound) "" else err;
    const saved = try rpc.parse(a, bytes);
    return if (rpc.eq(rpc.text(rpc.get(saved, "mark")), &mark(secret))) rpc.text(rpc.get(saved, "login")) else "";
}
pub fn rememberLogin(a: std.mem.Allocator, secret: Str, login: Str) !void {
    const id = mark(secret);
    try sys.writeAtomic(identity_file, try std.json.Stringify.valueAlloc(a, .{ .login = login, .mark = @as(Str, &id) }, .{}));
}
pub fn forgetLogin() !void {
    std.Io.Dir.cwd().deleteFile(sys.io, identity_file) catch |err| if (err != error.FileNotFound) return err;
}

test "answers age, give way and belong to one sign-in" {
    var c = Cache{};
    defer c.forget("");
    const session: [32]u8 = @splat(7);
    c.own(&session, "one");
    c.put("demo/repo#7/detail", "{\"a\":1}", 1000, .minute);
    try std.testing.expect(!c.find("demo/repo#7/detail", 60_999).?.stale);
    try std.testing.expect(c.find("demo/repo#7/detail", 61_000).?.stale);
    c.own(&session, "one");
    try std.testing.expectEqualStrings("{\"a\":1}", c.find("demo/repo#7/detail", 1000).?.body);
    try std.testing.expect(c.find("demo/repo#7/detail", 1001 + max_age) == null);

    c.put("demo/repo#7/detail", "{}", 0, .unsettled);
    c.put("demo/repo#70/detail", "{}", 0, .minute);
    try std.testing.expect(c.find("demo/repo#7/detail", 0).?.stale);
    const epoch = c.epoch;
    c.forget("demo/repo#7/");
    try std.testing.expect(c.epoch != epoch and c.find("demo/repo#7/detail", 0) == null);
    try std.testing.expect(c.find("demo/repo#70/detail", 0) != null);
    c.own(&session, "two");
    try std.testing.expect(c.find("demo/repo#70/detail", 0) == null and c.bytes == 0);
}

test "the cache is bounded by count and size" {
    var c = Cache{};
    defer c.forget("");
    var buf: [16]u8 = undefined;
    for (0..max_entries + 1) |i| {
        c.put(try std.fmt.bufPrint(&buf, "{d}", .{i}), "{}", 0, .minute);
        // What is used stays.
        _ = c.find("0", 0);
    }
    try std.testing.expect(c.find("0", 0) != null and c.find("1", 0) == null and c.find("2", 0) != null);
    const large = try std.testing.allocator.alloc(u8, max_entry);
    defer std.testing.allocator.free(large);
    c.put("large", large, 0, .minute);
    try std.testing.expect(c.find("large", 0) == null);
    for (0..40) |i| c.put(try std.fmt.bufPrint(&buf, "b{d}", .{i}), large[0 .. max_entry - 16], 0, .minute);
    try std.testing.expect(c.bytes <= max_bytes and c.find("b39", 0) != null and c.find("b0", 0) == null);
}
