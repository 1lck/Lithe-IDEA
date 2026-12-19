const std = @import("std");
const rpc = @import("wire.zig");
const get = rpc.get;
const text = rpc.text;
const eq = rpc.eq;
const Str = []const u8;
const Value = std.json.Value;
const Allocator = std.mem.Allocator;
const fmt = std.fmt.allocPrint;
const page_size = 20;
const max_id = 9007199254740991;
const Kind = enum { pulls, issues, notifications, checks };
const Item = struct { number: i64, title: Str, state: Str, url: Str, author: Str };
const Detail = struct { title: Str, body: Str, state: Str, url: Str, author: Str };
const List = struct { repo: Str, items: []const Item, hasNext: bool };
const Result = union(enum) {
    list: List,
    detail: Detail,

    pub fn jsonStringify(self: Result, stream: *std.json.Stringify) !void {
        switch (self) {
            .list => |v| try stream.write(v),
            .detail => |v| try stream.write(v),
        }
    }
};

fn validRepo(repo: Str) bool {
    const i = std.mem.indexOfScalar(u8, repo, '/') orelse return false;
    const name = repo[i + 1 ..];
    if (i == 0 or i > 39 or name.len == 0 or name.len > 100 or eq(name, ".") or eq(name, "..")) return false;
    if (repo[0] == '-' or repo[i - 1] == '-') return false;
    for (repo[0..i]) |ch| if (!std.ascii.isAlphanumeric(ch) and ch != '-') return false;
    for (name) |ch| if (!std.ascii.isAlphanumeric(ch) and std.mem.indexOfScalar(u8, "._-", ch) == null) return false;
    return true;
}
fn number(v: Value) !i64 {
    const n = switch (v) {
        .integer => v.integer,
        .string => |s| blk: {
            if (s.len > 16) return error.Response;
            for (s) |ch| if (!std.ascii.isDigit(ch)) return error.Response;
            break :blk std.fmt.parseInt(i64, s, 10) catch return error.Response;
        },
        else => return error.Response,
    };
    if (n <= 0 or n > max_id) return error.Response;
    return n;
}
fn intParam(p: Value, key: Str, default: i64) !i64 {
    const value = p.object.get(key) orelse return default;
    return if (value == .integer) value.integer else error.Invalid;
}
fn string(v: Value, key: Str) !Str {
    const value = get(v, key);
    return switch (value) {
        .null => "",
        .string => value.string,
        else => error.Response,
    };
}
fn first(a: Str, b: Str) Str {
    return if (a.len == 0) b else a;
}

pub const Query = struct {
    stage: enum { capabilities, context, detect, head, fetch },
    repo: Str,
    kind: Kind,
    page: i64,
    n: i64,
    detail: bool,
    sha: Str = "HEAD",

    pub fn parse(p: Value, detail: bool) !Query {
        if (p != .object) return error.Invalid;
        const repo = p.object.get("repo") orelse Value{ .string = "" };
        if (repo != .string or (repo.string.len != 0 and !validRepo(repo.string))) return error.Invalid;
        const kind = std.meta.stringToEnum(Kind, text(get(p, "kind"))) orelse return error.Invalid;
        const page = try intParam(p, "page", 1);
        const n = try intParam(p, "number", 0);
        if (page < 1 or page > 10000 or n < 0 or n > max_id or (detail and n == 0)) return error.Invalid;
        if (!detail and kind == .issues and page > 1000 / page_size) return error.Invalid;
        var q = Query{ .stage = .capabilities, .repo = repo.string, .kind = kind, .page = page, .n = n, .detail = detail };
        if (q.repo.len != 0) q.selectStage();
        return q;
    }
    fn selectStage(q: *Query) void {
        q.stage = if (!q.detail and q.kind == .checks and q.n > 0) .head else .fetch;
    }
    fn endpoint(q: Query, a: Allocator) !Str {
        if (q.stage == .head) return fmt(a, "repos/{s}/pulls/{d}", .{ q.repo, q.n });
        if (q.detail) return switch (q.kind) {
            .pulls, .issues => fmt(a, "repos/{s}/{s}/{d}", .{ q.repo, @tagName(q.kind), q.n }),
            .notifications => fmt(a, "notifications/threads/{d}", .{q.n}),
            .checks => fmt(a, "repos/{s}/check-runs/{d}", .{ q.repo, q.n }),
        };
        const path = switch (q.kind) {
            .pulls => try fmt(a, "repos/{s}/pulls?state=open", .{q.repo}),
            // The repository issues REST endpoint mixes issues with pull requests.
            .issues => try fmt(a, "search/issues?q=repo%3A{s}+is%3Aissue+is%3Aopen&sort=updated&order=desc", .{q.repo}),
            .notifications => try fmt(a, "repos/{s}/notifications?all=true", .{q.repo}),
            .checks => try fmt(a, "repos/{s}/commits/{s}/check-runs?filter=latest", .{ q.repo, q.sha }),
        };
        return fmt(a, "{s}&per_page={d}&page={d}", .{ path, page_size, q.page });
    }
    pub fn command(q: Query, a: Allocator) ![]const Str {
        if (q.stage == .detect) return &.{ "repo", "view", "--json", "nameWithOwner,url" };
        const args = try a.create([7]Str);
        args.* = .{ "api", "--hostname", "github.com", "--method", "GET", "--include", try q.endpoint(a) };
        return args;
    }
    pub fn consume(q: *Query, a: Allocator, bytes: Str) !?Result {
        var body = bytes;
        var next = false;
        if (q.stage != .detect) {
            // Only consume the status and presence of a next page. Never follow or echo links.
            const split = std.mem.indexOf(u8, bytes, "\r\n\r\n") orelse std.mem.indexOf(u8, bytes, "\n\n") orelse return error.Response;
            if (split > 32768) return error.Limit;
            var lines = std.mem.tokenizeAny(u8, bytes[0..split], "\r\n");
            const status = lines.next() orelse return error.Response;
            if (!std.mem.startsWith(u8, status, "HTTP/") or std.mem.indexOf(u8, status, " 200") == null) return error.Response;
            while (lines.next()) |line| {
                if (std.ascii.startsWithIgnoreCase(line, "link:") and std.mem.indexOf(u8, line, "rel=\"next\"") != null) next = true;
            }
            body = bytes[split + (if (bytes[split] == '\r') @as(usize, 4) else 2) ..];
        }
        const v = rpc.parse(a, body) catch |err| return if (err == error.Limit) error.Limit else error.Response;
        switch (q.stage) {
            .detect => {
                const repo = text(get(v, "nameWithOwner"));
                if (!validRepo(repo) or !std.ascii.eqlIgnoreCase(text(get(v, "url")), try fmt(a, "https://github.com/{s}", .{repo}))) return error.Workspace;
                q.repo = repo;
                q.selectStage();
                return null;
            },
            .head => {
                const sha = text(get(get(v, "head"), "sha"));
                if (sha.len != 40 or try number(get(v, "number")) != q.n) return error.Response;
                for (sha) |ch| if (!std.ascii.isHex(ch)) return error.Response;
                q.sha = sha;
                q.stage = .fetch;
                return null;
            },
            .fetch => {},
            else => return error.Response,
        }
        if (q.detail) {
            const item = try q.normalize(a, v);
            if (item.number != q.n) return error.Response;
            const content = switch (q.kind) {
                .checks => first(try string(get(v, "output"), "summary"), try string(get(v, "output"), "text")),
                .notifications => try string(v, "reason"),
                else => try string(v, "body"),
            };
            return .{ .detail = .{ .title = item.title, .body = content, .state = item.state, .url = item.url, .author = item.author } };
        }
        const rows = switch (q.kind) {
            .checks => get(v, "check_runs"),
            .issues => get(v, "items"),
            else => v,
        };
        if (rows != .array) return error.Response;
        if (rows.array.items.len > page_size) return error.Limit;
        const incomplete = get(v, "incomplete_results");
        if (incomplete == .bool and incomplete.bool) return error.Upstream;
        const items = try a.alloc(Item, rows.array.items.len);
        for (rows.array.items, items) |row, *item| item.* = try q.normalize(a, row);
        return .{ .list = .{ .repo = q.repo, .items = items, .hasNext = next } };
    }
    fn normalize(q: Query, a: Allocator, v: Value) !Item {
        const n = try number(get(v, switch (q.kind) {
            .checks, .notifications => "id",
            else => "number",
        }));
        const base = try fmt(a, "https://github.com/{s}", .{q.repo});
        var item = Item{ .number = n, .title = "", .state = "", .url = base, .author = "" };
        switch (q.kind) {
            .pulls, .issues => {
                if (q.kind == .issues and get(v, "pull_request") != .null) return error.Response;
                item.title = try string(v, "title");
                item.state = try string(v, "state");
                item.author = try string(get(v, "user"), "login");
                item.url = try fmt(a, "{s}/{s}/{d}", .{ base, if (q.kind == .pulls) @as(Str, "pull") else "issues", n });
            },
            .checks => {
                item.title = try string(v, "name");
                item.state = first(try string(v, "conclusion"), try string(v, "status"));
                item.author = try string(get(v, "app"), "name");
                item.url = try fmt(a, "{s}/runs/{d}", .{ base, n });
            },
            .notifications => {
                if (!std.ascii.eqlIgnoreCase(text(get(get(v, "repository"), "full_name")), q.repo)) return error.Response;
                const subject = get(v, "subject");
                item.title = try string(subject, "title");
                const unread = get(v, "unread");
                if (unread != .bool) return error.Response;
                item.state = if (unread.bool) "unread" else "read";
                const subject_url = text(get(subject, "url"));
                for ([_]Str{ "pulls", "issues" }) |kind| {
                    const prefix = try fmt(a, "https://api.github.com/repos/{s}/{s}/", .{ q.repo, kind });
                    if (std.ascii.startsWithIgnoreCase(subject_url, prefix)) {
                        const id = try number(.{ .string = subject_url[prefix.len..] });
                        item.url = try fmt(a, "{s}/{s}/{d}", .{ base, if (eq(kind, "pulls")) "pull" else kind, id });
                    }
                }
            },
        }
        if (item.title.len == 0 or item.state.len == 0) return error.Response;
        return item;
    }
};
