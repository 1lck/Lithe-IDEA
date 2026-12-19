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
const max_comments = 100;
const max_body = 65536;
const max_id = 9007199254740991;
pub const Mode = enum { list, detail, act };
const Kind = enum { pulls, issues, notifications, checks, files, inbox };
const Action = enum { comment, review, merge, create, checkout };
const Item = struct { number: i64, title: Str, state: Str, url: Str, author: Str, repo: Str = "", pull: bool = false };
const Comment = struct { author: Str, body: Str, created: Str };
const Detail = struct { title: Str, body: Str, state: Str, url: Str, author: Str, branch: Str = "", comments: []const Comment = &.{}, moreComments: bool = false };
const List = struct { repo: Str, items: []const Item, hasNext: bool };
const Outcome = struct { ok: bool, number: i64 = 0, url: Str = "", message: Str = "" };
const Result = union(enum) {
    list: List,
    detail: Detail,
    act: Outcome,

    pub fn jsonStringify(self: Result, stream: *std.json.Stringify) !void {
        switch (self) {
            inline else => |v| try stream.write(v),
        }
    }
};

pub fn validRepo(repo: Str) bool {
    const i = std.mem.indexOfScalar(u8, repo, '/') orelse return false;
    const name = repo[i + 1 ..];
    if (i == 0 or i > 39 or name.len == 0 or name.len > 100 or eq(name, ".") or eq(name, "..")) return false;
    if (repo[0] == '-' or repo[i - 1] == '-') return false;
    for (repo[0..i]) |ch| if (!std.ascii.isAlphanumeric(ch) and ch != '-') return false;
    for (name) |ch| if (!std.ascii.isAlphanumeric(ch) and std.mem.indexOfScalar(u8, "._-", ch) == null) return false;
    return true;
}
// A conservative subset of git check-ref-format: enough for branch names.
fn validRef(ref: Str) bool {
    if (ref.len == 0 or ref.len > 255 or ref[0] == '-' or ref[0] == '/' or ref[ref.len - 1] == '/' or ref[ref.len - 1] == '.') return false;
    if (std.mem.indexOf(u8, ref, "..") != null or std.mem.indexOf(u8, ref, "//") != null or std.mem.indexOf(u8, ref, "@{") != null or std.mem.endsWith(u8, ref, ".lock")) return false;
    for (ref) |ch| if (!std.ascii.isAlphanumeric(ch) and std.mem.indexOfScalar(u8, "._/-+", ch) == null) return false;
    return true;
}
fn validText(value: Str, limit: usize) bool {
    return value.len <= limit and std.mem.indexOfScalar(u8, value, 0) == null and std.unicode.utf8ValidateSlice(value);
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
fn strParam(p: Value, key: Str, limit: usize) !Str {
    const value = p.object.get(key) orelse return "";
    if (value != .string or !validText(value.string, limit)) return error.Invalid;
    return value.string;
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
fn field(a: Allocator, key: Str, value: Str) !Str {
    return fmt(a, "{s}={s}", .{ key, value });
}

pub const Act = struct {
    action: Action,
    body: Str = "",
    event: Str = "",
    method: Str = "",
    title: Str = "",
    head: Str = "",
    base: Str = "",
    draft: bool = false,

    fn parse(p: Value, n: i64) !Act {
        const action = std.meta.stringToEnum(Action, text(get(p, "action"))) orelse return error.Invalid;
        var act = Act{ .action = action, .body = try strParam(p, "body", max_body) };
        if (action != .create and n == 0) return error.Invalid;
        switch (action) {
            .comment => if (std.mem.trim(u8, act.body, " \t\r\n").len == 0) return error.Invalid,
            .review => {
                act.event = try strParam(p, "event", 32);
                const known = for ([_]Str{ "APPROVE", "REQUEST_CHANGES", "COMMENT" }) |e| {
                    if (eq(e, act.event)) break true;
                } else false;
                if (!known or (!eq(act.event, "APPROVE") and std.mem.trim(u8, act.body, " \t\r\n").len == 0)) return error.Invalid;
            },
            .merge => {
                act.method = try strParam(p, "method", 16);
                if (!eq(act.method, "merge") and !eq(act.method, "squash") and !eq(act.method, "rebase")) return error.Invalid;
            },
            .create => {
                act.title = std.mem.trim(u8, try strParam(p, "title", 256), " \t\r\n");
                act.head = try strParam(p, "head", 255);
                act.base = try strParam(p, "base", 255);
                const draft = p.object.get("draft") orelse Value{ .bool = false };
                if (draft != .bool) return error.Invalid;
                act.draft = draft.bool;
                if (act.title.len == 0 or !validRef(act.head) or (act.base.len != 0 and !validRef(act.base)) or eq(act.head, act.base)) return error.Invalid;
            },
            .checkout => {},
        }
        return act;
    }
};

pub const Query = struct {
    stage: enum { capabilities, context, detect, head, base, fetch, comments },
    mode: Mode,
    repo: Str,
    kind: Kind,
    page: i64,
    n: i64,
    pr: i64 = 0,
    sha: Str = "HEAD",
    act: ?Act = null,
    // The workspace repository must match the request before a local checkout.
    expected: Str = "",
    found: ?Detail = null,

    pub fn parse(p: Value, mode: Mode) !Query {
        if (p != .object) return error.Invalid;
        const repo = try strParam(p, "repo", 140);
        if (repo.len != 0 and !validRepo(repo)) return error.Invalid;
        const kind = if (mode == .act) Kind.pulls else std.meta.stringToEnum(Kind, text(get(p, "kind"))) orelse return error.Invalid;
        const page = try intParam(p, "page", 1);
        const n = try intParam(p, "number", 0);
        const pr = try intParam(p, "pr", 0);
        if (page < 1 or page > 10000 or n < 0 or n > max_id or pr < 0 or pr > max_id) return error.Invalid;
        if (mode == .detail and (n == 0 or kind == .inbox or (kind == .files and pr == 0))) return error.Invalid;
        if (mode == .list and (kind == .issues or kind == .inbox) and page > 1000 / page_size) return error.Invalid;
        if (mode == .list and kind == .files and n == 0) return error.Invalid;
        var q = Query{ .stage = .capabilities, .mode = mode, .repo = repo, .kind = kind, .page = page, .n = n, .pr = pr };
        if (mode == .act) q.act = try Act.parse(p, n);
        if (q.act) |act| if (act.action == .checkout) {
            // Checkout always runs in the workspace, never in an arbitrary directory.
            q.expected = repo;
            q.repo = "";
            return q;
        };
        if (q.repo.len != 0 or kind == .inbox) q.selectStage();
        return q;
    }
    fn selectStage(q: *Query) void {
        q.stage = .fetch;
        if (q.mode == .list and q.kind == .checks and q.n > 0) q.stage = .head;
        if (q.act) |act| if (act.action == .create and act.base.len == 0) {
            q.stage = .base;
        };
    }
    fn endpoint(q: Query, a: Allocator) !Str {
        switch (q.stage) {
            .head => return fmt(a, "repos/{s}/pulls/{d}", .{ q.repo, q.n }),
            .base => return fmt(a, "repos/{s}", .{q.repo}),
            .comments => return fmt(a, "repos/{s}/issues/{d}/comments?per_page={d}", .{ q.repo, q.n, max_comments }),
            else => {},
        }
        if (q.act) |act| return switch (act.action) {
            .comment => fmt(a, "repos/{s}/issues/{d}/comments", .{ q.repo, q.n }),
            .review => fmt(a, "repos/{s}/pulls/{d}/reviews", .{ q.repo, q.n }),
            .merge => fmt(a, "repos/{s}/pulls/{d}/merge", .{ q.repo, q.n }),
            .create => fmt(a, "repos/{s}/pulls", .{q.repo}),
            .checkout => unreachable,
        };
        if (q.mode == .detail) return switch (q.kind) {
            .pulls, .issues => fmt(a, "repos/{s}/{s}/{d}", .{ q.repo, @tagName(q.kind), q.n }),
            .notifications => fmt(a, "notifications/threads/{d}", .{q.n}),
            .checks => fmt(a, "repos/{s}/check-runs/{d}", .{ q.repo, q.n }),
            // One file per page makes the page number the file's stable index.
            .files => fmt(a, "repos/{s}/pulls/{d}/files?per_page=1&page={d}", .{ q.repo, q.pr, q.n }),
            .inbox => unreachable,
        };
        const path = switch (q.kind) {
            .pulls => try fmt(a, "repos/{s}/pulls?state=open", .{q.repo}),
            // The repository issues REST endpoint mixes issues with pull requests.
            .issues => try fmt(a, "search/issues?q=repo%3A{s}+is%3Aissue+is%3Aopen&sort=updated&order=desc", .{q.repo}),
            .notifications => try fmt(a, "repos/{s}/notifications?all=true", .{q.repo}),
            .checks => try fmt(a, "repos/{s}/commits/{s}/check-runs?filter=latest", .{ q.repo, q.sha }),
            .files => try fmt(a, "repos/{s}/pulls/{d}/files", .{ q.repo, q.n }),
            .inbox => if (q.repo.len == 0)
                try fmt(a, "search/issues?q=involves%3A%40me+is%3Aopen+archived%3Afalse&sort=updated&order=desc", .{})
            else
                try fmt(a, "search/issues?q=involves%3A%40me+is%3Aopen+repo%3A{s}&sort=updated&order=desc", .{q.repo}),
        };
        const sep: Str = if (std.mem.indexOfScalar(u8, path, '?') == null) "?" else "&";
        return fmt(a, "{s}{s}per_page={d}&page={d}", .{ path, sep, page_size, q.page });
    }
    pub fn command(q: Query, a: Allocator) ![]const Str {
        if (q.stage == .detect) return &.{ "repo", "view", "--json", "nameWithOwner,url" };
        var args: std.ArrayList(Str) = .empty;
        const write = q.stage == .fetch and q.act != null;
        if (write and q.act.?.action == .checkout) {
            try args.appendSlice(a, &.{ "pr", "checkout", try fmt(a, "{d}", .{q.n}) });
            return args.items;
        }
        const method: Str = if (!write) "GET" else if (q.act.?.action == .merge) "PUT" else "POST";
        try args.appendSlice(a, &.{ "api", "--hostname", "github.com", "--method", method, "--include", try q.endpoint(a) });
        if (write) {
            const act = q.act.?;
            switch (act.action) {
                .comment => try args.appendSlice(a, &.{ "-f", try field(a, "body", act.body) }),
                .review => {
                    try args.appendSlice(a, &.{ "-f", try field(a, "event", act.event) });
                    if (act.body.len != 0) try args.appendSlice(a, &.{ "-f", try field(a, "body", act.body) });
                },
                .merge => try args.appendSlice(a, &.{ "-f", try field(a, "merge_method", act.method) }),
                .create => try args.appendSlice(a, &.{
                    "-f", try field(a, "title", act.title),
                    "-f", try field(a, "head", act.head),
                    "-f", try field(a, "base", act.base),
                    "-f", try field(a, "body", act.body),
                    "-F", if (act.draft) "draft=true" else "draft=false",
                }),
                .checkout => unreachable,
            }
        }
        return args.items;
    }
    // Split `gh api --include` output. Only the status and presence of a next page are used;
    // links are never followed or echoed.
    fn response(bytes: Str, next: *bool) !struct { status: u16, body: Str } {
        const split = std.mem.indexOf(u8, bytes, "\r\n\r\n") orelse std.mem.indexOf(u8, bytes, "\n\n") orelse return error.Response;
        if (split > 32768) return error.Limit;
        var lines = std.mem.tokenizeAny(u8, bytes[0..split], "\r\n");
        const line = lines.next() orelse return error.Response;
        if (!std.mem.startsWith(u8, line, "HTTP/")) return error.Response;
        var words = std.mem.tokenizeScalar(u8, line, ' ');
        _ = words.next();
        const status = std.fmt.parseInt(u16, words.next() orelse return error.Response, 10) catch return error.Response;
        while (lines.next()) |header| {
            if (std.ascii.startsWithIgnoreCase(header, "link:") and std.mem.indexOf(u8, header, "rel=\"next\"") != null) next.* = true;
        }
        return .{ .status = status, .body = bytes[split + (if (bytes[split] == '\r') @as(usize, 4) else 2) ..] };
    }
    pub fn consume(q: *Query, a: Allocator, bytes: Str, failed: bool) !?Result {
        if (q.stage == .fetch) if (q.act) |act| return try q.finish(a, act, bytes, failed);
        if (failed) return error.Upstream;
        var body = bytes;
        var next = false;
        if (q.stage != .detect) {
            const r = try response(bytes, &next);
            if (r.status != 200) return error.Response;
            body = r.body;
        }
        const v = rpc.parse(a, body) catch |err| return if (err == error.Limit) error.Limit else error.Response;
        switch (q.stage) {
            .detect => {
                const repo = text(get(v, "nameWithOwner"));
                if (!validRepo(repo) or !std.ascii.eqlIgnoreCase(text(get(v, "url")), try fmt(a, "https://github.com/{s}", .{repo}))) return error.Workspace;
                if (q.act != null and q.act.?.action == .checkout and q.expected.len != 0 and !std.ascii.eqlIgnoreCase(q.expected, repo)) return error.Workspace;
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
            .base => {
                const base = text(get(v, "default_branch"));
                if (!validRef(base)) return error.Response;
                q.act.?.base = base;
                if (eq(base, q.act.?.head)) return error.Invalid;
                q.stage = .fetch;
                return null;
            },
            .comments => {
                if (v != .array or v.array.items.len > max_comments) return error.Response;
                const comments = try a.alloc(Comment, v.array.items.len);
                for (v.array.items, comments) |row, *comment| comment.* = .{
                    .author = try string(get(row, "user"), "login"),
                    .body = try string(row, "body"),
                    .created = try string(row, "created_at"),
                };
                var d = q.found.?;
                d.comments = comments;
                d.moreComments = next;
                return .{ .detail = d };
            },
            .fetch => {},
            else => return error.Response,
        }
        if (q.mode == .detail) return q.detail(a, v);
        const rows = switch (q.kind) {
            .checks => get(v, "check_runs"),
            .issues, .inbox => get(v, "items"),
            else => v,
        };
        if (rows != .array) return error.Response;
        if (rows.array.items.len > page_size) return error.Limit;
        const incomplete = get(v, "incomplete_results");
        if (incomplete == .bool and incomplete.bool) return error.Upstream;
        const items = try a.alloc(Item, rows.array.items.len);
        for (rows.array.items, items, 0..) |row, *item, i| {
            item.* = if (q.kind == .files)
                try q.file(a, row, (q.page - 1) * page_size + @as(i64, @intCast(i)) + 1)
            else
                try q.normalize(a, row);
        }
        return .{ .list = .{ .repo = q.repo, .items = items, .hasNext = next } };
    }
    fn detail(q: *Query, a: Allocator, v: Value) !?Result {
        if (q.kind == .files) {
            if (v != .array or v.array.items.len != 1) return error.Response;
            const row = v.array.items[0];
            const item = try q.file(a, row, q.n);
            return .{ .detail = .{ .title = item.title, .body = try string(row, "patch"), .state = item.state, .url = item.url, .author = item.author } };
        }
        const item = try q.normalize(a, v);
        if (item.number != q.n) return error.Response;
        const content = switch (q.kind) {
            .checks => first(try string(get(v, "output"), "summary"), try string(get(v, "output"), "text")),
            .notifications => try string(v, "reason"),
            else => try string(v, "body"),
        };
        var d = Detail{ .title = item.title, .body = content, .state = item.state, .url = item.url, .author = item.author };
        if (q.kind == .pulls) {
            const merged = get(v, "merged");
            const draft = get(v, "draft");
            if (merged == .bool and merged.bool) d.state = "merged" else if (draft == .bool and draft.bool and eq(d.state, "open")) d.state = "draft";
            d.branch = try fmt(a, "{s} → {s}", .{ try string(get(v, "head"), "label"), try string(get(v, "base"), "ref") });
        }
        if (q.kind != .pulls and q.kind != .issues) return .{ .detail = d };
        q.found = d;
        q.stage = .comments;
        return null;
    }
    fn finish(q: *Query, a: Allocator, act: Act, bytes: Str, failed: bool) !Result {
        if (act.action == .checkout) return .{ .act = .{ .ok = !failed, .number = q.n } };
        var next = false;
        const r = try response(bytes, &next);
        const v = rpc.parse(a, r.body) catch Value.null;
        if (failed or r.status < 200 or r.status > 299) {
            // Surface GitHub's own reason (e.g. "Pull Request is not mergeable").
            var message = try string(v, "message");
            const errors = get(v, "errors");
            if (errors == .array and errors.array.items.len > 0) message = first(text(get(errors.array.items[0], "message")), message);
            if (message.len > 512) message = message[0..512];
            if (!std.unicode.utf8ValidateSlice(message)) message = "";
            return .{ .act = .{ .ok = false, .number = q.n, .message = message } };
        }
        const html = text(get(v, "html_url"));
        const url = if (std.mem.startsWith(u8, html, "https://github.com/")) html else "";
        const n = if (act.action == .create) try number(get(v, "number")) else q.n;
        return .{ .act = .{ .ok = true, .number = n, .url = url } };
    }
    fn file(q: Query, a: Allocator, v: Value, index: i64) !Item {
        const name = try string(v, "filename");
        const status = try string(v, "status");
        if (name.len == 0 or status.len == 0) return error.Response;
        const add = get(v, "additions");
        const del = get(v, "deletions");
        if (add != .integer or del != .integer) return error.Response;
        return .{
            .number = index,
            .title = name,
            .state = status,
            .author = try fmt(a, "+{d} −{d}", .{ add.integer, del.integer }),
            .url = try fmt(a, "https://github.com/{s}/pull/{d}/files", .{ q.repo, if (q.mode == .detail) q.pr else q.n }),
        };
    }
    fn normalize(q: Query, a: Allocator, v: Value) !Item {
        const n = try number(get(v, switch (q.kind) {
            .checks, .notifications => "id",
            else => "number",
        }));
        var repo = q.repo;
        if (q.kind == .inbox) {
            const prefix = "https://api.github.com/repos/";
            const source = text(get(v, "repository_url"));
            if (!std.ascii.startsWithIgnoreCase(source, prefix) or !validRepo(source[prefix.len..])) return error.Response;
            repo = source[prefix.len..];
        }
        const base = try fmt(a, "https://github.com/{s}", .{repo});
        var item = Item{ .number = n, .title = "", .state = "", .url = base, .author = "" };
        switch (q.kind) {
            .pulls, .issues, .inbox => {
                const pull = get(v, "pull_request") != .null;
                if (q.kind == .issues and pull) return error.Response;
                item.title = try string(v, "title");
                item.state = try string(v, "state");
                item.author = try string(get(v, "user"), "login");
                item.url = try fmt(a, "{s}/{s}/{d}", .{ base, if (q.kind == .pulls or pull) @as(Str, "pull") else "issues", n });
                if (q.kind == .inbox) {
                    item.repo = repo;
                    item.pull = pull;
                }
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
            .files => unreachable,
        }
        if (item.title.len == 0 or item.state.len == 0) return error.Response;
        return item;
    }
};
