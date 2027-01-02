const std = @import("std");
const rpc = @import("wire.zig");
const sys = @import("sys.zig");
const child = @import("child.zig");
const Command = child.Command;
const get = rpc.get;
const text = rpc.text;
const eq = rpc.eq;
const Str = []const u8;
const Value = std.json.Value;
const Allocator = std.mem.Allocator;
const Lasts = @import("cache.zig").Lasts;
const fmt = std.fmt.allocPrint;
const page_size = 20;
const max_comments = 100;
const issue_page_size = 10;
const file_page_size = 100;
// Files of a commit come with their patches, so that only few fit in one response.
const commit_page_size = 10;
// So many patches are read at once. The view counts with the same number.
const patch_page_size = 10;
const timeline_size = 20;
const max_runs = 20;
const max_files = 1500;
const max_commits = 100;
const max_body = 65536;
const max_chosen = 50;
const max_branches = 1000;
const max_diff_side = 128 * 1024;
const max_id = 9007199254740991;
pub const Mode = enum { list, detail, act, compare, account, repos, branch, openEditor, page, openUrl, openFile, notify, showDiff, review, avatar, options, commits };
const Kind = enum { pulls, issues, notifications, checks, files, patches, inbox, timeline, artifacts };
const Action = enum {
    comment,
    review,
    merge,
    create,
    checkoutPreview,
    checkout,
    publishPreview,
    publish,
    ready,
    draft,
    close,
    reopen,
    viewed,
    unviewed,

    // GitHub offers these only as GraphQL mutations of a node ID.
    fn mutation(a: Action) ?Str {
        return switch (a) {
            .ready => "markPullRequestReadyForReview",
            .draft => "convertPullRequestToDraft",
            .viewed => "markFileAsViewed",
            .unviewed => "unmarkFileAsViewed",
            else => null,
        };
    }
    fn onFile(a: Action) bool {
        return a == .viewed or a == .unviewed;
    }
};
const State = enum { open, closed, all };
const Item = struct {
    number: i64,
    title: Str,
    state: Str,
    url: Str,
    author: Str,
    repo: Str = "",
    pull: bool = false,
    headRef: Str = "",
    baseRef: Str = "",
    updatedAt: Str = "",
    labels: []const Str = &.{},
    // Six hexadecimal digits for each label.
    labelColors: []const Str = &.{},
    assignees: []const Str = &.{},
    reviewers: []const Str = &.{},
    reviewStatus: Str = "",
    draft: bool = false,
    partial: bool = false,
    additions: i64 = 0,
    deletions: i64 = 0,
    conflict: bool = false,
    // success, failure, pending, or empty when the head commit has no checks.
    checks: Str = "",
    oldPath: Str = "",
    viewed: bool = false,
    size: i64 = 0,
};
const Comment = struct { author: Str, body: Str, created: Str };
const Commit = struct { oid: Str = "", sha: Str = "", message: Str = "", parents: []const Str = &.{} };
const Note = struct { path: Str, line: i64, author: Str, body: Str, created: Str, reply: bool };
// One entry of a pull request's history. `kind` is GitHub's type name; `text` what it is about.
const Event = struct { kind: Str, actor: Str, created: Str, body: Str = "", text: Str = "", state: Str = "", sha: Str = "", url: Str = "", notes: []const Note = &.{}, moreNotes: bool = false };
const Timeline = struct { events: []const Event, before: Str = "" };
const Detail = struct {
    id: Str = "",
    title: Str,
    body: Str,
    state: Str,
    url: Str,
    author: Str,
    branch: Str = "",
    mergeable: Str = "",
    headSha: Str = "",
    headRef: Str = "",
    baseRef: Str = "",
    updatedAt: Str = "",
    additions: i64 = 0,
    deletions: i64 = 0,
    changedFiles: i64 = 0,
    checksTotal: i64 = 0,
    checksFailed: i64 = 0,
    checksPending: i64 = 0,
    labels: []const Str = &.{},
    // Six hexadecimal digits for each label.
    labelColors: []const Str = &.{},
    comments: []const Comment = &.{},
    moreComments: bool = false,
    reviewers: []const Str = &.{},
    assignees: []const Str = &.{},
    milestone: Str = "",
    linkedIssues: ?[]const Str = null,
    commits: []const Commit = &.{},
    moreCommits: bool = false,
};
// The changes of one file, numbered as in the list of files.
const FilePatch = struct { number: i64, title: Str, body: Str };
const Patches = struct { patches: []const FilePatch };
const List = struct { repo: Str, items: []const Item, hasNext: bool, viewer: Str = "" };
const Outcome = struct { ok: bool, number: i64 = 0, url: Str = "", message: Str = "" };
const Branch = struct { branch: Str, published: bool, base: Str, branches: []const Str = &.{} };
// What may be chosen for a new pull request. `assign` is whether the account may set more than its text.
const Options = struct { base: Str, assign: bool, labels: []const Str, labelColors: []const Str, users: []const Str, milestones: []const Milestone, templates: []const Template };
const Milestone = struct { number: i64, title: Str };
const Template = struct { name: Str, body: Str };
const Commits = struct { ahead: i64, behind: i64, commits: []const Message };
const Message = struct { title: Str, body: Str };
const Result = union(enum) {
    list: List,
    compare: Comparison,
    detail: Detail,
    act: Outcome,
    preview: struct { ok: bool = true, number: i64, branch: Str, previewToken: Str },
    publication: struct { ok: bool = true, branch: Str, headSha: Str, previewToken: Str },
    branch: Branch,
    timeline: Timeline,
    patches: Patches,
    options: Options,
    commits: Commits,

    pub fn jsonStringify(self: Result, stream: *std.json.Stringify) !void {
        switch (self) {
            inline else => |v| try stream.write(v),
        }
    }
};

// Extract owner/name from a github.com git remote URL (https, ssh, git).
pub fn parseGitHubRemote(raw: Str) ?Str {
    const trimmed = std.mem.trim(u8, raw, " \t\r\n");
    const prefixes = [_]Str{
        "https://github.com/",
        "http://github.com/",
        "ssh://git@github.com/",
        "git://github.com/",
        "git@github.com:",
    };
    var rest: Str = "";
    for (prefixes) |prefix| {
        if (std.ascii.startsWithIgnoreCase(trimmed, prefix)) {
            rest = trimmed[prefix.len..];
            break;
        }
    }
    if (rest.len == 0) return null;
    while (rest.len > 0 and rest[rest.len - 1] == '/') rest = rest[0 .. rest.len - 1];
    if (std.ascii.endsWithIgnoreCase(rest, ".git")) rest = rest[0 .. rest.len - 4];
    while (rest.len > 0 and rest[rest.len - 1] == '/') rest = rest[0 .. rest.len - 1];
    return if (validRepo(rest)) rest else null;
}

fn appendBounded(a: Allocator, list: *std.ArrayList(u8), data: Str, limit: usize) !void {
    if (list.items.len >= limit) return;
    const avail = limit - list.items.len;
    var n = @min(data.len, avail);
    while (n > 0 and n < data.len and (data[n] & 0xc0) == 0x80) n -= 1;
    try list.appendSlice(a, data[0..n]);
}

// Reconstruct read-only before/after texts from a unified diff patch for editor/showDiff.
pub fn splitPatch(a: Allocator, patch: Str) !struct { original: Str, modified: Str } {
    var orig: std.ArrayList(u8) = .empty;
    var mod: std.ArrayList(u8) = .empty;
    var in_hunk = false;
    var hunks: usize = 0;
    var lines = std.mem.splitScalar(u8, patch, '\n');
    while (lines.next()) |raw| {
        const line = std.mem.trimEnd(u8, raw, "\r");
        if (std.mem.startsWith(u8, line, "@@ ")) {
            if (hunks > 0) {
                try appendBounded(a, &orig, "\n", max_diff_side);
                try appendBounded(a, &mod, "\n", max_diff_side);
            }
            hunks += 1;
            in_hunk = true;
            continue;
        }
        if (!in_hunk) continue;
        if (std.mem.startsWith(u8, line, "\\ No newline")) continue;
        if (line.len > 0 and line[0] == '+') {
            try appendBounded(a, &mod, line[1..], max_diff_side);
            try appendBounded(a, &mod, "\n", max_diff_side);
        } else if (line.len > 0 and line[0] == '-') {
            try appendBounded(a, &orig, line[1..], max_diff_side);
            try appendBounded(a, &orig, "\n", max_diff_side);
        } else {
            const text_line = if (line.len > 0 and line[0] == ' ') line[1..] else line;
            try appendBounded(a, &orig, text_line, max_diff_side);
            try appendBounded(a, &orig, "\n", max_diff_side);
            try appendBounded(a, &mod, text_line, max_diff_side);
            try appendBounded(a, &mod, "\n", max_diff_side);
        }
    }
    return .{ .original = orig.items, .modified = mod.items };
}

pub fn validLogin(name: Str) bool {
    if (name.len == 0 or name.len > 39 or name[0] == '-' or name[name.len - 1] == '-') return false;
    for (name) |ch| if (!std.ascii.isAlphanumeric(ch) and ch != '-') return false;
    return true;
}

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
    var components = std.mem.splitScalar(u8, ref, '/');
    while (components.next()) |component| {
        if (std.mem.startsWith(u8, component, ".") or std.mem.endsWith(u8, component, ".lock")) return false;
    }
    if (ref.len == 0 or ref.len > 255 or ref[0] == '-' or ref[0] == '/' or ref[ref.len - 1] == '/' or ref[ref.len - 1] == '.') return false;
    if (std.mem.indexOf(u8, ref, "..") != null or std.mem.indexOf(u8, ref, "//") != null or std.mem.indexOf(u8, ref, "@{") != null or std.mem.endsWith(u8, ref, ".lock")) return false;
    for (ref) |ch| if (!std.ascii.isAlphanumeric(ch) and std.mem.indexOfScalar(u8, "._/-+", ch) == null) return false;
    return true;
}
fn validHex(value: Str, len: usize) bool {
    if (value.len != len) return false;
    for (value) |ch| if (!std.ascii.isHex(ch)) return false;
    return true;
}
fn validNode(value: Str) bool {
    if (value.len == 0) return false;
    for (value) |ch| if (!std.ascii.isAlphanumeric(ch) and std.mem.indexOfScalar(u8, "_=-", ch) == null) return false;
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
fn chosen(a: Allocator, p: Value, key: Str, limit: usize) ![]const Str {
    const rows = p.object.get(key) orelse return &.{};
    if (rows != .array or rows.array.items.len > max_chosen) return error.Invalid;
    const out = try a.alloc(Str, rows.array.items.len);
    for (out, rows.array.items) |*to, row| {
        if (row != .string or row.string.len == 0 or !validText(row.string, limit)) return error.Invalid;
        to.* = row.string;
    }
    return out;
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
pub const Http = struct { path: Str, method: Str = "GET", body: Str = "" };
const ChangedFile = struct { path: Str, patch: Str, additions: i64, deletions: i64 };
const Comparison = struct { base: Str, ahead: i64, behind: i64, files: []const ChangedFile, commits: []const Str, partial: bool };

fn countField(v: Value, key: Str) !i64 {
    const n = get(v, key);
    if (n != .integer or n.integer < 0 or n.integer > max_id) return error.Response;
    return n.integer;
}

fn comparison(a: Allocator, base: Str, v: Value, next: bool) !Result {
    const files = get(v, "files");
    const commits = get(v, "commits");
    if (files != .array or commits != .array or files.array.items.len > 300 or commits.array.items.len > 250) return error.Response;
    const changes = try a.alloc(ChangedFile, files.array.items.len);
    for (changes, files.array.items) |*out, file| {
        const path = try string(file, "filename");
        if (path.len == 0 or path.len > 4096) return error.Response;
        out.* = .{ .path = path, .patch = try string(file, "patch"), .additions = try countField(file, "additions"), .deletions = try countField(file, "deletions") };
    }
    const messages = try a.alloc(Str, commits.array.items.len);
    for (messages, commits.array.items) |*out, row| out.* = firstLine(try string(get(row, "commit"), "message"));
    const ahead = try countField(v, "ahead_by");
    return .{ .compare = .{ .base = base, .ahead = ahead, .behind = try countField(v, "behind_by"), .files = changes, .commits = messages, .partial = next or changes.len == 300 or ahead > messages.len } };
}

pub const Act = struct {
    action: Action,
    body: Str = "",
    event: Str = "",
    method: Str = "",
    head_sha: Str = "",
    preview_token: Str = "",
    // The AI review this sends, if it is one.
    review_id: Str = "",
    title: Str = "",
    head: Str = "",
    base: Str = "",
    draft: bool = false,
    node_id: Str = "",
    path: Str = "",
    labels: []const Str = &.{},
    assignees: []const Str = &.{},
    reviewers: []const Str = &.{},
    milestone: i64 = 0,

    fn parse(a: Allocator, p: Value, n: i64) !Act {
        const action = std.meta.stringToEnum(Action, text(get(p, "action"))) orelse return error.Invalid;
        var act = Act{ .action = action, .body = try strParam(p, "body", max_body) };
        if (action != .create and action != .publish and action != .publishPreview and n == 0) return error.Invalid;
        if (action == .merge or action == .checkoutPreview or action == .checkout) {
            act.head_sha = try strParam(p, "headSha", 40);
            if (!validHex(act.head_sha, 40)) return error.Invalid;
        }
        switch (action) {
            .comment => if (std.mem.trim(u8, act.body, " \t\r\n").len == 0) return error.Invalid,
            .review => {
                act.event = try strParam(p, "event", 32);
                const known = for ([_]Str{ "APPROVE", "REQUEST_CHANGES", "COMMENT" }) |e| {
                    if (eq(e, act.event)) break true;
                } else false;
                if (!known or (!eq(act.event, "APPROVE") and std.mem.trim(u8, act.body, " \t\r\n").len == 0)) return error.Invalid;
                act.head_sha = try strParam(p, "headSha", 40);
                act.review_id = try strParam(p, "reviewId", 32);
                if (act.head_sha.len != 0 and !validHex(act.head_sha, 40)) return error.Invalid;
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
                act.labels = try chosen(a, p, "labels", 100);
                act.assignees = try chosen(a, p, "assignees", 39);
                act.reviewers = try chosen(a, p, "reviewers", 39);
                for ([_][]const Str{ act.assignees, act.reviewers }) |logins| for (logins) |login| if (!validLogin(login)) return error.Invalid;
                act.milestone = try intParam(p, "milestone", 0);
                if (act.milestone < 0 or act.milestone > max_id) return error.Invalid;
                if (act.title.len == 0 or !validRef(act.head) or (act.base.len != 0 and !validRef(act.base)) or eq(act.head, act.base)) return error.Invalid;
            },
            .checkoutPreview, .checkout => {
                act.head = try strParam(p, "headRef", 255);
                if (act.head.len == 0) return error.Invalid;
                if (action == .checkout) {
                    act.preview_token = try strParam(p, "previewToken", 64);
                    if (!validHex(act.preview_token, 64)) return error.Invalid;
                }
            },
            .publishPreview, .publish => {
                if (action == .publish) {
                    act.preview_token = try strParam(p, "previewToken", 64);
                    if (!validHex(act.preview_token, 64)) return error.Invalid;
                }
                act.head = try strParam(p, "head", 255);
                if (!validRef(act.head)) return error.Invalid;
            },
            .ready, .draft, .viewed, .unviewed => {
                act.node_id = try strParam(p, "nodeId", 128);
                if (!validNode(act.node_id)) return error.Invalid;
                if (!action.onFile()) return act;
                act.path = try strParam(p, "path", 4096);
                if (act.path.len == 0) return error.Invalid;
            },
            .close, .reopen => {},
        }
        return act;
    }
};

// Bind a read-only preview to this session, workspace, PR and git snapshot.
// Never send remote URLs, local paths or raw git output back to the client.
const Checkout = struct {
    step: enum { origin, status, refs, fetch, fetched_head, create } = .origin,
    branch: Str = "",
    key: *const [32]u8 = undefined,
    binding: Str = "",
    origin: Str = "",
    token: Str = "",
    fetched: bool = false,

    fn command(co: Checkout, a: Allocator, n: i64, sha: Str) !Command {
        const args: []const Str = switch (co.step) {
            .origin => &.{ "remote", "get-url", "origin" },
            .status => &.{ "--no-optional-locks", "status", "--porcelain=v2", "--branch", "--untracked-files=normal", "--ignore-submodules=none", "--no-ahead-behind" },
            .refs => &.{ "for-each-ref", "--format=%(refname)", "--ignore-case", "refs/heads/pr" },
            // Ignore configured fetch refspecs: no existing branch should move.
            .fetch => try a.dupe(Str, &.{ "fetch", "--no-tags", "--no-recurse-submodules", "--refmap=", "origin", try fmt(a, "refs/pull/{d}/head", .{n}) }),
            .fetched_head => &.{ "rev-parse", "--verify", "FETCH_HEAD^{commit}" },
            // FETCH_HEAD can change after verification. Use the immutable reviewed ID.
            .create => try a.dupe(Str, &.{ "checkout", "-b", co.branch, "--no-overwrite-ignore", sha, "--" }),
        };
        return .{ .args = args };
    }

    fn conflicts(co: Checkout, refs: Str) bool {
        var lines = std.mem.tokenizeAny(u8, refs, "\r\n");
        while (lines.next()) |line| {
            const prefix = "refs/heads/";
            if (!std.mem.startsWith(u8, line, prefix)) return true;
            const ref = line[prefix.len..];
            if (std.ascii.eqlIgnoreCase(ref, "pr")) return true;
            if (std.ascii.startsWithIgnoreCase(ref, co.branch) and
                (ref.len == co.branch.len or ref[co.branch.len] == '/')) return true;
        }
        return false;
    }

    fn consume(co: *Checkout, q: *const Query, a: Allocator, bytes: Str, failed: bool) !?Result {
        const act = q.act.?;
        if (failed) {
            if (co.step == .origin) return error.Workspace;
            return q.rejected("Git checkout failed. Check the working tree and retry the preview.", "Git 检出失败，请检查工作树后重新预览。");
        }
        switch (co.step) {
            .origin => {
                const repo = parseGitHubRemote(bytes) orelse return error.Workspace;
                if (!std.ascii.eqlIgnoreCase(q.repo, repo)) return error.Workspace;
                co.origin = bytes;
                co.step = .status;
            },
            .status => {
                var lines = std.mem.tokenizeAny(u8, bytes, "\r\n");
                const oid = lines.next() orelse return error.Workspace;
                const branch = lines.next() orelse return error.Workspace;
                const oid_prefix = "# branch.oid ";
                const branch_prefix = "# branch.head ";
                if (!std.mem.startsWith(u8, oid, oid_prefix) or !validHex(oid[oid_prefix.len..], 40) or
                    !std.mem.startsWith(u8, branch, branch_prefix) or branch.len == branch_prefix.len) return error.Workspace;
                while (lines.next()) |line| {
                    if (!std.mem.startsWith(u8, line, "# "))
                        return q.rejected("Commit or stash local changes before checking out.", "请先提交或暂存到储藏区，再检出拉取请求。");
                }
                const Hmac = std.crypto.auth.hmac.sha2.HmacSha256;
                var mac = Hmac.init(co.key);
                mac.update(co.binding);
                mac.update("\x00");
                mac.update(co.origin);
                mac.update("\x00");
                mac.update(oid);
                mac.update("\x00");
                mac.update(branch);
                var digest: [Hmac.mac_length]u8 = undefined;
                mac.final(&digest);
                co.token = try fmt(a, "{s}", .{std.fmt.bytesToHex(digest, .lower)});
                if (act.action == .checkout and !eq(co.token, act.preview_token))
                    return q.rejected("Checkout changed. Review a new preview.", "检出状态已变化，请重新预览。");
                co.step = .refs;
            },
            .refs => {
                if (co.conflicts(bytes)) return q.rejected("Local branch conflict. Resolve it before checking out.", "本地分支名称冲突，请先解决冲突再检出。");
                if (act.action == .checkoutPreview) return .{ .preview = .{ .number = q.n, .branch = co.branch, .previewToken = co.token } };
                co.step = if (co.fetched) .create else .fetch;
            },
            .fetch => co.step = .fetched_head,
            .fetched_head => {
                if (!std.ascii.eqlIgnoreCase(std.mem.trim(u8, bytes, "\r\n"), act.head_sha))
                    return q.rejected("Pull request changed. Refresh and review it again.", "拉取请求已变化，请刷新后重新确认。");
                co.fetched = true;
                co.step = .origin;
            },
            .create => return .{ .act = .{ .ok = true, .number = q.n } },
        }
        return null;
    }
};

fn restNames(a: Allocator, v: Value, key: Str, leaf: Str) ![]const Str {
    const rows = nodesOf(v, key) orelse return &.{};
    var names_list: std.ArrayList(Str) = .empty;
    for (rows[0..@min(rows.len, 100)]) |row| {
        const name = text(get(row, leaf));
        if (name.len != 0) try names_list.append(a, name);
    }
    return names_list.items;
}

// messageHeadline is truncated by GitHub at 72 characters, so read the full
// message and keep its first line. parents lets the UI draw the commit graph.
const review_fields = "headRefOid head: commits(last:1) { nodes { commit { statusCheckRollup { contexts(first:1) { totalCount checkRunCountsByState { state count } statusContextCountsByState { state count } } } } } } closingIssuesReferences(first:10) { nodes { number title repository { nameWithOwner } } } commits(last:100) { pageInfo { hasPreviousPage } nodes { commit { oid abbreviatedOid message parents(first:8) { nodes { oid } } } } }";
const review_query = "query($owner:String!, $name:String!, $number:Int!) { repository(owner:$owner,name:$name) { pullRequest(number:$number) { " ++ review_fields ++ " } } }";
// Everything a page opens with in one round trip. REST answers the same with two,
// one after the other, and stays for what GitHub does not answer here.
const shared_fields = "id title body state updatedAt author { __typename login } labels(first:50) { nodes { name color } } assignees(first:20) { nodes { login } } milestone { title } ";
const pull_query = "query($owner:String!, $name:String!, $number:Int!) { repository(owner:$owner,name:$name) { pullRequest(number:$number) { " ++ shared_fields ++ "isDraft mergeable additions deletions changedFiles headRefName baseRefName headRepositoryOwner { login } reviewRequests(first:100) { nodes { requestedReviewer { ... on User { login } } } } " ++ review_fields ++ " } } }";
const issue_query = std.fmt.comptimePrint("query($owner:String!, $name:String!, $number:Int!) {{ repository(owner:$owner,name:$name) {{ issue(number:$number) {{ {s}comments(first:{d}) {{ pageInfo {{ hasNextPage }} nodes {{ body createdAt author {{ __typename login }} }} }} }} }} }}", .{ shared_fields, issue_page_size });

// Ends at the newest entry; `before` walks back from there. The sign-in asks for
// repo and read:user only. A field of Team needs read:org, and GitHub refuses the
// whole query over it even when no team was asked, so a team stays without a name.
const timeline_query =
    \\query($owner: String!, $name: String!, $number: Int!, $size: Int!, $before: String) {
    \\  repository(owner: $owner, name: $name) { pullRequest(number: $number) {
    \\    timelineItems(last: $size, before: $before, itemTypes: [PULL_REQUEST_COMMIT, ISSUE_COMMENT, PULL_REQUEST_REVIEW, LABELED_EVENT, UNLABELED_EVENT, READY_FOR_REVIEW_EVENT, CONVERT_TO_DRAFT_EVENT, CLOSED_EVENT, REOPENED_EVENT, MERGED_EVENT, HEAD_REF_FORCE_PUSHED_EVENT, REVIEW_REQUESTED_EVENT, ASSIGNED_EVENT, RENAMED_TITLE_EVENT]) {
    \\      pageInfo { hasPreviousPage startCursor }
    \\      nodes {
    \\        __typename
    \\        ... on PullRequestCommit { commit { oid messageHeadline committedDate author { name user { login } } statusCheckRollup { state } } }
    \\        ... on IssueComment { author { login } body createdAt url }
    \\        ... on PullRequestReview { author { login } body state submittedAt url comments(first: 30) { totalCount nodes { path line originalLine body author { login } createdAt replyTo { id } } } }
    \\        ... on LabeledEvent { actor { login } createdAt label { name } }
    \\        ... on UnlabeledEvent { actor { login } createdAt label { name } }
    \\        ... on ReadyForReviewEvent { actor { login } createdAt }
    \\        ... on ConvertToDraftEvent { actor { login } createdAt }
    \\        ... on ClosedEvent { actor { login } createdAt }
    \\        ... on ReopenedEvent { actor { login } createdAt }
    \\        ... on MergedEvent { actor { login } createdAt mergeRefName }
    \\        ... on HeadRefForcePushedEvent { actor { login } createdAt afterCommit { oid } }
    \\        ... on ReviewRequestedEvent { actor { login } createdAt requestedReviewer { ... on User { login } } }
    \\        ... on AssignedEvent { actor { login } createdAt assignee { ... on User { login } } }
    \\        ... on RenamedTitleEvent { actor { login } createdAt currentTitle }
    \\      }
    \\    }
    \\  } }
    \\}
;
// In the order of the REST file list, whose page numbers the patches are read by.
const files_query = "query($owner:String!, $name:String!, $number:Int!, $after:String) { repository(owner:$owner,name:$name) { pullRequest(number:$number) { files(first:100,after:$after) { pageInfo { hasNextPage endCursor } nodes { path additions deletions changeType viewerViewedState } } } } }";

fn actorOf(node: Value, key: Str) Str {
    return text(get(get(node, key), "login"));
}
fn event(a: Allocator, node: Value) !?Event {
    const kind = text(get(node, "__typename"));
    if (eq(kind, "PullRequestCommit")) {
        const commit = get(node, "commit");
        const author = get(commit, "author");
        return .{
            .kind = kind,
            .actor = first(actorOf(author, "user"), text(get(author, "name"))),
            .created = text(get(commit, "committedDate")),
            .text = text(get(commit, "messageHeadline")),
            .sha = text(get(commit, "oid")),
            .state = rollup(commit),
        };
    }
    if (eq(kind, "PullRequestReview")) {
        const comments = get(node, "comments");
        const rows = nodesOf(comments, "nodes") orelse &.{};
        const notes = try a.alloc(Note, @min(rows.len, 30));
        for (notes, rows[0..notes.len]) |*note, row| {
            const line = get(row, "line");
            const original = get(row, "originalLine");
            note.* = .{
                .path = text(get(row, "path")),
                .line = if (line == .integer) line.integer else if (original == .integer) original.integer else 0,
                .author = actorOf(row, "author"),
                .body = text(get(row, "body")),
                .created = text(get(row, "createdAt")),
                .reply = get(row, "replyTo") != .null,
            };
        }
        const total = get(comments, "totalCount");
        return .{
            .kind = kind,
            .actor = actorOf(node, "author"),
            .created = text(get(node, "submittedAt")),
            .body = text(get(node, "body")),
            .state = text(get(node, "state")),
            .url = text(get(node, "url")),
            .notes = notes,
            .moreNotes = total == .integer and total.integer > notes.len,
        };
    }
    if (eq(kind, "IssueComment")) return .{ .kind = kind, .actor = actorOf(node, "author"), .created = text(get(node, "createdAt")), .body = text(get(node, "body")), .url = text(get(node, "url")) };
    if (kind.len == 0) return null;
    const asked = get(node, "requestedReviewer");
    var about = text(get(get(node, "label"), "name"));
    for ([_]Str{ actorOf(node, "assignee"), text(get(asked, "login")), text(get(node, "currentTitle")), text(get(node, "mergeRefName")) }) |value| about = first(about, value);
    return .{ .kind = kind, .actor = actorOf(node, "actor"), .created = text(get(node, "createdAt")), .text = about, .sha = text(get(get(node, "afterCommit"), "oid")) };
}

// REST marks the accounts of apps, which GraphQL names by their type.
fn authorOf(a: Allocator, node: Value) !Str {
    const author = get(node, "author");
    const login = text(get(author, "login"));
    return if (eq(text(get(author, "__typename")), "Bot")) fmt(a, "{s}[bot]", .{login}) else login;
}

fn firstLine(text_value: Str) Str {
    const end = std.mem.indexOfAny(u8, text_value, "\r\n") orelse text_value.len;
    return text_value[0..end];
}

// A skipped or cancelled check does not count as failed, as on GitHub.
fn outcome(state: Str) enum { passed, failed, pending } {
    for ([_]Str{ "FAILURE", "ERROR", "TIMED_OUT", "ACTION_REQUIRED", "STARTUP_FAILURE" }) |name| if (eq(state, name)) return .failed;
    for ([_]Str{ "SUCCESS", "SKIPPED", "NEUTRAL", "CANCELLED", "STALE", "COMPLETED" }) |name| if (eq(state, name)) return .passed;
    return .pending;
}

fn addReviewInfo(a: Allocator, d: *Detail, repo: Str, response_data: Value) !void {
    const pr = get(get(get(response_data, "data"), "repository"), "pullRequest");
    if (!eq(d.headSha, text(get(pr, "headRefOid")))) return;
    if (childNodes(pr, "head")) |rows| if (rows.len != 0) {
        const contexts = get(get(get(rows[0], "commit"), "statusCheckRollup"), "contexts");
        const total = get(contexts, "totalCount");
        if (total == .integer) d.checksTotal = total.integer;
        for ([_]Str{ "checkRunCountsByState", "statusContextCountsByState" }) |key| {
            for (nodesOf(contexts, key) orelse &.{}) |row| {
                const n = get(row, "count");
                if (n != .integer) continue;
                switch (outcome(text(get(row, "state")))) {
                    .failed => d.checksFailed += n.integer,
                    .pending => d.checksPending += n.integer,
                    .passed => {},
                }
            }
        }
    };
    if (childNodes(pr, "closingIssuesReferences")) |rows| {
        var issues: std.ArrayList(Str) = .empty;
        for (rows[0..@min(rows.len, 10)]) |row| {
            const n = get(row, "number");
            if (n != .integer or n.integer <= 0) continue;
            const source = text(get(get(row, "repository"), "nameWithOwner"));
            const prefix = if (std.ascii.eqlIgnoreCase(source, repo)) "" else source;
            try issues.append(a, try fmt(a, "{s}#{d} {s}", .{ prefix, n.integer, text(get(row, "title")) }));
        }
        d.linkedIssues = issues.items;
    }
    if (childNodes(pr, "commits")) |rows| {
        var commits: std.ArrayList(Commit) = .empty;
        // GraphQL lists the commits oldest first. Show the newest commit first
        // so every parent sits below its child, as in the Git log graph.
        var i: usize = @min(rows.len, max_commits);
        while (i > 0) {
            i -= 1;
            const commit = get(rows[i], "commit");
            const sha = text(get(commit, "abbreviatedOid"));
            if (sha.len == 0) continue;
            var parents: std.ArrayList(Str) = .empty;
            if (childNodes(commit, "parents")) |prows| {
                for (prows[0..@min(prows.len, 8)]) |prow| {
                    const poid = text(get(prow, "oid"));
                    if (poid.len != 0) try parents.append(a, poid);
                }
            }
            try commits.append(a, .{
                .oid = text(get(commit, "oid")),
                .sha = sha,
                .message = firstLine(text(get(commit, "message"))),
                .parents = parents.items,
            });
        }
        d.commits = commits.items;
        d.moreCommits = flag(get(get(pr, "commits"), "pageInfo"), "hasPreviousPage");
    }
}

const Run = struct { id: i64, name: Str };
pub const Query = struct {
    stage: enum { capabilities, context, identity, detect_git, head, base, fetch, statuses, comments, review_info, runs, artifacts, checkout, publish_remote, publish_head, publish_oid, branch_head, branch_tracking, branch_base, branch_list, extras },
    mode: Mode,
    repo: Str,
    kind: Kind,
    state: State = .open,
    page: i64,
    n: i64,
    pr: i64 = 0,
    sha: Str = "HEAD",
    graphql: bool = false,
    graph_items: std.ArrayList(Item) = .empty,
    graph_viewer: Str = "",
    pull_cursor: ?Str = null,
    issue_cursor: ?Str = null,
    graph_more: bool = false,
    act: ?Act = null,
    checkout: Checkout = .{},
    zh: bool = false,
    found: ?Detail = null,
    check_items: []const Item = &.{},
    check_next: bool = false,
    file_items: std.ArrayList(Item) = .empty,
    logout_user: Str = "",
    compare_head: Str = "",
    compare_base: Str = "",
    // One commit of the pull request instead of all of them.
    commit: Str = "",
    cursor: Str = "",
    size: usize = timeline_size,
    runs: []const Run = &.{},
    branch_name: Str = "",
    branch_default: Str = "",
    // What a new pull request still gets after it was created, and what of it failed.
    extra: usize = 0,
    created: Outcome = .{ .ok = true },
    branch_published: bool = false,
    // Whether an answer that was kept will do, and the commit its patches are of.
    cached: bool = false,
    head_sha: Str = "",
    // What was read lacks something, so it is not kept.
    partial: bool = false,

    pub fn beginPublish(q: *Query, a: Allocator, key: *const [32]u8, context: Value, path: Str) !void {
        q.checkout.key = key;
        q.checkout.binding = try fmt(a, "publish\x00{s}\x00{d}\x00{s}\x00{s}\x00{s}", .{
            text(get(context, "contextID")), get(context, "generation").integer, path, q.repo, q.act.?.head,
        });
        q.stage = .publish_remote;
    }
    pub fn beginCheckout(q: *Query, a: Allocator, key: *const [32]u8, context: Value, path: Str) !void {
        const act = q.act.?;
        // A single safe component below pr/ makes parent/child collisions explicit.
        const suffix = try a.dupe(u8, act.head[0..@min(act.head.len, 200)]);
        for (suffix) |*ch| {
            if (!std.ascii.isAlphanumeric(ch.*) and ch.* != '_') ch.* = '-';
        }
        q.checkout.branch = try fmt(a, "pr/{d}-{s}", .{ q.n, suffix });
        q.checkout.key = key;
        q.checkout.binding = try fmt(a, "{s}\x00{d}\x00{s}\x00{s}\x00{d}\x00{s}\x00{s}", .{
            text(get(context, "contextID")),
            get(context, "generation").integer,
            path,
            q.repo,
            q.n,
            act.head,
            act.head_sha,
        });
        q.stage = .checkout;
    }
    pub fn parse(a: Allocator, p: Value, mode: Mode) !Query {
        if (mode == .account) {
            const action = text(get(p, "action"));
            var q = Query{ .stage = .identity, .mode = mode, .repo = "", .kind = .pulls, .page = 1, .n = 0 };
            if (eq(action, "status") or eq(action, "login") or eq(action, "wait")) return q;
            if (!eq(action, "logout")) return error.Invalid;
            q.logout_user = try strParam(p, "login", 39);
            if (!validLogin(q.logout_user)) return error.Invalid;
            return q;
        }
        if (mode == .branch) {
            return .{ .stage = .capabilities, .mode = .branch, .repo = "", .kind = .pulls, .page = 1, .n = 0 };
        }
        if (p != .object) return error.Invalid;
        const repo = try strParam(p, "repo", 140);
        if (repo.len != 0 and !validRepo(repo)) return error.Invalid;
        if (mode == .compare) {
            const head = try strParam(p, "head", 255);
            const base = try strParam(p, "base", 255);
            if (repo.len == 0 or !validRef(head) or (base.len != 0 and !validRef(base)) or eq(head, base)) return error.Invalid;
            return .{ .stage = if (base.len == 0) .base else .fetch, .mode = mode, .repo = repo, .kind = .pulls, .page = 1, .n = 0, .compare_head = head, .compare_base = base };
        }
        if (mode == .options or mode == .commits) {
            const head = try strParam(p, "head", 255);
            const base = try strParam(p, "base", 255);
            if (repo.len == 0 or (mode == .commits and (!validRef(head) or !validRef(base) or eq(head, base)))) return error.Invalid;
            return .{ .stage = .fetch, .mode = mode, .repo = repo, .kind = .pulls, .page = 1, .n = 0, .graphql = true, .compare_head = head, .compare_base = base };
        }
        const kind = if (mode == .act) Kind.pulls else std.meta.stringToEnum(Kind, text(get(p, "kind"))) orelse return error.Invalid;
        const state_text = try strParam(p, "state", 8);
        const state: State = if (state_text.len == 0) .open else std.meta.stringToEnum(State, state_text) orelse return error.Invalid;
        const page = try intParam(p, "page", 1);
        const n = try intParam(p, "number", 0);
        const pr = try intParam(p, "pr", 0);
        if (page < 1 or page > 10000 or n < 0 or n > max_id or pr < 0 or pr > max_id) return error.Invalid;
        if (mode == .detail and (n == 0 or kind == .inbox or kind == .timeline or kind == .artifacts or (kind == .files and pr == 0))) return error.Invalid;
        if (mode == .detail and kind == .patches) return error.Invalid;
        if (mode == .list and (kind == .timeline or kind == .artifacts or kind == .patches) and (n == 0 or repo.len == 0)) return error.Invalid;
        const commit = try strParam(p, "sha", 40);
        if (commit.len != 0 and ((kind != .files and kind != .patches) or !validHex(commit, 40))) return error.Invalid;
        const head_sha = if (kind == .patches) try strParam(p, "headSha", 40) else "";
        if (head_sha.len != 0 and !validHex(head_sha, 40)) return error.Invalid;
        if (mode == .list and (kind == .issues or kind == .inbox) and page > 1000 / page_size) return error.Invalid;
        if (mode == .list and kind == .files and n == 0) return error.Invalid;
        if (mode == .list and kind == .files and page != 1) return error.Invalid;
        var q = Query{ .stage = .capabilities, .mode = mode, .repo = repo, .kind = kind, .state = state, .page = page, .n = n, .pr = pr, .commit = commit, .cursor = try strParam(p, "before", 1024), .cached = flag(p, "cached"), .head_sha = head_sha };
        // A repository inbox is one GraphQL page of open PRs and issues with review state.
        if (mode == .list and kind == .inbox) {
            if (page != 1) return error.Invalid;
            q.graphql = true;
        }
        if (mode == .act) q.act = try Act.parse(a, p, n);
        if (q.act) |act| {
            if (act.action == .checkoutPreview or act.action == .checkout or act.action == .merge) {
                if (repo.len == 0) return error.Invalid;
                if (act.action != .merge) return q;
            }
            if (act.action == .publish or act.action == .publishPreview) {
                if (repo.len == 0) return error.Invalid;
                return q;
            }
        }
        if (q.repo.len != 0) q.selectStage();
        return q;
    }
    fn selectStage(q: *Query) void {
        q.stage = .fetch;
        if (q.mode == .detail and q.page > 1 and q.kind == .issues) {
            q.found = .{ .title = "", .body = "", .state = "", .url = "", .author = "" };
            q.stage = .comments;
        }
        if (q.mode == .list and (q.kind == .checks or q.kind == .artifacts) and q.n > 0) q.stage = .head;
        // The pull request knows its files without their patches, and which of them were viewed.
        if (q.mode == .list and ((q.kind == .files and q.commit.len == 0) or q.kind == .timeline)) q.graphql = true;
        if (q.mode == .detail and q.page == 1 and (q.kind == .pulls or q.kind == .issues)) q.graphql = true;
        if (q.act) |act| {
            if (act.action == .create and act.base.len == 0) q.stage = .base;
            if (act.action == .merge) q.stage = .head;
        }
    }
    fn endpoint(q: Query, a: Allocator) !Str {
        switch (q.stage) {
            .head => return fmt(a, "repos/{s}/pulls/{d}", .{ q.repo, q.n }),
            .base => return fmt(a, "repos/{s}", .{q.repo}),
            .statuses => return fmt(a, "repos/{s}/commits/{s}/status", .{ q.repo, q.sha }),
            .comments => return fmt(a, "repos/{s}/issues/{d}/comments?per_page={d}&page={d}", .{ q.repo, q.n, issue_page_size, q.page }),
            .runs => return fmt(a, "repos/{s}/actions/runs?head_sha={s}&per_page={d}", .{ q.repo, q.sha, max_runs }),
            .artifacts => return fmt(a, "repos/{s}/actions/runs/{d}/artifacts?per_page=100", .{ q.repo, q.runs[0].id }),
            else => {},
        }
        if (q.mode == .compare) return fmt(a, "repos/{s}/compare/{s}...{s}?per_page=10&page=1", .{ q.repo, q.compare_base, q.compare_head });
        if (q.act) |act| return switch (act.action) {
            .comment => fmt(a, "repos/{s}/issues/{d}/comments", .{ q.repo, q.n }),
            .review => fmt(a, "repos/{s}/pulls/{d}/reviews", .{ q.repo, q.n }),
            .merge => fmt(a, "repos/{s}/pulls/{d}/merge", .{ q.repo, q.n }),
            .create => fmt(a, "repos/{s}/pulls", .{q.repo}),
            .close, .reopen => fmt(a, "repos/{s}/issues/{d}", .{ q.repo, q.n }),
            .ready, .draft, .viewed, .unviewed => "graphql",
            .checkoutPreview, .checkout, .publishPreview, .publish => unreachable,
        };
        if (q.mode == .detail) return switch (q.kind) {
            .pulls, .issues => fmt(a, "repos/{s}/{s}/{d}", .{ q.repo, @tagName(q.kind), q.n }),
            .notifications => fmt(a, "notifications/threads/{d}", .{q.n}),
            .checks => fmt(a, "repos/{s}/check-runs/{d}", .{ q.repo, q.n }),
            // One file per page makes the page number the file's stable index.
            .files => if (q.commit.len != 0)
                fmt(a, "repos/{s}/commits/{s}?per_page=1&page={d}", .{ q.repo, q.commit, q.n })
            else
                fmt(a, "repos/{s}/pulls/{d}/files?per_page=1&page={d}", .{ q.repo, q.pr, q.n }),
            .inbox, .timeline, .artifacts, .patches => unreachable,
        };
        if (q.kind == .patches and q.commit.len == 0) return fmt(a, "repos/{s}/pulls/{d}/files?per_page={d}&page={d}", .{ q.repo, q.n, patch_page_size, q.page });
        if (q.kind == .patches) return fmt(a, "repos/{s}/commits/{s}?per_page={d}&page={d}", .{ q.repo, q.commit, patch_page_size, q.page });
        if (q.kind == .files) return fmt(a, "repos/{s}/commits/{s}?per_page={d}&page={d}", .{ q.repo, q.commit, commit_page_size, q.page });
        const path = switch (q.kind) {
            .pulls => try fmt(a, "repos/{s}/pulls?state={s}", .{ q.repo, @tagName(q.state) }),
            // The repository issues REST endpoint mixes issues with pull requests.
            .issues => switch (q.state) {
                .open => try fmt(a, "search/issues?q=repo%3A{s}+is%3Aissue+is%3Aopen&sort=updated&order=desc", .{q.repo}),
                .closed => try fmt(a, "search/issues?q=repo%3A{s}+is%3Aissue+is%3Aclosed&sort=updated&order=desc", .{q.repo}),
                .all => try fmt(a, "search/issues?q=repo%3A{s}+is%3Aissue&sort=updated&order=desc", .{q.repo}),
            },
            .notifications => try fmt(a, "repos/{s}/notifications?all=true", .{q.repo}),
            .checks => try fmt(a, "repos/{s}/commits/{s}/check-runs?filter=latest", .{ q.repo, q.sha }),
            .files, .patches, .timeline, .artifacts => unreachable,
            .inbox => if (q.repo.len == 0)
                try fmt(a, "search/issues?q=involves%3A%40me+is%3Aopen+archived%3Afalse&sort=updated&order=desc", .{})
            else
                try fmt(a, "search/issues?q=involves%3A%40me+is%3Aopen+repo%3A{s}&sort=updated&order=desc", .{q.repo}),
        };
        const sep: Str = if (std.mem.indexOfScalar(u8, path, '?') == null) "?" else "&";
        return fmt(a, "{s}{s}per_page={d}&page={d}", .{ path, sep, page_size, q.page });
    }
    pub fn git(q: Query, a: Allocator) !?Command {
        switch (q.stage) {
            .detect_git => return .{ .args = &.{ "remote", "get-url", "origin" } },
            .checkout => return try q.checkout.command(a, q.n, q.act.?.head_sha),
            .publish_remote => return .{ .args = &.{ "remote", "get-url", "--push", "--all", "origin" } },
            .publish_oid => return .{ .args = &.{ "rev-parse", "--verify", "HEAD^{commit}" } },
            .publish_head => return .{ .args = &.{ "symbolic-ref", "--quiet", "HEAD" } },
            .branch_head => return .{ .args = &.{ "symbolic-ref", "--quiet", "--short", "HEAD" } },
            .branch_tracking => return .{ .args = try a.dupe(Str, &.{ "rev-parse", "--verify", try fmt(a, "refs/remotes/origin/{s}", .{q.branch_name}) }) },
            .branch_base => return .{ .args = &.{ "symbolic-ref", "--short", "refs/remotes/origin/HEAD" } },
            // GitHub cannot order branches by age, and the newest are the likely ones.
            .branch_list => return .{ .args = &.{ "for-each-ref", "--sort=-committerdate", std.fmt.comptimePrint("--count={d}", .{max_branches}), "--format=%(refname:lstrip=3)", "refs/remotes/origin" } },
            else => {},
        }
        if (q.stage == .fetch and q.act != null and q.act.?.action == .publish) {
            return .{ .args = try a.dupe(Str, &.{ "push", "--no-follow-tags", "origin", try fmt(a, "{s}:refs/heads/{s}", .{ q.sha, q.act.?.head }) }) };
        }
        return null;
    }
    pub fn http(q: Query, a: Allocator) !Http {
        if (q.stage == .identity) return .{ .path = "user" };
        const json = std.json.Stringify.valueAlloc;
        if ((q.stage == .fetch and q.graphql) or q.stage == .review_info) {
            const slash = std.mem.indexOfScalar(u8, q.repo, '/') orelse return error.Invalid;
            const owner = q.repo[0..slash];
            const name = q.repo[slash + 1 ..];
            const cursor: ?Str = if (q.cursor.len == 0) null else q.cursor;
            const body = if (q.mode == .options)
                try json(a, .{ .query = options_query, .variables = .{ .owner = owner, .name = name } }, .{})
            else if (q.mode == .commits)
                try json(a, .{ .query = commits_query, .variables = .{ .owner = owner, .name = name, .base = try fmt(a, "refs/heads/{s}", .{q.compare_base}), .head = q.compare_head } }, .{})
            else if (q.stage == .review_info)
                try json(a, .{ .query = review_query, .variables = .{ .owner = owner, .name = name, .number = q.n } }, .{})
            else if (q.mode == .detail)
                try json(a, .{ .query = if (q.kind == .pulls) pull_query else issue_query, .variables = .{ .owner = owner, .name = name, .number = q.n } }, .{})
            else if (q.kind == .files)
                try json(a, .{ .query = files_query, .variables = .{ .owner = owner, .name = name, .number = q.n, .after = cursor } }, .{})
            else if (q.kind == .timeline)
                try json(a, .{ .query = timeline_query, .variables = .{ .owner = owner, .name = name, .number = q.n, .size = q.size, .before = cursor } }, .{})
            else
                try json(a, .{ .query = inbox_query, .variables = .{ .owner = owner, .name = name, .pullCursor = q.pull_cursor, .issueCursor = q.issue_cursor, .pulls = q.page == 1 or q.pull_cursor != null, .issues = q.page == 1 or q.issue_cursor != null } }, .{});
            return .{ .path = "graphql", .method = "POST", .body = body };
        }
        if (q.stage == .extras) return q.extraRequest(a);
        const path = try q.endpoint(a);
        if (q.stage != .fetch or q.act == null) return .{ .path = path };
        const act = q.act.?;
        const body = switch (act.action) {
            .comment => try json(a, .{ .body = act.body }, .{}),
            .review => if (act.head_sha.len != 0)
                // The comment belongs to the commit that was read, not to what was pushed since.
                try json(a, .{ .event = act.event, .body = act.body, .commit_id = act.head_sha }, .{})
            else
                try json(a, .{ .event = act.event, .body = act.body }, .{}),
            .merge => try json(a, .{ .merge_method = act.method, .sha = q.sha }, .{}),
            .create => try json(a, .{ .title = act.title, .head = act.head, .base = act.base, .body = act.body, .draft = act.draft }, .{}),
            .close, .reopen => try json(a, .{ .state = if (act.action == .close) @as(Str, "closed") else "open" }, .{}),
            .ready, .draft => try json(a, .{
                .query = try fmt(a, "mutation($id:ID!) {{ {s}(input:{{pullRequestId:$id}}) {{ pullRequest {{ number }} }} }}", .{act.action.mutation().?}),
                .variables = .{ .id = act.node_id },
            }, .{}),
            .viewed, .unviewed => try json(a, .{
                .query = try fmt(a, "mutation($id:ID!, $path:String!) {{ {s}(input:{{pullRequestId:$id,path:$path}}) {{ pullRequest {{ number }} }} }}", .{act.action.mutation().?}),
                .variables = .{ .id = act.node_id, .path = act.path },
            }, .{}),
            else => return error.Invalid,
        };
        const method: Str = switch (act.action) {
            .merge => "PUT",
            .close, .reopen => "PATCH",
            else => "POST",
        };
        return .{ .method = method, .path = path, .body = body };
    }
    /// cacheKey names what is read, or is empty for what is not kept. Everything
    /// of one pull request or issue starts with itemKey.
    pub fn cacheKey(q: Query, a: Allocator) !Str {
        if (q.repo.len == 0 or q.partial) return "";
        const item = try q.itemKey(a);
        if (q.mode == .detail and q.page == 1 and (q.kind == .pulls or q.kind == .issues)) return fmt(a, "{s}{s}", .{ item, @tagName(q.kind) });
        if (q.mode != .list) return "";
        return switch (q.kind) {
            .files => fmt(a, "{s}files/{s}", .{ item, q.commit }),
            // Without the commit an older patch could stand next to a newer list.
            .patches => if (q.commit.len + q.head_sha.len == 0) "" else fmt(a, "{s}patches/{s}/{s}/{d}", .{ item, q.commit, q.head_sha, q.page }),
            else => "",
        };
    }
    pub fn itemKey(q: Query, a: Allocator) !Str {
        // A new pull request, or a push, may concern any of them.
        if (q.n == 0) return "";
        const key = try fmt(a, "{s}#{d}/", .{ q.repo, q.n });
        return std.ascii.lowerString(key, key);
    }
    pub fn lasts(q: Query, result: Result) Lasts {
        if (q.kind == .patches or q.commit.len != 0) return .commit;
        // GitHub is still finding out whether it can be merged.
        return if (result == .detail and eq(result.detail.mergeable, "unknown")) .unsettled else .minute;
    }
    /// tooLarge is the answer when a page of patches does not fit in one response:
    /// none of them, so that the view reads them one by one.
    pub fn tooLarge(q: *Query) ?Result {
        if (q.kind != .patches or q.mode != .list) return null;
        q.partial = true;
        return .{ .patches = .{ .patches = &.{} } };
    }
    // shrink asks for fewer entries when a page of them is too large for one response.
    pub fn shrink(q: *Query) bool {
        if (q.mode == .detail and q.graphql) {
            q.graphql = false;
            return true;
        }
        if (q.kind != .timeline or q.size == 1) return false;
        q.size = if (q.size > 5) 5 else 1;
        return true;
    }
    pub fn consume(q: *Query, a: Allocator, bytes: Str, failed: bool, next: bool) !?Result {
        switch (q.stage) {
            .publish_remote => {
                const remote = std.mem.trim(u8, bytes, " \t\r\n");
                if (failed or std.mem.indexOfAny(u8, remote, "\r\n") != null or !std.ascii.eqlIgnoreCase(parseGitHubRemote(remote) orelse "", q.repo))
                    return q.rejected("Check the origin push URL before publishing.", "请核对 origin 推送地址后再发布。");
                if (std.ascii.startsWithIgnoreCase(remote, "http://") or std.ascii.startsWithIgnoreCase(remote, "git://")) return error.Workspace;
                q.checkout.origin = remote;
                q.stage = .publish_head;
                return null;
            },
            .publish_head => {
                const expected = try fmt(a, "refs/heads/{s}", .{q.act.?.head});
                if (failed or !eq(std.mem.trim(u8, bytes, "\r\n"), expected))
                    return q.rejected("The current branch changed. Reopen the form.", "当前分支已变化，请重新打开表单。");
                q.stage = .publish_oid;
                return null;
            },
            .publish_oid => {
                const oid = std.mem.trimEnd(u8, bytes, "\r\n");
                if (failed or !validHex(oid, 40)) return error.Workspace;
                const act = q.act.?;
                const Hmac = std.crypto.auth.hmac.sha2.HmacSha256;
                var mac = Hmac.init(q.checkout.key);
                mac.update(q.checkout.binding);
                mac.update("\x00");
                mac.update(q.checkout.origin);
                mac.update("\x00");
                mac.update(oid);
                var digest: [Hmac.mac_length]u8 = undefined;
                mac.final(&digest);
                const proof = try fmt(a, "{s}", .{std.fmt.bytesToHex(digest, .lower)});
                if (act.action == .publishPreview) return .{ .publication = .{ .branch = act.head, .headSha = oid, .previewToken = proof } };
                if (!eq(proof, act.preview_token)) return q.rejected("Branch changed. Preview again.", "分支已变化，请重新预览。");
                // Push the reviewed object, never a mutable ref or an implicit refspec.
                q.sha = oid;
                q.stage = .fetch;
                return null;
            },
            .branch_head => {
                if (failed) return .{ .branch = .{ .branch = "", .published = false, .base = "" } };
                const name = std.mem.trim(u8, bytes, " \t\r\n");
                if (name.len == 0 or eq(name, "HEAD") or !validRef(name)) {
                    return .{ .branch = .{ .branch = "", .published = false, .base = "" } };
                }
                q.branch_name = name;
                q.stage = .branch_tracking;
                return null;
            },
            .branch_tracking => {
                const upstream = std.mem.trim(u8, bytes, " \t\r\n");
                q.branch_published = !failed and validHex(upstream, 40);
                q.stage = .branch_base;
                return null;
            },
            .branch_base => {
                var base_name: Str = "";
                if (!failed) {
                    const raw = std.mem.trim(u8, bytes, " \t\r\n");
                    const trimmed = if (std.mem.startsWith(u8, raw, "origin/")) raw["origin/".len..] else raw;
                    if (validRef(trimmed)) base_name = trimmed;
                }
                q.branch_default = base_name;
                q.stage = .branch_list;
                return null;
            },
            .branch_list => {
                var names_found: std.ArrayList(Str) = .empty;
                var lines = std.mem.tokenizeAny(u8, if (failed) "" else bytes, "\r\n");
                while (lines.next()) |name| if (!eq(name, "HEAD") and validRef(name)) try names_found.append(a, name);
                return .{ .branch = .{ .branch = q.branch_name, .published = q.branch_published, .base = q.branch_default, .branches = names_found.items } };
            },
            .extras => return q.extraDone(a, bytes, failed),
            .detect_git => {
                if (!failed) {
                    if (parseGitHubRemote(bytes)) |repo| {
                        q.repo = repo;
                        q.selectStage();
                        return null;
                    }
                }
                if (q.mode == .list and q.kind == .inbox and q.repo.len == 0) {
                    q.graphql = false;
                    q.stage = .fetch;
                    return null;
                }
                return error.Workspace;
            },
            .checkout => return q.checkout.consume(q, a, bytes, failed),
            else => {},
        }
        if (q.stage == .fetch) if (q.act) |act| {
            const result = try q.finish(a, act, bytes, failed);
            if (act.action != .create or !result.act.ok) return result;
            q.created = .{ .ok = true, .number = result.act.number, .url = try a.dupe(u8, result.act.url) };
            q.stage = .extras;
            return q.nextExtra();
        };
        if (q.stage == .fetch and q.graphql and q.mode == .detail) {
            if (!failed) if (try q.whole(a, bytes)) |d| return .{ .detail = d };
            q.graphql = false;
            return null;
        }
        if (q.stage == .fetch and q.graphql) {
            if (failed) return error.Upstream;
            const v = rpc.parse(a, bytes) catch |err| return if (err == error.Limit) error.Limit else error.Response;
            if (scopesMissing(v)) return error.Scope;
            if (q.mode == .options) return try options(a, v);
            if (q.mode == .commits) return try commitsBetween(a, v);
            return switch (q.kind) {
                .files => q.changed(a, v),
                .timeline => q.history(a, v),
                else => graphqlInbox(q, a, v),
            };
        }
        if (q.stage == .review_info) {
            // Optional GraphQL information cannot invalidate the REST conversation.
            var d = q.found.?;
            q.partial = failed;
            if (!failed) {
                const graph = rpc.parse(a, bytes) catch {
                    q.partial = true;
                    return .{ .detail = d };
                };
                try addReviewInfo(a, &d, q.repo, graph);
            }
            return .{ .detail = d };
        }
        if (failed) {
            // A legacy commit-status read failure must not hide check-runs already loaded.
            if (q.stage == .statuses) {
                return .{ .list = .{ .repo = q.repo, .items = q.check_items, .hasNext = q.check_next } };
            }
            return error.Upstream;
        }
        // The files of a commit keep only normalized metadata, never the patches or JSON trees.
        var scratch = std.heap.ArenaAllocator.init(std.heap.page_allocator);
        defer scratch.deinit();
        const parser = if ((q.kind == .files or q.kind == .patches) and q.mode == .list) scratch.allocator() else a;
        const v = rpc.parse(parser, bytes) catch |err| return if (err == error.Limit) error.Limit else error.Response;
        if (q.mode == .compare and q.stage == .fetch) return try comparison(a, q.compare_base, v, next);
        switch (q.stage) {
            .head => {
                const sha = text(get(get(v, "head"), "sha"));
                if (!validHex(sha, 40) or try number(get(v, "number")) != q.n) return error.Response;
                if (q.act) |act| {
                    const draft = get(v, "draft");
                    const merged = get(v, "merged");
                    const mergeable = get(v, "mergeable");
                    if (!eq(text(get(v, "state")), "open") or draft != .bool or draft.bool or
                        merged != .bool or merged.bool or get(v, "merged_at") != .null or
                        mergeable != .bool or !mergeable.bool or !std.ascii.eqlIgnoreCase(sha, act.head_sha))
                        return q.rejected("Pull request changed or is not ready to merge. Refresh and review it again.", "拉取请求已变化或暂不可合并，请刷新后重新确认。");
                }
                q.sha = sha;
                q.stage = if (q.kind == .artifacts) .runs else .fetch;
                return null;
            },
            .base => {
                const base = text(get(v, "default_branch"));
                if (!validRef(base)) return error.Response;
                if (q.mode == .compare) {
                    if (eq(base, q.compare_head)) return error.Invalid;
                    q.compare_base = base;
                    q.stage = .fetch;
                    return null;
                }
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
                q.found = d;
                return .{ .detail = d };
            },
            .runs => {
                const rows = nodesOf(v, "workflow_runs") orelse return error.Response;
                var runs: std.ArrayList(Run) = .empty;
                for (rows[0..@min(rows.len, max_runs)]) |row| {
                    // A skipped run has produced nothing.
                    if (eq(text(get(row, "conclusion")), "skipped")) continue;
                    try runs.append(a, .{ .id = try number(get(row, "id")), .name = text(get(row, "name")) });
                }
                return q.nextRun(runs.items);
            },
            .artifacts => {
                const rows = nodesOf(v, "artifacts") orelse return error.Response;
                const run = q.runs[0];
                for (rows) |row| {
                    const id = try number(get(row, "id"));
                    try q.file_items.append(a, .{
                        .number = id,
                        .title = try string(row, "name"),
                        .state = if (flag(row, "expired")) "expired" else "available",
                        .url = try fmt(a, "https://github.com/{s}/actions/runs/{d}/artifacts/{d}", .{ q.repo, run.id, id }),
                        .author = run.name,
                        .updatedAt = try string(row, "created_at"),
                        .size = try countField(row, "size_in_bytes"),
                    });
                }
                return q.nextRun(q.runs[1..]);
            },
            .statuses => {
                var merged: std.ArrayList(Item) = .empty;
                try merged.appendSlice(a, q.check_items);
                const statuses = get(v, "statuses");
                if (statuses == .array) {
                    var idx: i64 = 1;
                    for (statuses.array.items) |row| {
                        if (merged.items.len >= 200) break;
                        const ctx_name = text(get(row, "context"));
                        const st = text(get(row, "state"));
                        if (ctx_name.len == 0 or st.len == 0) continue;
                        const id = number(get(row, "id")) catch idx;
                        idx += 1;
                        try merged.append(a, .{
                            .number = id,
                            .title = ctx_name,
                            .state = st,
                            .url = text(get(row, "target_url")),
                            .author = text(get(row, "description")),
                        });
                    }
                }
                return .{ .list = .{ .repo = q.repo, .items = merged.items, .hasNext = q.check_next } };
            },
            .fetch => {},
            else => return error.Response,
        }
        if (q.mode == .detail) return q.detail(a, v);
        if (q.kind == .patches) return .{ .patches = .{ .patches = try q.patchesOf(a, if (q.commit.len != 0) get(v, "files") else v) } };
        const rows = switch (q.kind) {
            .checks => get(v, "check_runs"),
            .issues, .inbox => get(v, "items"),
            .files => get(v, "files"),
            else => v,
        };
        if (rows != .array) return error.Response;
        if (q.kind == .files) {
            if (rows.array.items.len > commit_page_size) return error.Limit;
            for (rows.array.items) |row| {
                // The file's number is its 1-based index across every page so
                // the single-file detail endpoint (per_page=1&page=n) can find it.
                try q.file_items.append(a, try q.file(a, row, @intCast(q.file_items.items.len + 1)));
            }
            if (next and q.file_items.items.len < max_files) {
                q.page += 1;
                return null;
            }
            if (next) for (q.file_items.items) |*it| {
                it.partial = true;
            };
            return .{ .list = .{ .repo = q.repo, .items = q.file_items.items, .hasNext = false } };
        }
        if (rows.array.items.len > page_size) return error.Limit;
        const incomplete = get(v, "incomplete_results");
        if (incomplete == .bool and incomplete.bool) return error.Upstream;
        const items = try a.alloc(Item, rows.array.items.len);
        for (rows.array.items, 0..) |row, i| {
            items[i] = try q.normalize(a, row);
        }
        if (q.kind == .checks and q.page == 1) {
            q.check_items = items;
            q.check_next = next;
            q.stage = .statuses;
            return null;
        }
        return .{ .list = .{ .repo = q.repo, .items = items, .hasNext = next } };
    }
    fn nextRun(q: *Query, runs: []const Run) ?Result {
        q.runs = runs;
        if (runs.len == 0) return .{ .list = .{ .repo = q.repo, .items = q.file_items.items, .hasNext = false } };
        q.stage = .artifacts;
        return null;
    }
    fn changed(q: *Query, a: Allocator, v: Value) !?Result {
        const files = get(get(get(get(v, "data"), "repository"), "pullRequest"), "files");
        const rows = nodesOf(files, "nodes") orelse return error.Upstream;
        if (rows.len > file_page_size) return error.Limit;
        for (rows) |row| {
            const path = text(get(row, "path"));
            const change = text(get(row, "changeType"));
            if (path.len == 0 or change.len == 0) return error.Response;
            const state = try std.ascii.allocLowerString(a, if (eq(change, "DELETED")) "REMOVED" else change);
            try q.file_items.append(a, .{
                .number = @intCast(q.file_items.items.len + 1),
                .title = path,
                .state = state,
                .author = "",
                .url = try fmt(a, "https://github.com/{s}/pull/{d}/files", .{ q.repo, q.n }),
                .additions = changedLines(row, "additions"),
                .deletions = changedLines(row, "deletions"),
                .viewed = eq(text(get(row, "viewerViewedState")), "VIEWED"),
            });
        }
        const info = get(files, "pageInfo");
        const next = text(get(info, "endCursor"));
        const more = flag(info, "hasNextPage");
        if (more and q.file_items.items.len < max_files and next.len != 0 and next.len <= 1024 and !eq(next, q.cursor)) {
            q.cursor = next;
            return null;
        }
        if (more) for (q.file_items.items) |*it| {
            it.partial = true;
        };
        return .{ .list = .{ .repo = q.repo, .items = q.file_items.items, .hasNext = false } };
    }
    // The patches outlive the parsed response, so they are copied.
    fn patchesOf(q: *const Query, a: Allocator, rows: Value) ![]const FilePatch {
        if (rows != .array) return error.Response;
        if (rows.array.items.len > patch_page_size) return error.Limit;
        const out = try a.alloc(FilePatch, rows.array.items.len);
        for (out, rows.array.items, 1..) |*to, row, i| {
            const title = try string(row, "filename");
            if (title.len == 0) return error.Response;
            to.* = .{ .number = (q.page - 1) * patch_page_size + @as(i64, @intCast(i)), .title = try a.dupe(u8, title), .body = try a.dupe(u8, try string(row, "patch")) };
        }
        return out;
    }
    // The detail of pull_query or issue_query, or null when GitHub did not answer it whole.
    fn whole(q: *const Query, a: Allocator, bytes: Str) !?Detail {
        const v = rpc.parse(a, bytes) catch return null;
        const errors = get(v, "errors");
        if (errors == .array and !onlyChecksMissing(errors.array.items)) return null;
        const pull = q.kind == .pulls;
        const node = get(get(get(v, "data"), "repository"), if (pull) "pullRequest" else "issue");
        const title = text(get(node, "title"));
        const state = lowerState(text(get(node, "state")));
        if (title.len == 0 or state.len == 0) return null;
        var d = Detail{
            .id = text(get(node, "id")),
            .title = title,
            .body = text(get(node, "body")),
            .state = if (flag(node, "isDraft") and eq(state, "open")) "draft" else state,
            .url = try fmt(a, "https://github.com/{s}/{s}/{d}", .{ q.repo, if (pull) @as(Str, "pull") else "issues", q.n }),
            .author = try authorOf(a, node),
            .updatedAt = text(get(node, "updatedAt")),
            .labels = try names(a, node, "labels", "name"),
            .labelColors = try names(a, node, "labels", "color"),
            .assignees = try names(a, node, "assignees", "login"),
            .milestone = text(get(get(node, "milestone"), "title")),
        };
        if (!pull) {
            const comments = get(node, "comments");
            const rows = nodesOf(comments, "nodes") orelse return null;
            const out = try a.alloc(Comment, @min(rows.len, issue_page_size));
            for (out, rows[0..out.len]) |*to, row| to.* = .{ .author = try authorOf(a, row), .body = text(get(row, "body")), .created = text(get(row, "createdAt")) };
            d.comments = out;
            d.moreComments = flag(get(comments, "pageInfo"), "hasNextPage");
            return d;
        }
        d.headSha = text(get(node, "headRefOid"));
        if (!validHex(d.headSha, 40)) return null;
        d.headRef = text(get(node, "headRefName"));
        d.baseRef = text(get(node, "baseRefName"));
        const owner = text(get(get(node, "headRepositoryOwner"), "login"));
        d.branch = try fmt(a, "{s}{s}{s} → {s}", .{ owner, if (owner.len == 0) "" else ":", d.headRef, d.baseRef });
        d.reviewers = try askedReviewers(a, node);
        d.additions = changedLines(node, "additions");
        d.deletions = changedLines(node, "deletions");
        d.changedFiles = changedLines(node, "changedFiles");
        const mergeable = text(get(node, "mergeable"));
        d.mergeable = if (eq(mergeable, "MERGEABLE")) "mergeable" else if (eq(mergeable, "CONFLICTING")) "conflicting" else if (eq(d.state, "open")) "unknown" else "";
        try addReviewInfo(a, &d, q.repo, v);
        return d;
    }
    fn history(q: *Query, a: Allocator, v: Value) !?Result {
        const items = get(get(get(get(v, "data"), "repository"), "pullRequest"), "timelineItems");
        const rows = nodesOf(items, "nodes") orelse return error.Upstream;
        if (rows.len > q.size) return error.Limit;
        var events: std.ArrayList(Event) = .empty;
        for (rows) |row| if (try event(a, row)) |e| try events.append(a, e);
        const info = get(items, "pageInfo");
        const more = flag(info, "hasPreviousPage");
        const start = text(get(info, "startCursor"));
        return .{ .timeline = .{ .events = events.items, .before = if (more and start.len <= 1024) start else "" } };
    }
    fn detail(q: *Query, a: Allocator, v: Value) !?Result {
        if (q.kind == .files) {
            const rows = if (q.commit.len != 0) get(v, "files") else v;
            if (rows != .array or rows.array.items.len != 1) return error.Response;
            const row = rows.array.items[0];
            const item = try q.file(a, row, q.n);
            return .{ .detail = .{ .title = item.title, .body = try string(row, "patch"), .state = item.state, .url = item.url, .author = "", .headRef = item.oldPath, .additions = item.additions, .deletions = item.deletions } };
        }
        const item = try q.normalize(a, v);
        if (item.number != q.n) return error.Response;
        const content = switch (q.kind) {
            .checks => first(try string(get(v, "output"), "summary"), try string(get(v, "output"), "text")),
            .notifications => try string(v, "reason"),
            else => try string(v, "body"),
        };
        var d = Detail{ .title = item.title, .body = content, .state = item.state, .url = item.url, .author = item.author };
        d.updatedAt = try string(v, "updated_at");
        d.id = text(get(v, "node_id"));
        d.assignees = try restNames(a, v, "assignees", "login");
        d.milestone = text(get(get(v, "milestone"), "title"));
        d.reviewers = try restNames(a, v, "requested_reviewers", "login");
        const raw_labels = get(v, "labels");
        if (raw_labels == .array and raw_labels.array.items.len <= 50) {
            const labels = try a.alloc(Str, raw_labels.array.items.len);
            for (raw_labels.array.items, labels) |row, *label| label.* = try string(row, "name");
            d.labels = labels;
            d.labelColors = try restNames(a, v, "labels", "color");
        }
        if (q.kind == .pulls) {
            const merged = get(v, "merged");
            const draft = get(v, "draft");
            if (merged == .bool and merged.bool) d.state = "merged" else if (draft == .bool and draft.bool and eq(d.state, "open")) d.state = "draft";
            d.branch = try fmt(a, "{s} → {s}", .{ try string(get(v, "head"), "label"), try string(get(v, "base"), "ref") });
            d.headRef = text(get(get(v, "head"), "ref"));
            d.headSha = text(get(get(v, "head"), "sha"));
            d.baseRef = text(get(get(v, "base"), "ref"));
            d.additions = changedLines(v, "additions");
            d.deletions = changedLines(v, "deletions");
            d.changedFiles = changedLines(v, "changed_files");
            const mergeable = get(v, "mergeable");
            d.mergeable = if (mergeable == .bool) (if (mergeable.bool) "mergeable" else "conflicting") else if (eq(d.state, "open")) "unknown" else "";
        }
        if (q.kind != .pulls and q.kind != .issues) return .{ .detail = d };
        // The history of a pull request is a list of its own.
        if (q.kind == .pulls and !validHex(d.headSha, 40)) return .{ .detail = d };
        q.found = d;
        q.stage = if (q.kind == .pulls) .review_info else .comments;
        return null;
    }
    fn rejected(q: *const Query, en: Str, zh: Str) Result {
        return .{ .act = .{ .ok = false, .number = q.n, .message = if (q.zh) zh else en } };
    }
    const extras = [_]struct { en: Str, zh: Str }{ .{ .en = "labels", .zh = "标签" }, .{ .en = "assignees and milestone", .zh = "指派和里程碑" }, .{ .en = "reviewers", .zh = "评审人" } };
    // The pull request exists by now, so what fails here is reported with it and never retried.
    fn nextExtra(q: *Query) ?Result {
        const act = q.act.?;
        while (q.extra < extras.len) : (q.extra += 1) if (switch (q.extra) {
            0 => act.labels.len,
            1 => act.assignees.len + @intFromBool(act.milestone != 0),
            else => act.reviewers.len,
        } != 0) return null;
        return .{ .act = q.created };
    }
    fn extraRequest(q: Query, a: Allocator) !Http {
        const json = std.json.Stringify.valueAlloc;
        const act = q.act.?;
        return switch (q.extra) {
            0 => .{ .method = "POST", .path = try fmt(a, "repos/{s}/issues/{d}/labels", .{ q.repo, q.created.number }), .body = try json(a, .{ .labels = act.labels }, .{}) },
            1 => .{ .method = "PATCH", .path = try fmt(a, "repos/{s}/issues/{d}", .{ q.repo, q.created.number }), .body = try json(a, .{
                .assignees = if (act.assignees.len == 0) null else act.assignees,
                .milestone = if (act.milestone == 0) null else act.milestone,
            }, .{ .emit_null_optional_fields = false }) },
            else => .{ .method = "POST", .path = try fmt(a, "repos/{s}/pulls/{d}/requested_reviewers", .{ q.repo, q.created.number }), .body = try json(a, .{ .reviewers = act.reviewers }, .{}) },
        };
    }
    fn extraDone(q: *Query, a: Allocator, bytes: Str, failed: bool) !?Result {
        if (failed) {
            const what = if (q.zh) extras[q.extra].zh else extras[q.extra].en;
            const why = std.mem.trimEnd(u8, clipped(text(get(rpc.parse(a, bytes) catch Value.null, "message")), 120), " .");
            const before = q.created.message;
            q.created.message = if (q.zh)
                try fmt(a, "{s}{s}没有设置成功{s}{s}。", .{ before, what, if (why.len == 0) "" else "：", why })
            else
                try fmt(a, "{s}{s}Could not set the {s}{s}{s}.", .{ before, if (before.len == 0) "" else " ", what, if (why.len == 0) "" else ": ", why });
        }
        q.extra += 1;
        return q.nextExtra();
    }
    fn finish(q: *Query, a: Allocator, act: Act, bytes: Str, failed: bool) !Result {
        if (act.action == .publish) return .{ .act = .{ .ok = !failed, .number = q.n } };
        const v = rpc.parse(a, bytes) catch Value.null;
        const merged = get(v, "merged");
        const not_merged = act.action == .merge and (merged != .bool or !merged.bool);
        const errors = get(v, "errors");
        // GraphQL answers 200 to a mutation it refuses.
        const refused = if (act.action.mutation()) |name| (errors == .array and errors.array.items.len != 0) or
            !sameNumber(get(get(get(get(v, "data"), name), "pullRequest"), "number"), q.n) else false;
        if (failed or not_merged or refused) {
            // Surface GitHub's own reason (e.g. "Pull Request is not mergeable").
            var message = try string(v, "message");
            if (errors == .array and errors.array.items.len > 0) message = first(text(get(errors.array.items[0], "message")), message);
            if (message.len > 512) message = message[0..512];
            if (!std.unicode.utf8ValidateSlice(message)) message = "";
            if (not_merged and message.len == 0) return q.rejected("GitHub did not confirm the merge. Refresh the pull request.", "GitHub 未确认合并，请刷新拉取请求。");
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
            .title = try a.dupe(u8, name),
            .state = try a.dupe(u8, status),
            .author = "",
            .url = try fmt(a, "https://github.com/{s}/pull/{d}/files", .{ q.repo, if (q.mode == .detail) q.pr else q.n }),
            .additions = add.integer,
            .deletions = del.integer,
            .oldPath = try a.dupe(u8, try string(v, "previous_filename")),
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
                if (q.kind == .inbox) item.repo = repo;
                item.pull = q.kind == .pulls or pull;
                if (item.pull) {
                    item.headRef = try string(get(v, "head"), "ref");
                    item.baseRef = try string(get(v, "base"), "ref");
                    const merged = get(v, "merged_at");
                    if (merged == .string and merged.string.len != 0) item.state = "merged";
                    item.draft = flag(v, "draft") and eq(item.state, "open");
                    if (item.draft) item.state = "draft";
                }
            },
            .checks => {
                item.title = try string(v, "name");
                item.state = first(try string(v, "conclusion"), try string(v, "status"));
                item.author = try string(get(v, "app"), "name");
                const details_url = text(get(v, "details_url"));
                item.url = if (std.mem.startsWith(u8, details_url, "https://") or std.mem.startsWith(u8, details_url, "http://"))
                    details_url
                else
                    try fmt(a, "{s}/runs/{d}", .{ base, n });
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
            .files, .patches, .timeline, .artifacts => unreachable,
        }
        if (item.title.len == 0 or item.state.len == 0) return error.Response;
        return item;
    }
};

// One page of a repository's open pull requests and issues with the viewer's
// review state, the same shape the editor's old inbox read from Core.
const inbox_query =
    \\query ListRepositoryInbox($owner: String!, $name: String!, $pullCursor: String, $issueCursor: String, $pulls: Boolean!, $issues: Boolean!) {
    \\  viewer { login }
    \\  repository(owner: $owner, name: $name) {
    \\    pullRequests(first: 10, after: $pullCursor, states: OPEN, orderBy: {field: UPDATED_AT, direction: DESC}) @include(if: $pulls) {
    \\      pageInfo { hasNextPage endCursor }
    \\      nodes {
    \\        number title state url updatedAt isDraft headRefOid headRefName baseRefName additions deletions mergeable
    \\        author { login }
    \\        assignees(first: 10) { pageInfo { hasNextPage } nodes { login } }
    \\        labels(first: 20) { pageInfo { hasNextPage } nodes { name color } }
    \\        reviewRequests(first: 100) { pageInfo { hasNextPage } nodes { requestedReviewer { ... on User { login } } } }
    \\        reviews(last: 100) { pageInfo { hasPreviousPage } nodes { author { login } state submittedAt commit { oid } } }
    \\        commits(last: 1) { nodes { commit { statusCheckRollup { state } } } }
    \\      }
    \\    }
    \\    issues(first: 10, after: $issueCursor, states: OPEN, orderBy: {field: UPDATED_AT, direction: DESC}) @include(if: $issues) {
    \\      pageInfo { hasNextPage endCursor }
    \\      nodes {
    \\        number title state url updatedAt author { login }
    \\        assignees(first: 10) { pageInfo { hasNextPage } nodes { login } }
    \\        labels(first: 20) { pageInfo { hasNextPage } nodes { name color } }
    \\      }
    \\    }
    \\  }
    \\}
;

fn sameNumber(v: Value, n: i64) bool {
    return v == .integer and v.integer == n;
}
fn flag(v: Value, key: Str) bool {
    const x = get(v, key);
    return x == .bool and x.bool;
}
fn nodesOf(v: Value, key: Str) ?[]const Value {
    const n = get(v, key);
    return if (n == .array) n.array.items else null;
}
// `parent.<key>.nodes` from a GraphQL connection object.
fn childNodes(parent: Value, key: Str) ?[]const Value {
    return nodesOf(get(parent, key), "nodes");
}
fn loginIs(user: Value, viewer: Str) bool {
    const login = text(get(user, "login"));
    return login.len != 0 and std.ascii.eqlIgnoreCase(login, viewer);
}
fn lowerState(value: Str) Str {
    if (std.ascii.eqlIgnoreCase(value, "OPEN")) return "open";
    if (std.ascii.eqlIgnoreCase(value, "CLOSED")) return "closed";
    if (std.ascii.eqlIgnoreCase(value, "MERGED")) return "merged";
    return value;
}
fn names(a: Allocator, parent: Value, key: Str, leaf: Str) ![]const Str {
    const nodes = childNodes(parent, key) orelse return &.{};
    var list: std.ArrayList(Str) = .empty;
    for (nodes) |node| {
        const value = text(get(node, leaf));
        if (value.len != 0) try list.append(a, value);
    }
    return list.items;
}
// Who was asked for a review. Teams have no login.
fn askedReviewers(a: Allocator, node: Value) ![]const Str {
    var list: std.ArrayList(Str) = .empty;
    for (childNodes(node, "reviewRequests") orelse &.{}) |row| {
        const login = text(get(get(row, "requestedReviewer"), "login"));
        if (login.len != 0) try list.append(a, login);
    }
    return list.items;
}
const Review = struct { state: Str, submitted: Str, sha: Str };
fn reviewStatus(a: Allocator, node: Value, viewer: Str, partial: *bool) !Str {
    const head = text(get(node, "headRefOid"));
    const requests = childNodes(node, "reviewRequests") orelse &.{};
    var requested = false;
    for (requests) |r| if (loginIs(get(r, "requestedReviewer"), viewer)) {
        requested = true;
    };
    const review_nodes = childNodes(node, "reviews") orelse &.{};
    var reviews: std.ArrayList(Review) = .empty;
    for (review_nodes) |r| {
        if (!loginIs(get(r, "author"), viewer)) continue;
        const submitted = text(get(r, "submittedAt"));
        const state = text(get(r, "state"));
        if (submitted.len == 0) continue;
        if (!eq(state, "APPROVED") and !eq(state, "CHANGES_REQUESTED") and !eq(state, "COMMENTED") and !eq(state, "DISMISSED")) continue;
        try reviews.append(a, .{ .state = state, .submitted = submitted, .sha = text(get(get(r, "commit"), "oid")) });
    }
    var i: usize = 1;
    while (i < reviews.items.len) : (i += 1) {
        const cur = reviews.items[i];
        var j = i;
        while (j > 0 and std.mem.order(u8, reviews.items[j - 1].submitted, cur.submitted) == .gt) : (j -= 1) {
            reviews.items[j] = reviews.items[j - 1];
        }
        reviews.items[j] = cur;
    }
    var decision: ?Review = null;
    var k = reviews.items.len;
    while (k > 0) {
        k -= 1;
        if (!eq(reviews.items[k].state, "COMMENTED")) {
            decision = reviews.items[k];
            break;
        }
    }
    const latest: ?Review = decision orelse if (reviews.items.len != 0) reviews.items[reviews.items.len - 1] else null;
    const requests_more = flag(get(get(node, "reviewRequests"), "pageInfo"), "hasNextPage");
    const reviews_prev = flag(get(get(node, "reviews"), "pageInfo"), "hasPreviousPage");
    if (requests_more or reviews_prev) partial.* = true;
    const sha: Str = if (latest) |l| l.sha else "";
    const changed = sha.len != 0 and head.len != 0 and !std.ascii.eqlIgnoreCase(sha, head);
    if (flag(node, "isDraft")) return "draft";
    if (reviews.items.len == 0 and requested) return "reviewRequested";
    if (!requested and requests_more) return "unknown";
    if (!requested and reviews_prev and decision == null) return "unknown";
    if (reviews.items.len == 0 and !requested) return "none";
    if (reviews.items.len != 0 and requested) return "reReviewRequested";
    if (reviews.items.len != 0 and !requested and changed) return "updatedSinceReview";
    if (reviews.items.len != 0 and !requested and !changed) {
        if (latest != null and eq(latest.?.state, "CHANGES_REQUESTED") and sha.len != 0) return "waitingForAuthor";
        if (sha.len == 0 or (latest != null and eq(latest.?.state, "DISMISSED"))) return "unknown";
        return "reviewed";
    }
    return "unknown";
}
fn checkState(node: Value) Str {
    const commits = childNodes(node, "commits") orelse return "";
    if (commits.len == 0) return "";
    return rollup(get(commits[0], "commit"));
}
fn rollup(commit: Value) Str {
    const state = text(get(get(commit, "statusCheckRollup"), "state"));
    if (eq(state, "SUCCESS")) return "success";
    if (eq(state, "FAILURE") or eq(state, "ERROR")) return "failure";
    return if (eq(state, "PENDING") or eq(state, "EXPECTED")) "pending" else "";
}
fn changedLines(node: Value, key: Str) i64 {
    const n = get(node, key);
    return if (n == .integer and n.integer > 0 and n.integer <= max_id) n.integer else 0;
}
// A sign-in may read the repository but not its checks. GitHub then answers with everything else.
fn onlyChecksMissing(errors: []const Value) bool {
    for (errors) |e| {
        const path = get(e, "path");
        if (path != .array) return false;
        for (path.array.items) |part| {
            if (eq(text(part), "statusCheckRollup")) break;
        } else return false;
    }
    return true;
}
fn graphqlPull(a: Allocator, node: Value, viewer: Str, repo: Str) !Item {
    const title = text(get(node, "title"));
    const url = text(get(node, "url"));
    if (title.len == 0 or url.len == 0) return error.Response;
    var partial = false;
    const status = try reviewStatus(a, node, viewer, &partial);
    if (flag(get(get(node, "assignees"), "pageInfo"), "hasNextPage") or flag(get(get(node, "labels"), "pageInfo"), "hasNextPage")) partial = true;
    return .{
        .number = try number(get(node, "number")),
        .title = title,
        .state = lowerState(text(get(node, "state"))),
        .url = url,
        .author = text(get(get(node, "author"), "login")),
        .repo = repo,
        .pull = true,
        .headRef = text(get(node, "headRefName")),
        .baseRef = text(get(node, "baseRefName")),
        .updatedAt = text(get(node, "updatedAt")),
        .labels = try names(a, node, "labels", "name"),
        .labelColors = try names(a, node, "labels", "color"),
        .assignees = try names(a, node, "assignees", "login"),
        .reviewers = try askedReviewers(a, node),
        .reviewStatus = status,
        .draft = flag(node, "isDraft"),
        .partial = partial,
        .additions = changedLines(node, "additions"),
        .deletions = changedLines(node, "deletions"),
        .conflict = eq(text(get(node, "mergeable")), "CONFLICTING"),
        .checks = checkState(node),
    };
}
fn graphqlIssue(a: Allocator, node: Value, viewer: Str, repo: Str) !Item {
    _ = viewer;
    const title = text(get(node, "title"));
    const url = text(get(node, "url"));
    if (title.len == 0 or url.len == 0) return error.Response;
    const partial = flag(get(get(node, "assignees"), "pageInfo"), "hasNextPage") or flag(get(get(node, "labels"), "pageInfo"), "hasNextPage");
    return .{
        .number = try number(get(node, "number")),
        .title = title,
        .state = lowerState(text(get(node, "state"))),
        .url = url,
        .author = text(get(get(node, "author"), "login")),
        .repo = repo,
        .pull = false,
        .updatedAt = text(get(node, "updatedAt")),
        .labels = try names(a, node, "labels", "name"),
        .labelColors = try names(a, node, "labels", "color"),
        .assignees = try names(a, node, "assignees", "login"),
        .partial = partial,
    };
}
fn clipped(value: Str, limit: usize) Str {
    var end = @min(value.len, limit);
    while (end < value.len and end > 0 and value[end] & 0xc0 == 0x80) end -= 1;
    return value[0..end];
}
const options_query = "query($owner:String!, $name:String!) { repository(owner:$owner,name:$name) { viewerPermission defaultBranchRef { name } labels(first:100,orderBy:{field:NAME,direction:ASC}) { nodes { name color } } assignableUsers(first:100) { nodes { login } } milestones(first:50,states:OPEN,orderBy:{field:DUE_DATE,direction:ASC}) { nodes { number title } } pullRequestTemplates { filename body } } }";
fn options(a: Allocator, v: Value) !Result {
    const repo = get(get(v, "data"), "repository");
    if (repo != .object) return error.Upstream;
    var milestones: std.ArrayList(Milestone) = .empty;
    for (nodesOf(get(repo, "milestones"), "nodes") orelse &.{}) |row| try milestones.append(a, .{ .number = try number(get(row, "number")), .title = text(get(row, "title")) });
    var templates: std.ArrayList(Template) = .empty;
    for (nodesOf(repo, "pullRequestTemplates") orelse &.{}) |row| {
        const body = text(get(row, "body"));
        if (body.len != 0 and body.len <= max_body and templates.items.len < 20) try templates.append(a, .{ .name = text(get(row, "filename")), .body = body });
    }
    const permission = text(get(repo, "viewerPermission"));
    return .{ .options = .{
        .base = text(get(get(repo, "defaultBranchRef"), "name")),
        .assign = permission.len != 0 and !eq(permission, "READ"),
        .labels = try names(a, repo, "labels", "name"),
        .labelColors = try names(a, repo, "labels", "color"),
        .users = try names(a, repo, "assignableUsers", "login"),
        .milestones = milestones.items,
        .templates = templates.items,
    } };
}
// Without the patches, which make the comparison of a large branch too large for one response.
const commits_query = "query($owner:String!, $name:String!, $base:String!, $head:String!) { repository(owner:$owner,name:$name) { ref(qualifiedName:$base) { compare(headRef:$head) { aheadBy behindBy commits(first:20) { nodes { message } } } } } }";
fn commitsBetween(a: Allocator, v: Value) !Result {
    const found = get(get(get(get(v, "data"), "repository"), "ref"), "compare");
    const rows = nodesOf(get(found, "commits"), "nodes") orelse return error.Upstream;
    const out = try a.alloc(Message, @min(rows.len, 20));
    for (out, rows[0..out.len]) |*to, row| {
        const message = text(get(row, "message"));
        const title = firstLine(message);
        to.* = .{ .title = title, .body = clipped(std.mem.trim(u8, message[title.len..], " \r\n"), 4096) };
    }
    return .{ .commits = .{ .ahead = try countField(found, "aheadBy"), .behind = try countField(found, "behindBy"), .commits = out } };
}
// The sign-in lacks a scope the query needs.
fn scopesMissing(v: Value) bool {
    const errors = get(v, "errors");
    if (errors == .array) for (errors.array.items) |e| if (eq(text(get(e, "type")), "INSUFFICIENT_SCOPES")) return true;
    return false;
}
fn graphqlInbox(q: *Query, a: Allocator, v: Value) !?Result {
    const errors = get(v, "errors");
    if (errors == .array and !onlyChecksMissing(errors.array.items)) return error.Upstream;
    const data = get(v, "data");
    const viewer = text(get(get(data, "viewer"), "login"));
    if (!validLogin(viewer) or (q.page != 1 and !eq(q.graph_viewer, viewer))) return error.Response;
    q.graph_viewer = viewer;
    const repo = get(data, "repository");
    // GitHub's two connections advance independently. Never retrieve a finished
    // connection again, and retain the original 100 items per kind ceiling.
    inline for (.{ "pullRequests", "issues" }, .{ &q.pull_cursor, &q.issue_cursor }, 0..) |field_name, cursor, index| {
        if (q.page == 1 or cursor.* != null) {
            const connection = get(repo, field_name);
            const rows = nodesOf(connection, "nodes") orelse return error.Response;
            if (rows.len > 10) return error.Limit;
            for (rows) |node| {
                const item = if (index == 0) try graphqlPull(a, node, viewer, q.repo) else try graphqlIssue(a, node, viewer, q.repo);
                try q.graph_items.append(a, item);
            }
            const info = get(connection, "pageInfo");
            const next = text(get(info, "endCursor"));
            if (!flag(info, "hasNextPage")) {
                cursor.* = null;
            } else if (q.page >= 10 or next.len == 0 or next.len > 1024 or eq(next, cursor.* orelse "")) {
                q.graph_more = true;
                cursor.* = null;
            } else cursor.* = next;
        }
    }
    if (q.pull_cursor != null or q.issue_cursor != null) {
        q.page += 1;
        return null;
    }
    const items = q.graph_items;
    const more = q.graph_more;
    if (more) {
        for (items.items) |*it| it.partial = true;
    }
    // Newest first, matching the repository's update order across kinds.
    var i: usize = 1;
    while (i < items.items.len) : (i += 1) {
        const cur = items.items[i];
        var j = i;
        while (j > 0 and std.mem.order(u8, items.items[j - 1].updatedAt, cur.updatedAt) == .lt) : (j -= 1) {
            items.items[j] = items.items[j - 1];
        }
        items.items[j] = cur;
    }
    return .{ .list = .{ .repo = q.repo, .items = items.items, .hasNext = more, .viewer = viewer } };
}

test "API writes use JSON, never a command line, including escaped 64 KiB input" {
    var arena = std.heap.ArenaAllocator.init(std.testing.allocator);
    defer arena.deinit();
    const body = try arena.allocator().alloc(u8, max_body);
    for (body, 0..) |*byte, i| byte.* = if (i % 2 == 0) '"' else '\\';
    for ([_]Action{ .comment, .review, .create }) |action| {
        const q: Query = .{
            .stage = .fetch,
            .mode = .act,
            .repo = "demo/repo",
            .kind = .pulls,
            .page = 1,
            .n = 7,
            .act = .{ .action = action, .body = body, .event = "COMMENT", .head = "feature", .base = "main", .title = "title" },
        };
        try std.testing.expect(try q.git(arena.allocator()) == null);
        const request = try q.http(arena.allocator());
        const payload = try rpc.parse(arena.allocator(), request.body);
        try std.testing.expectEqualStrings(body, text(get(payload, "body")));
    }
}

// Registered repositories live in the backend's state directory (its working
// directory). An empty selection follows the current project's origin.
pub const Repos = struct {
    registered: []const Str = &.{},
    selected: Str = "",
    colors: Value = .null,

    // Keep the original wire shape when there are no overrides.
    pub fn jsonStringify(self: Repos, stream: *std.json.Stringify) !void {
        try stream.beginObject();
        try stream.objectField("registered");
        try stream.write(self.registered);
        try stream.objectField("selected");
        try stream.write(self.selected);
        if (self.colors == .object and self.colors.object.count() != 0) {
            try stream.objectField("colors");
            try stream.write(self.colors);
        }
        try stream.endObject();
    }
};
const repos_file = "github-repositories.json";
const max_repos = 64;
fn hasRepo(list: []const Str, repo: Str) ?usize {
    for (list, 0..) |item, i| if (std.ascii.eqlIgnoreCase(item, repo)) return i;
    return null;
}
const ColorKey = enum { reviewRequested, reReviewRequested, waitingForAuthor, updatedSinceReview, reviewed, draft, unknown, ready, issueOpen, closed, merged };
fn validColor(value: Str) bool {
    return value.len == 7 and value[0] == '#' and validHex(value[1..], 6);
}
fn savedName(v: Value) !Str {
    if (v != .string) return error.Invalid;
    return v.string;
}
fn readRepos(a: Allocator) !Repos {
    const dir = std.Io.Dir.cwd();
    const stat = dir.statFile(sys.io, repos_file, .{ .follow_symlinks = false }) catch |err| switch (err) {
        error.FileNotFound => return .{},
        else => return err,
    };
    if (stat.kind != .file) return error.Invalid;
    const file = try dir.openFile(sys.io, repos_file, .{ .follow_symlinks = false });
    defer file.close(sys.io);
    var reader = file.reader(sys.io, &.{});
    const bytes = try reader.interface.allocRemaining(a, .limited(64 * 1024 + 1));
    const saved = try rpc.parse(a, bytes);
    if (saved != .object or !saved.object.contains("registered")) return error.Invalid;
    for (saved.object.keys()) |key| {
        if (!eq(key, "registered") and !eq(key, "selected") and !eq(key, "colors")) return error.Invalid;
    }
    var reg: std.ArrayList(Str) = .empty;
    const entries = get(saved, "registered");
    if (entries == .array) {
        for (entries.array.items) |entry| {
            const name = try savedName(entry);
            if (!validRepo(name)) return error.Invalid;
            if (hasRepo(reg.items, name) != null) continue;
            if (reg.items.len >= max_repos) return error.Limit;
            try reg.append(a, name);
        }
    } else return error.Invalid;
    const sel = if (saved.object.get("selected")) |v| try savedName(v) else "";
    if (sel.len != 0 and !validRepo(sel)) return error.Invalid;
    const colors = get(saved, "colors");
    if (colors == .object) {
        for (colors.object.keys(), colors.object.values()) |key, value| {
            if (std.meta.stringToEnum(ColorKey, key) == null or !validColor(text(value))) return error.Invalid;
        }
    } else if (saved.object.contains("colors")) return error.Invalid;
    return .{ .registered = reg.items, .selected = if (hasRepo(reg.items, sel)) |i| reg.items[i] else "", .colors = colors };
}
pub fn repos(a: Allocator, p: Value) !Repos {
    if (p != .object) return error.Invalid;
    const action = text(get(p, "action"));
    if (eq(action, "get")) return readRepos(a);
    // Lock a stable sibling, not the inode replaced by the atomic save. Never
    // block the RPC loop waiting for a second backend in another window.
    const lock = try sys.lockFile(repos_file ++ ".lock");
    defer lock.close(sys.io);
    var saved = try readRepos(a);
    var reg: std.ArrayList(Str) = .empty;
    try reg.appendSlice(a, saved.registered);
    var selected = saved.selected;
    if (eq(action, "color")) {
        const key = try strParam(p, "status", 32);
        if (std.meta.stringToEnum(ColorKey, key) == null or get(p, "color") != .string or get(p, "previous") != .string) return error.Invalid;
        const value = text(get(p, "color"));
        if (value.len != 0 and !validColor(value)) return error.Invalid;
        if (!eq(text(get(saved.colors, key)), text(get(p, "previous")))) return error.Busy;
        if (saved.colors == .null) saved.colors = try rpc.parse(a, "{}");
        if (value.len == 0) {
            _ = saved.colors.object.orderedRemove(key);
        } else try saved.colors.object.put(a, key, .{ .string = value });
    } else if (eq(action, "add")) {
        const list = get(p, "repos");
        if (list != .array or list.array.items.len == 0 or list.array.items.len > max_repos) return error.Invalid;
        var first_repo: Str = "";
        for (list.array.items) |entry| {
            if (entry != .string or !validRepo(entry.string)) return error.Invalid;
            if (hasRepo(reg.items, entry.string) == null) {
                if (reg.items.len >= max_repos) return error.Invalid;
                try reg.append(a, entry.string);
            }
            if (first_repo.len == 0) first_repo = entry.string;
        }
        selected = reg.items[hasRepo(reg.items, first_repo).?];
    } else if (eq(action, "select")) {
        const repo = try strParam(p, "repo", 140);
        if (repo.len == 0) {
            selected = "";
        } else {
            if (!validRepo(repo)) return error.Invalid;
            if (hasRepo(reg.items, repo)) |i| {
                selected = reg.items[i];
            } else {
                if (reg.items.len >= max_repos) return error.Invalid;
                try reg.append(a, repo);
                selected = repo;
            }
        }
    } else if (eq(action, "remove")) {
        const repo = try strParam(p, "repo", 140);
        if (repo.len == 0 or !validRepo(repo)) return error.Invalid;
        if (hasRepo(reg.items, repo)) |i| _ = reg.orderedRemove(i);
        if (std.ascii.eqlIgnoreCase(selected, repo)) selected = "";
    } else return error.Invalid;
    saved.registered = reg.items;
    saved.selected = selected;
    try sys.writeAtomic(repos_file, try std.json.Stringify.valueAlloc(a, saved, .{}));
    return readRepos(a);
}
