//! GitHub's public device client. The device code stays in the backend; only
//! the short user code is presented. All deadlines use the session's awake clock.
const std = @import("std");
const rpc = @import("wire.zig");
const get = rpc.get;
const text = rpc.text;
const eq = rpc.eq;
const Str = []const u8;
const Value = std.json.Value;

pub const client = "Ov23li60nlOOHwDY3MO6";
pub const key = "github.com" ++ ".device.v1";
pub const network = "lithe/host/network/request";
pub const credentials = "lithe/host/credentials/";
pub const verification = "https://github.com/login/device";

pub fn validSecret(s: Str) bool {
    if (s.len == 0 or s.len > 2048) return false;
    for (s) |ch| if (!std.ascii.isAlphanumeric(ch) and std.mem.indexOfScalar(u8, "-._~+/=", ch) == null) return false;
    return true;
}

pub const Flow = struct {
    code: [256]u8 = @splat(0),
    len: usize = 0,
    user: [16]u8 = @splat(0),
    user_len: usize = 0,
    due: u64 = 0,
    expires: u64 = 0,
    interval: u64 = 0,

    pub fn start(v: Value, started: u64, now: u64) !Flow {
        var f = Flow{};
        const code = text(get(v, "device_code"));
        const user = text(get(v, "user_code"));
        const expiry = get(v, "expires_in");
        const interval = get(v, "interval");
        if (!eq(text(get(v, "verification_uri")), verification) or !validSecret(code) or code.len > f.code.len or user.len < 4 or user.len > f.user.len) return error.Response;
        for (user) |ch| if (!std.ascii.isAlphanumeric(ch) and ch != '-') return error.Response;
        if (expiry != .integer or expiry.integer <= 0 or expiry.integer > 3600) return error.Response;
        if (interval != .null and (interval != .integer or interval.integer <= 0 or interval.integer > 3600)) return error.Response;
        f.expires = started + @as(u64, @intCast(expiry.integer)) * 1000;
        if (now >= f.expires) return error.Auth;
        f.interval = if (interval == .null) 5000 else @as(u64, @intCast(interval.integer)) * 1000;
        f.due = now + f.interval;
        @memcpy(f.code[0..code.len], code);
        f.len = code.len;
        @memcpy(f.user[0..user.len], user);
        f.user_len = user.len;
        return f;
    }

    pub fn answer(f: *Flow, v: Value, now: u64) !?Str {
        if (now >= f.expires or f.len == 0) return error.Auth;
        const err = text(get(v, "error"));
        if (eq(err, "slow_down")) {
            f.interval += 5000;
            const suggested = get(v, "interval");
            if (suggested == .integer and suggested.integer > 0 and suggested.integer <= 3600)
                f.interval = @max(f.interval, @as(u64, @intCast(suggested.integer)) * 1000);
        } else if (!eq(err, "authorization_pending")) {
            const token = text(get(v, "access_token"));
            if (get(v, "error") != .null or !validSecret(token) or !std.ascii.eqlIgnoreCase(text(get(v, "token_type")), "bearer")) return error.Auth;
            return token;
        }
        f.due = now + f.interval;
        return null;
    }
};

test "device interval, slow down, expiry and denial are authoritative" {
    var arena = std.heap.ArenaAllocator.init(std.testing.allocator);
    defer arena.deinit();
    const a = arena.allocator();
    var f = try Flow.start(try rpc.parse(a,
        \\{"user_code":"TEST-ONLY","device_code":"fixture","verification_uri":"https://github.com/login/device","expires_in":60,"interval":5}
    ), 100, 400);
    try std.testing.expectEqual(5400, f.due);
    _ = try f.answer(try rpc.parse(a, "{\"error\":\"authorization_pending\"}"), 5500);
    try std.testing.expectEqual(10500, f.due);
    _ = try f.answer(try rpc.parse(a, "{\"error\":\"slow_down\",\"interval\":12}"), 11000);
    try std.testing.expectEqual(23000, f.due);
    const success = try rpc.parse(a, "{\"access_token\":\"test-only\",\"token_type\":\"bearer\"}");
    try std.testing.expectEqualStrings("test-only", (try f.answer(success, 24000)).?);
    try std.testing.expectError(error.Auth, f.answer(success, 60100));
    try std.testing.expectError(error.Auth, f.answer(try rpc.parse(a, "{\"error\":\"access_denied\"}"), 25000));
}
