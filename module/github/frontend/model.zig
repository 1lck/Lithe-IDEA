const std = @import("std");
const markdown = @import("markdown.zig");
// Generated from viva.h and lithe_native.h by `zig translate-c` in the build script.
pub const c = @import("c");
pub const Str = []const u8;
const Allocator = std.mem.Allocator;
pub const Kind = enum { pulls, issues, notifications, checks, files, inbox };
pub const StateFilter = enum { open, closed, all };
pub const KindFilter = enum { all, issues, pr };
pub const ReviewFilter = enum { any, reviewRequested, reReviewRequested, waitingForAuthor, updatedSinceReview, reviewed, draft, unknown };
pub const FilterField = enum { author, repo, label, assignee, reviewer };
pub const View = enum { repository, inbox };
pub const Item = struct {
    number: u64,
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
    assignees: []const Str = &.{},
    reviewers: []const Str = &.{},
    reviewStatus: Str = "",
    draft: bool = false,
    partial: bool = false,

    // Only the backend can establish a viewer-specific request. REST search
    // supplies a draft flag but no viewer history; never infer from reviewers.
    pub fn review(it: Item) ReviewFilter {
        if (!it.pull or std.mem.eql(u8, it.state, "closed") or std.mem.eql(u8, it.state, "merged")) return .any;
        if (it.draft or std.mem.eql(u8, it.state, "draft")) return .draft;
        if (it.reviewStatus.len == 0 or std.mem.eql(u8, it.reviewStatus, "none")) return .any;
        return std.meta.stringToEnum(ReviewFilter, it.reviewStatus) orelse .unknown;
    }
};
pub const Page = struct { repo: Str, items: []const Item, hasNext: bool, viewer: Str = "" };
// One row of the aggregated file tree: a folder chain or a changed file.
pub const TreeRow = struct {
    item: u16 = 0,
    folder: bool = false,
    depth: u8 = 0,
    label: Str = "",
    dir: Str = "",
};
// One row of the pull request's commit graph. Masks and lanes use lane indices.
pub const CommitGraphRow = struct {
    lane: u8 = 0,
    lanes: u8 = 1,
    top_mask: u16 = 0,
    bottom_mask: u16 = 0,
    parent_lanes: [4]u8 = @splat(0),
    parent_count: u8 = 0,
};
pub const Repos = struct { registered: []const Str, selected: Str, colors: std.json.Value = .null };
pub const AccountAction = enum { status, login, wait, logout };
const Comparison = struct {
    base: Str,
    ahead: u64,
    behind: u64,
    partial: bool,
    commits: []const Str,
    files: []const struct { path: Str, patch: Str, additions: u64, deletions: u64 },
};
const Account = struct { login: Str };
const Publication = struct { sha: [40]u8, proof: [64]u8 };
pub const Comment = struct { author: Str, body: Str, created: Str };
pub const Commit = struct { oid: Str = "", sha: Str = "", message: Str = "", parents: []const Str = &.{} };
pub const Thread = struct { id: i64, path: Str, line: i64, author: Str, body: Str, created: Str, replyTo: i64 = 0 };
pub const Detail = struct { title: Str, body: Str, state: Str, url: Str, author: Str, branch: Str = "", mergeable: Str = "", headSha: Str = "", headRef: Str = "", labels: []const Str = &.{}, comments: []const Comment = &.{}, moreComments: bool = false, threads: []const Thread = &.{}, threadsFailed: bool = false, moreThreads: bool = false, reviewers: []const Str = &.{}, assignees: []const Str = &.{}, milestone: Str = "", linkedIssues: ?[]const Str = null, commits: []const Commit = &.{}, moreCommits: bool = false };
pub const Outcome = struct { ok: bool, number: u64 = 0, url: Str = "", message: Str = "", branch: Str = "", headSha: Str = "", previewToken: Str = "" };
const CheckoutPreview = struct {
    branch: [255]u8 = undefined,
    branch_len: usize,
    token: [64]u8,
};
pub const BranchInfo = struct { branch: Str = "", published: bool = false, base: Str = "" };
pub const Phase = enum { idle, loading, ready, cancelled, failed, invalid, busy, malformed };
pub const Action = enum { comment, approve, request_changes, merge, create, checkout, publish };
// A cancelled preview is read-only; only a sent write can have an unknown result.
pub const Notice = enum { none, previewing, working, done, rejected, failed, busy, unknown };
pub const MergeMethod = enum { merge, squash, rebase };
pub const alloc = std.heap.c_allocator;
pub const max_body = 65536;
pub const max_repo = 140;
const max_rows = 1500;
const max_tree_rows = 4096;
const max_folded = 128;
pub const max_commits = 100;
pub const max_lanes = 10;
const max_comments = 100;
const max_reply = 1024 * 1024;
const max_message = 512;
pub const max_repos = 64;
const max_entries = 256;
const max_key = 160;
const max_stamp = 40;

fn containsIgnoreCase(haystack: Str, needle: Str) bool {
    if (needle.len > haystack.len) return false;
    for (0..haystack.len - needle.len + 1) |i| {
        if (std.ascii.eqlIgnoreCase(haystack[i..][0..needle.len], needle)) return true;
    }
    return false;
}
fn validHex(value: Str, len: usize) bool {
    if (value.len != len) return false;
    for (value) |ch| if (!std.ascii.isHex(ch)) return false;
    return true;
}
fn validRepo(text: Str) bool {
    if (text.len == 0) return true;
    if (text.len > max_repo) return false;
    const slash = std.mem.indexOfScalar(u8, text, '/') orelse return false;
    if (slash == 0 or slash > 39 or slash + 1 == text.len or text.len - slash - 1 > 100) return false;
    if (text[0] == '-' or text[slash - 1] == '-') return false;
    const name = text[slash + 1 ..];
    if (std.mem.eql(u8, name, ".") or std.mem.eql(u8, name, "..")) return false;
    for (text, 0..) |ch, i| {
        if (i == slash or std.ascii.isAlphanumeric(ch) or ch == '-') continue;
        if (i > slash and (ch == '.' or ch == '_')) continue;
        return false;
    }
    return true;
}
fn short(item: anytype) bool {
    return item.title.len <= 4096 and item.author.len <= 256 and item.state.len <= 256 and item.url.len <= 4096;
}
fn validItem(it: Item) bool {
    if (!short(it) or !validRepo(it.repo)) return false;
    if (it.headRef.len > 255 or it.baseRef.len > 255 or it.updatedAt.len > 64 or it.reviewStatus.len > 32) return false;
    if (it.labels.len > 20 or it.assignees.len > 10 or it.reviewers.len > 100) return false;
    for (it.labels) |label| if (label.len > 256) return false;
    for (it.assignees) |login| if (login.len > 256) return false;
    for (it.reviewers) |login| if (login.len > 256) return false;
    return true;
}
fn validPage(page: Page) bool {
    if (!validRepo(page.repo) or page.items.len > max_rows or page.viewer.len > 256) return false;
    for (page.items) |it| if (!validItem(it)) return false;
    return true;
}
pub fn blank(text: Str) bool {
    return std.mem.trim(u8, text, " \t\r\n").len == 0;
}
fn listHas(list: []const Str, want: Str) bool {
    for (list) |value| if (std.ascii.eqlIgnoreCase(value, want)) return true;
    return false;
}
fn resolveUser(value: Str, viewer: Str) Str {
    if (std.ascii.eqlIgnoreCase(value, "@me")) return viewer;
    return if (value.len > 0 and value[0] == '@') value[1..] else value;
}
// What the inbox means by "involves me": author, assignee, reviewer or a
// review state that puts the ball in the viewer's court.
fn related(it: Item, viewer: Str) bool {
    if (viewer.len == 0) return false;
    if (std.ascii.eqlIgnoreCase(it.author, viewer) or listHas(it.assignees, viewer) or listHas(it.reviewers, viewer)) return true;
    for ([_]Str{ "reviewRequested", "reReviewRequested", "waitingForAuthor", "updatedSinceReview", "reviewed" }) |status| {
        if (std.ascii.eqlIgnoreCase(it.reviewStatus, status)) return true;
    }
    return false;
}
fn matchesTerm(it: Item, viewer: Str, term: Str) bool {
    if (std.ascii.eqlIgnoreCase(term, "is:pr")) return it.pull;
    if (std.ascii.eqlIgnoreCase(term, "is:issue")) return !it.pull;
    if (std.ascii.eqlIgnoreCase(term, "@me")) return related(it, viewer);
    if (std.mem.indexOfScalar(u8, term, ':')) |colon| {
        const key = term[0..colon];
        const value = term[colon + 1 ..];
        if (value.len != 0) {
            if (std.ascii.eqlIgnoreCase(key, "repo")) {
                if (std.ascii.eqlIgnoreCase(it.repo, value)) return true;
                if (std.mem.indexOfScalar(u8, it.repo, '/')) |slash| {
                    return std.ascii.eqlIgnoreCase(it.repo[slash + 1 ..], value);
                }
                return false;
            }
            if (std.ascii.eqlIgnoreCase(key, "label")) return listHas(it.labels, value);
            if (std.ascii.eqlIgnoreCase(key, "author")) return std.ascii.eqlIgnoreCase(it.author, resolveUser(value, viewer));
            if (std.ascii.eqlIgnoreCase(key, "assignee")) return listHas(it.assignees, resolveUser(value, viewer));
            if (std.ascii.eqlIgnoreCase(key, "review-requested")) return listHas(it.reviewers, resolveUser(value, viewer));
        }
    }
    var num_buf: [24]u8 = undefined;
    const num = std.fmt.bufPrint(&num_buf, "{d}", .{it.number}) catch return false;
    if (term.len > 1 and term[0] == '#') return std.mem.eql(u8, term[1..], num);
    return containsIgnoreCase(it.title, term) or containsIgnoreCase(it.repo, term) or containsIgnoreCase(it.author, term) or containsIgnoreCase(it.state, term) or std.mem.indexOf(u8, num, term) != null;
}
// Space-separated terms; double quotes keep spaces inside one phrase and are
// stripped from the term. All terms must match.
fn matchesQuery(it: Item, viewer: Str, query: Str) bool {
    if (query.len == 0) return true;
    var lower: [128]u8 = undefined;
    if (query.len > lower.len) return true;
    for (query, 0..) |ch, i| lower[i] = std.ascii.toLower(ch);
    const q = lower[0..query.len];
    var quoted = false;
    var start: usize = 0;
    var i: usize = 0;
    while (i <= q.len) : (i += 1) {
        const ch: u8 = if (i < q.len) q[i] else ' ';
        if (ch == '"') {
            quoted = !quoted;
            continue;
        }
        if (!quoted and (ch == ' ' or ch == '\t' or ch == '\n' or ch == '\r')) {
            if (i > start) {
                var term_buf: [128]u8 = undefined;
                var n: usize = 0;
                for (q[start..i]) |letter| {
                    if (letter == '"') continue;
                    term_buf[n] = letter;
                    n += 1;
                }
                if (n > 0 and !matchesTerm(it, viewer, term_buf[0..n])) return false;
            }
            start = i + 1;
        }
    }
    return true;
}

const BuildNode = struct {
    name: Str = "",
    dir: Str = "",
    file: ?u16 = null,
    children: std.ArrayList(*BuildNode) = .empty,
};

fn insertFileNode(a: Allocator, root: *BuildNode, title: Str, index: u16) !void {
    var parent = root;
    var start: usize = 0;
    while (std.mem.indexOfScalarPos(u8, title, start, '/')) |slash| {
        const seg = title[start..slash];
        var found: ?*BuildNode = null;
        for (parent.children.items) |child| {
            if (child.file == null and std.mem.eql(u8, child.name, seg)) {
                found = child;
                break;
            }
        }
        if (found == null) {
            const node = try a.create(BuildNode);
            node.* = .{ .name = seg, .dir = title[0..slash] };
            try parent.children.append(a, node);
            found = node;
        }
        parent = found.?;
        start = slash + 1;
    }
    const node = try a.create(BuildNode);
    node.* = .{ .name = if (start < title.len) title[start..] else title, .file = index };
    try parent.children.append(a, node);
}

fn nodeBefore(x: *const BuildNode, y: *const BuildNode) bool {
    if ((x.file == null) != (y.file == null)) return x.file == null;
    const n = @min(x.name.len, y.name.len);
    for (0..n) |i| {
        const cx = std.ascii.toLower(x.name[i]);
        const cy = std.ascii.toLower(y.name[i]);
        if (cx != cy) return cx < cy;
    }
    return x.name.len < y.name.len;
}

fn sortNodeChildren(node: *BuildNode) void {
    const items = node.children.items;
    var i: usize = 1;
    while (i < items.len) : (i += 1) {
        const key = items[i];
        var j = i;
        while (j > 0 and nodeBefore(key, items[j - 1])) : (j -= 1) items[j] = items[j - 1];
        items[j] = key;
    }
    for (items) |child| sortNodeChildren(child);
}

fn firstFileIndex(node: *const BuildNode) u16 {
    if (node.file) |index| return index;
    for (node.children.items) |child| {
        if (child.file != null or child.children.items.len != 0) return firstFileIndex(child);
    }
    return 0;
}

// Fields of the new pull request form, copied out of host snapshots each paint.
pub const Form = struct {
    title_buf: [256]u8 = undefined,
    title_len: usize = 0,
    head_buf: [255]u8 = undefined,
    head_len: usize = 0,
    base_buf: [255]u8 = undefined,
    base_len: usize = 0,
    body_buf: [max_body]u8 = undefined,
    body_len: usize = 0,
    draft: bool = false,
    overflow: bool = false,
    fn put(buf: []u8, len: *usize, text: Str) void {
        len.* = if (text.len > buf.len) 0 else text.len;
        @memcpy(buf[0..len.*], text[0..len.*]);
    }
    pub fn set(f: *Form, field: enum { title, head, base, body }, text: Str) void {
        if (text.len > switch (field) {
            .title => @as(usize, 256),
            .head, .base => 255,
            .body => max_body,
        }) f.overflow = true;
        switch (field) {
            .title => put(&f.title_buf, &f.title_len, text),
            .head => put(&f.head_buf, &f.head_len, text),
            .base => put(&f.base_buf, &f.base_len, text),
            .body => put(&f.body_buf, &f.body_len, text),
        }
    }
    pub fn title(f: *const Form) Str {
        return std.mem.trim(u8, f.title_buf[0..f.title_len], " \t\r\n");
    }
    pub fn head(f: *const Form) Str {
        return std.mem.trim(u8, f.head_buf[0..f.head_len], " \t\r\n");
    }
    pub fn base(f: *const Form) Str {
        return std.mem.trim(u8, f.base_buf[0..f.base_len], " \t\r\n");
    }
    pub fn body(f: *const Form) Str {
        return f.body_buf[0..f.body_len];
    }
};

const Merged = struct { arena: std.heap.ArenaAllocator, page: Page };
const Seen = struct {
    key_buf: [max_key]u8 = undefined,
    key_len: usize = 0,
    stamp_buf: [max_stamp]u8 = undefined,
    stamp_len: usize = 0,
};

// One visible destination per instance. Retain the page while drilling down;
// never use the native callback's borrowed bytes as backing storage.
pub const Model = struct {
    owner: u64,
    invoke: c.LitheNativeInvoke = null,
    cancel: c.LitheNativeCancel = null,
    stopped: bool = false,
    seq: u64 = 0,
    pending: ?u64 = null,
    repos_pending: ?u64 = null,
    prefs_error: bool = false,
    account_pending: ?u64 = null,
    code: [16]u8 = undefined,
    code_len: usize = 0,
    repos_write: bool = false,
    compare_pending: ?u64 = null,
    comparison: ?std.json.Parsed(Comparison) = null,
    compare_failed: bool = false,
    thread_page: u32 = 1,
    thread_data: ?std.json.Parsed(Detail) = null,
    thread_pending: ?u64 = null,
    thread_target: u32 = 1,
    thread_failed: bool = false,
    account_action: AccountAction = .status,
    account_error: bool = false,
    account_known: bool = false,
    sync_failed: bool = false,
    login_buf: [39]u8 = undefined,
    login_len: usize = 0,
    account_reset: bool = false,
    publication: ?Publication = null,
    branch_pending: ?u64 = null,
    branch_buf: [255]u8 = undefined,
    branch_len: usize = 0,
    branch_base_buf: [255]u8 = undefined,
    branch_base_len: usize = 0,
    branch_published: bool = true,
    branch_prefill: bool = false,
    repos: ?std.json.Parsed(Repos) = null,
    repo_buf: [max_repo]u8 = undefined,
    repo_len: usize = 0,
    view: View = .repository,
    state: StateFilter = .open,
    kind_filter: KindFilter = .all,
    kind: Kind = .pulls,
    page: u32 = 1,
    // PR number for the checks and files lists; 0 for repository-wide lists.
    parent: u64 = 0,
    editor_number: u64 = 0,
    editor_request: ?u64 = null,
    editor_failed: bool = false,
    detail_seq: u64 = 0,
    // Reopen this PR once the repository list reloads after leaving files/checks.
    reopen_number: u64 = 0,
    phase: Phase = .idle,
    list: ?std.json.Parsed(Page) = null,
    // Aggregated inbox across the registered repositories and the project origin.
    inbox_ids: [max_repos]u64 = @splat(0),
    inbox_repo_bufs: [max_repos][max_repo]u8 = undefined,
    inbox_repo_lens: [max_repos]usize = @splat(0),
    inbox_results: [max_repos]?std.json.Parsed(Page) = @splat(null),
    inbox_pending: usize = 0,
    inbox_failed_buf: [max_repos * (max_repo + 2)]u8 = undefined,
    inbox_failed_len: usize = 0,
    merged: ?Merged = null,
    selected: ?usize = null,
    detail: ?std.json.Parsed(Detail) = null,
    // Keep just the original detail and one extra page, regardless of discussion length.
    comment_data: ?std.json.Parsed(Detail) = null,
    comment_target: ?u32 = null,
    more_failed: bool = false,
    detail_page: u32 = 1,
    matches: [max_rows]usize = undefined,
    count: usize = 0,
    all_count: usize = 0,
    issue_count: usize = 0,
    pr_count: usize = 0,
    tree_rows: [max_tree_rows]TreeRow = undefined,
    tree_count: usize = 0,
    folded: [max_folded]Str = @splat(""),
    folded_len: usize = 0,
    commit_graph: [max_commits]CommitGraphRow = @splat(.{}),
    commit_graph_len: usize = 0,
    filter: [128]u8 = undefined,
    filter_len: usize = 0,
    filter_too_long: bool = false,
    filter_open: bool = false,
    filter_reset: bool = false,
    f_author: [64]u8 = undefined,
    f_author_len: usize = 0,
    f_repo: [max_repo]u8 = undefined,
    f_repo_len: usize = 0,
    f_label: [64]u8 = undefined,
    f_label_len: usize = 0,
    f_assignee: [64]u8 = undefined,
    f_assignee_len: usize = 0,
    f_reviewer: [64]u8 = undefined,
    f_reviewer_len: usize = 0,
    review_filter: ReviewFilter = .any,
    mine: bool = false,
    list_key: u32 = 100,
    seen: [max_entries]Seen = undefined,
    seen_len: usize = 0,
    // Preview and write requests share one slot, separate from the visible detail.
    acting: ?u64 = null,
    preview: ?CheckoutPreview = null,
    merge_open: bool = false,
    action: Action = .comment,
    notice: Notice = .none,
    notice_number: u64 = 0,
    message_buf: [max_message]u8 = undefined,
    message_len: usize = 0,
    // Set after a successful comment or review so the composer clears.
    sent: bool = false,
    // Set after a successful create so the form closes.
    created: bool = false,
    // Set after a successful merge/checkout/create so panel emits a host toast.
    toast: ?Action = null,
    review_empty_error: bool = false,

    pub fn login(m: *const Model) Str {
        return m.login_buf[0..m.login_len];
    }
    pub fn color(m: *const Model, status: Str) Str {
        const r = m.repos orelse return "";
        if (r.value.colors != .object) return "";
        const value = r.value.colors.object.get(status) orelse return "";
        return if (value == .string) value.string else "";
    }
    pub fn saveColor(m: *Model, status: Str, value: Str) void {
        m.requestRepos(.{ .action = "color", .status = status, .previous = m.color(status), .color = value });
    }
    pub fn cancelAccount(m: *Model) void {
        const id = m.account_pending orelse return;
        m.account_pending = null;
        m.code_len = 0;
        m.account_error = !m.account_known;
        if (m.cancel) |cancel| _ = cancel(m.owner, id);
    }
    pub fn account(m: *Model, action: AccountAction) void {
        if (m.account_pending != null or m.acting != null or m.repos_pending != null) return;
        m.account_action = action;
        m.account_error = true;
        m.sync_failed = false;
        const rc = switch (action) {
            .wait => m.send("github.account", .{ .action = "wait", .userCode = m.code[0..m.code_len] }),
            .logout => m.send("github.account", .{ .action = "logout", .login = m.login() }),
            .status => if (m.account_known) m.send("github.account", .{ .action = "status", .previousLogin = m.login() }) else m.send("github.account", .{ .action = "status" }),
            else => m.send("github.account", .{ .action = @tagName(action) }),
        };
        if (rc == c.LITHE_NATIVE_OK) {
            m.account_pending = m.seq;
            m.account_error = false;
        }
    }
    fn resetIdentity(m: *Model) void {
        m.cancelAccount();
        m.cancelAct();
        m.clearComparison();
        m.code_len = 0;
        m.toast = null;
        m.sent = false;
        m.created = false;
        m.sync_failed = false;
        m.invalidate();
        m.clearInbox();
        m.clearList();
        if (m.cancel) |cancel| {
            if (m.branch_pending) |id| _ = cancel(m.owner, id);
            if (m.editor_request) |id| _ = cancel(m.owner, id);
            if (m.repos_pending) |id| _ = cancel(m.owner, id);
        }
        m.branch_pending = null;
        m.editor_request = null;
        m.repos_pending = null;
        m.publication = null;
        m.seen_len = 0;
        m.reopen_number = 0;
        m.notice = .none;
        m.state = .open;
        m.view = .repository;
        m.resetFilters();
        if (m.parent != 0) m.kind = .pulls;
        m.parent = 0;
        m.phase = .idle;
        m.account_reset = true;
        m.filter_open = false;
        m.editor_failed = false;
        m.prefs_error = false;
        m.branch_len = 0;
        m.branch_base_len = 0;
        m.branch_prefill = false;
        m.login_len = 0;
        if (m.repos) |old| old.deinit();
        m.repos = null;
        if (m.editor_number == 0) m.repo_len = 0;
    }
    fn receiveAccount(m: *Model, status: u32, result: [*c]const u8, len: u32) void {
        m.account_pending = null;
        // A failed identity probe is not evidence of logout. Keep the draft
        // mounted but block writes until a subsequent probe succeeds.
        const rechecking = m.account_action == .status and m.account_known and m.login_len != 0;
        m.account_error = !rechecking;
        m.sync_failed = rechecking;
        if (status != c.LITHE_NATIVE_OK or result == null or len == 0 or len > 512) return;
        if (m.account_action == .login) {
            const parsed = std.json.parseFromSlice(struct { userCode: Str }, alloc, result[0..len], .{}) catch return;
            defer parsed.deinit();
            const code = parsed.value.userCode;
            if (code.len < 4 or code.len > m.code.len) return;
            for (code) |ch| if (!std.ascii.isAlphanumeric(ch) and ch != '-') return;
            @memcpy(m.code[0..code.len], code);
            m.code_len = code.len;
            m.account(.wait);
            return;
        }
        if (m.account_action != .status) {
            const out = std.json.parseFromSlice(Outcome, alloc, result[0..len], .{}) catch return;
            defer out.deinit();
            if (!out.value.ok) return;
            publish(m, identity_event);
            m.resetIdentity();
            m.account_known = false;
            m.account(.status);
            return;
        }
        const parsed = std.json.parseFromSlice(Account, alloc, result[0..len], .{}) catch return;
        defer parsed.deinit();
        const name = parsed.value.login;
        if (name.len > m.login_buf.len) return;
        for (name) |ch| if (!std.ascii.isAlphanumeric(ch) and ch != '-') return;
        m.account_error = false;
        m.sync_failed = false;
        const changed = m.account_known and !std.ascii.eqlIgnoreCase(name, m.login());
        if (changed) {
            publish(m, identity_event);
            m.resetIdentity();
        }
        m.account_known = true;
        m.login_len = name.len;
        @memcpy(m.login_buf[0..name.len], name);
        if (name.len == 0) return;
        if (m.editor_number != 0) {
            if (m.phase == .idle) m.open(0);
        } else m.loadRepos();
    }
    pub fn repo(m: *const Model) Str {
        return m.repo_buf[0..m.repo_len];
    }
    pub fn branchName(m: *const Model) Str {
        return m.branch_buf[0..m.branch_len];
    }
    pub fn branchBase(m: *const Model) Str {
        return m.branch_base_buf[0..m.branch_base_len];
    }
    pub fn selectedRepo(m: *const Model) Str {
        if (m.repos) |r| return r.value.selected;
        return "";
    }
    fn running(state: Str) bool {
        for ([_]Str{ "queued", "in_progress", "pending", "waiting", "requested" }) |name| if (std.ascii.eqlIgnoreCase(name, state)) return true;
        return false;
    }
    pub fn runningChecks(m: *const Model) bool {
        if (m.phase != .ready or m.kind != .checks) return false;
        if (m.detail) |d| return running(d.value.state);
        const page = m.pageOf() orelse return false;
        for (page.items) |it| if (running(it.state)) return true;
        return false;
    }
    pub fn pageOf(m: *const Model) ?*const Page {
        if (m.view == .inbox and m.kind == .inbox) {
            if (m.merged) |*mg| return &mg.page;
            return null;
        }
        if (m.list) |*p| return &p.value;
        return null;
    }
    pub fn resolved(m: *const Model) Str {
        if (m.pageOf()) |p| if (p.repo.len != 0) return p.repo;
        return m.repo();
    }
    pub fn item(m: *const Model) ?Item {
        const index = m.selected orelse return null;
        if (m.editor_number != 0 and m.parent == 0) return .{
            .number = m.editor_number,
            .repo = m.repo(),
            .pull = m.kind == .pulls,
            .title = "",
            .state = "",
            .author = "",
            .url = "",
            .headRef = if (m.detail) |d| d.value.headRef else "",
        };
        const page = m.pageOf() orelse return null;
        if (index >= page.items.len) return null;
        return page.items[index];
    }
    // Inbox rows carry their own repository and open as a PR or an issue.
    pub fn detailKind(m: *const Model) Kind {
        if (m.kind != .inbox) return m.kind;
        const it = m.item() orelse return .issues;
        return if (it.pull) .pulls else .issues;
    }
    pub fn detailRepo(m: *const Model) Str {
        if (m.item()) |it| if (it.repo.len != 0) return it.repo;
        return m.resolved();
    }
    pub fn message(m: *const Model) Str {
        return m.message_buf[0..m.message_len];
    }
    pub fn failedRepos(m: *const Model) Str {
        return m.inbox_failed_buf[0..m.inbox_failed_len];
    }
    fn invalidate(m: *Model) void {
        const old = m.pending orelse return;
        m.pending = null;
        // A claimed reply may already be on its way. The ID check is decisive.
        if (m.cancel) |cancel| _ = cancel(m.owner, old);
    }
    pub fn cancelPending(m: *Model) void {
        if (m.pending == null) return;
        m.invalidate();
        if (m.comment_target != null) {
            m.comment_target = null;
            m.phase = .ready;
            return;
        }
        // Keep the destination for Refresh, including a selected detail or a PR's lists.
        m.phase = .cancelled;
    }
    pub fn cancelAct(m: *Model) void {
        const old = m.acting orelse return;
        m.acting = null;
        if (m.cancel) |cancel| _ = cancel(m.owner, old);
        m.notice = if (m.notice == .previewing) .none else .unknown;
    }
    fn clearDetail(m: *Model) void {
        // The PR row and first detail page own the checkout/merge inputs. Retire
        // confirmations and reject late preview replies before replacing either.
        if (m.notice == .previewing) m.cancelAct();
        m.preview = null;
        m.merge_open = false;
        if (m.detail) |value| value.deinit();
        m.detail = null;
        if (m.thread_pending) |id| if (m.cancel) |cancel| {
            _ = cancel(m.owner, id);
        };
        if (m.thread_data) |d| d.deinit();
        m.thread_data = null;
        m.thread_pending = null;
        m.thread_page = 1;
        m.thread_failed = false;
        if (m.comment_data) |page| page.deinit();
        m.comment_data = null;
        m.comment_target = null;
        m.more_failed = false;
        m.detail_page = 1;
        m.commit_graph_len = 0;
    }
    pub fn loadComments(m: *Model, next_page: u32) void {
        if (m.stopped or m.pending != null or m.detail == null or next_page < 2 or next_page > 10000) return;
        const target = m.item() orelse return;
        m.more_failed = false;
        const status = m.send("github.detail", .{ .repo = m.detailRepo(), .kind = @tagName(m.detailKind()), .number = target.number, .pr = m.parent, .page = next_page }) orelse {
            m.more_failed = true;
            return;
        };
        if (status == c.LITHE_NATIVE_OK) {
            m.comment_target = next_page;
            m.pending = m.seq;
            // Keep the loaded detail visible while the next page arrives.
            m.phase = .ready;
        } else {
            m.more_failed = true;
            m.phase = .ready;
        }
    }
    fn clearList(m: *Model) void {
        m.clearDetail();
        if (m.list) |value| value.deinit();
        m.list = null;
        m.count = 0;
        m.all_count = 0;
        m.issue_count = 0;
        m.pr_count = 0;
        m.tree_count = 0;
        m.folded_len = 0;
        m.selected = null;
    }
    fn cancelInbox(m: *Model) void {
        for (&m.inbox_ids) |*id| {
            if (id.* != 0) {
                if (m.cancel) |cancel| _ = cancel(m.owner, id.*);
                id.* = 0;
            }
        }
        m.inbox_pending = 0;
    }
    fn clearInbox(m: *Model) void {
        m.cancelInbox();
        m.clearDetail();
        m.selected = null;
        for (&m.inbox_results) |*slot| {
            if (slot.*) |value| value.deinit();
            slot.* = null;
        }
        if (m.merged) |*mg| mg.arena.deinit();
        m.merged = null;
        m.inbox_failed_len = 0;
    }
    pub fn clearComparison(m: *Model) void {
        if (m.compare_pending) |id| if (m.cancel) |cancel| {
            _ = cancel(m.owner, id);
        };
        if (m.comparison) |parsed| parsed.deinit();
        m.comparison = null;
        m.compare_pending = null;
        m.compare_failed = false;
    }
    pub fn compare(m: *Model, form: *const Form) void {
        m.clearComparison();
        m.compare_failed = true;
        const rc = m.send("github.compare", .{ .repo = m.resolved(), .head = form.head(), .base = form.base() }) orelse return;
        if (rc != c.LITHE_NATIVE_OK) return;
        m.compare_failed = false;
        m.compare_pending = m.seq;
    }
    pub fn loadThreads(m: *Model, page: u32) void {
        if (m.thread_pending != null or m.pending != null or page < 1 or page > 10000) return;
        const target = m.item() orelse return;
        m.thread_failed = true;
        const rc = m.send("github.detail", .{ .repo = m.detailRepo(), .kind = "pulls", .number = target.number, .page = page, .section = "threads" }) orelse return;
        if (rc != c.LITHE_NATIVE_OK) return;
        m.thread_failed = false;
        m.thread_target = page;
        m.thread_pending = m.seq;
    }
    pub fn stop(m: *Model) void {
        // The host retires the bridge (cancelling workers) BEFORE stop.
        m.stopped = true;
        m.thread_pending = null;
        m.compare_pending = null;
        m.clearComparison();
        m.account_pending = null;
        m.pending = null;
        m.acting = null;
        m.repos_pending = null;
        m.branch_pending = null;
        m.clearInbox();
        m.clearList();
        if (m.repos) |value| value.deinit();
        m.repos = null;
        m.invoke = null;
        m.cancel = null;
    }
    fn send(m: *Model, name: Str, args: anytype) ?u32 {
        if (m.stopped) return null;
        const invoke = m.invoke orelse return null;
        const bytes = std.json.Stringify.valueAlloc(alloc, args, .{}) catch return null;
        defer alloc.free(bytes);
        m.seq +%= 1;
        return @intCast(invoke(m.owner, m.seq, name.ptr, @intCast(name.len), bytes.ptr, @intCast(bytes.len), complete));
    }
    fn request(m: *Model, name: Str, args: anytype) void {
        if (m.stopped) return;
        m.phase = .failed;
        switch (m.send(name, args) orelse return) {
            c.LITHE_NATIVE_OK => {
                m.pending = m.seq;
                m.phase = .loading;
            },
            c.LITHE_NATIVE_BUSY => m.phase = .busy,
            else => {},
        }
    }
    fn requestRepos(m: *Model, args: anytype) void {
        if (m.stopped or m.repos_pending != null) return;
        m.prefs_error = true;
        switch (m.send("github.repos", args) orelse return) {
            c.LITHE_NATIVE_OK => {
                m.repos_pending = m.seq;
                m.repos_write = !std.mem.eql(u8, args.action, "get");
                m.prefs_error = false;
            },
            else => {},
        }
    }
    pub fn loadRepos(m: *Model) void {
        if (m.stopped) return;
        m.requestRepos(.{ .action = "get" });
    }
    pub fn repoSelect(m: *Model, name: Str) void {
        if (std.mem.eql(u8, name, m.selectedRepo())) return;
        m.requestRepos(.{ .action = "select", .repo = name });
    }
    pub fn repoRemove(m: *Model, repo_name: Str) void {
        if (repo_name.len == 0) return;
        m.requestRepos(.{ .action = "remove", .repo = repo_name });
    }
    // Parse a comma or space separated list of `owner/repo`; false when any
    // entry is malformed so the form can show the error without a request.
    pub fn repoAdd(m: *Model, input: Str) bool {
        var tokens: [max_repos]Str = undefined;
        var count: usize = 0;
        var it = std.mem.tokenizeAny(u8, input, ",， \t\r\n");
        while (it.next()) |token| {
            if (!validRepo(token) or count >= max_repos) return false;
            var duplicate = false;
            for (tokens[0..count]) |seen| {
                if (std.ascii.eqlIgnoreCase(seen, token)) duplicate = true;
            }
            if (duplicate) continue;
            tokens[count] = token;
            count += 1;
        }
        if (count == 0 or m.repos_pending != null) return false;
        m.requestRepos(.{ .action = "add", .repos = tokens[0..count] });
        return true;
    }
    pub fn setState(m: *Model, state: StateFilter) void {
        if (m.state == state) return;
        m.state = state;
        m.filter_open = false;
        m.resetFilters();
        if (m.view == .repository) m.loadRepoList(1);
    }
    pub fn setKindFilter(m: *Model, filter: KindFilter) void {
        if (m.kind_filter == filter) return;
        m.kind_filter = filter;
        if (filter == .issues) {
            m.review_filter = .any;
            m.f_reviewer_len = 0;
        }
        m.project();
    }
    pub fn clearFilters(m: *Model) void {
        m.kind_filter = .all;
        m.filter_len = 0;
        m.filter_too_long = false;
        m.project();
    }
    // The repository's list: open uses the inbox query, closed/all list PRs.
    pub fn loadRepoList(m: *Model, page: u32) void {
        if (m.stopped) return;
        m.invalidate();
        m.clearList();
        m.view = .repository;
        m.kind = if (m.state == .open) .inbox else .pulls;
        m.page = page;
        m.parent = 0;
        m.request("github.list", .{ .repo = m.repo(), .kind = @tagName(m.kind), .state = @tagName(m.state), .page = page, .number = 0 });
    }
    pub fn enterInbox(m: *Model) void {
        if (m.stopped or m.view == .inbox) return;
        m.invalidate();
        m.clearList();
        m.view = .inbox;
        m.kind = .inbox;
        m.kind_filter = .all;
        m.parent = 0;
        m.filter_len = 0;
        m.filter_too_long = false;
        m.inboxRefresh();
    }
    pub fn leaveInbox(m: *Model) void {
        if (m.view != .inbox) return;
        m.clearInbox();
        m.filter_open = false;
        m.resetFilters();
        m.view = .repository;
        m.loadRepoList(1);
    }
    pub fn inboxRefresh(m: *Model) void {
        if (m.stopped) return;
        m.invalidate();
        m.cancelInbox();
        m.clearDetail();
        m.selected = null;
        m.inbox_failed_len = 0;
        var targets: [max_repos]Str = undefined;
        var count: usize = 0;
        if (m.repos) |r| {
            for (r.value.registered) |entry| {
                if (count >= max_repos - 1) break;
                targets[count] = entry;
                count += 1;
            }
        }
        // The project origin joins the aggregation when it resolves to a repository.
        targets[count] = "";
        count += 1;
        // Preserve previous results per target repo so a failed refresh keeps prior data.
        var prev_results = m.inbox_results;
        const prev_lens = m.inbox_repo_lens;
        const prev_bufs = m.inbox_repo_bufs;
        m.inbox_results = @splat(null);
        for (targets[0..count], 0..) |target, i| {
            for (0..max_repos) |old_i| {
                if (prev_results[old_i] != null and std.ascii.eqlIgnoreCase(prev_bufs[old_i][0..prev_lens[old_i]], target)) {
                    m.inbox_results[i] = prev_results[old_i];
                    prev_results[old_i] = null;
                    break;
                }
            }
            m.inbox_repo_lens[i] = target.len;
            @memcpy(m.inbox_repo_bufs[i][0..target.len], target);
        }
        for (&prev_results) |*slot| {
            if (slot.*) |value| value.deinit();
            slot.* = null;
        }
        m.rebuildMerged();
        if (m.merged == null) m.phase = .loading;
        var sent: usize = 0;
        for (targets[0..count], 0..) |target, i| {
            const status = m.send("github.list", .{ .repo = target, .kind = "inbox", .state = "open", .page = 1, .number = 0 }) orelse {
                m.cancelInbox();
                m.phase = .failed;
                return;
            };
            if (status != c.LITHE_NATIVE_OK) {
                m.cancelInbox();
                m.phase = if (status == c.LITHE_NATIVE_BUSY) .busy else .failed;
                return;
            }
            m.inbox_ids[i] = m.seq;
            sent += 1;
        }
        m.inbox_pending = sent;
    }
    fn appendFailed(m: *Model, name: Str) void {
        const add = name.len + (if (m.inbox_failed_len > 0) @as(usize, 2) else 0);
        if (m.inbox_failed_len + add > m.inbox_failed_buf.len) return;
        if (m.inbox_failed_len > 0) {
            @memcpy(m.inbox_failed_buf[m.inbox_failed_len..][0..2], ", ");
            m.inbox_failed_len += 2;
        }
        @memcpy(m.inbox_failed_buf[m.inbox_failed_len..][0..name.len], name);
        m.inbox_failed_len += name.len;
    }
    fn rebuildMerged(m: *Model) void {
        if (m.merged) |*mg| mg.arena.deinit();
        m.merged = null;
        var total: usize = 0;
        var viewer: Str = "";
        for (m.inbox_results) |maybe| if (maybe) |page| {
            total += page.value.items.len;
            if (viewer.len == 0 and page.value.viewer.len != 0) viewer = page.value.viewer;
        };
        if (total > 0) {
            var arena = std.heap.ArenaAllocator.init(alloc);
            const items = arena.allocator().alloc(Item, total) catch {
                arena.deinit();
                m.project();
                return;
            };
            var n: usize = 0;
            for (m.inbox_results) |maybe| if (maybe) |page| {
                for (page.value.items) |it| {
                    var dup = false;
                    for (items[0..n]) |existing| {
                        if (existing.number == it.number and existing.pull == it.pull and std.ascii.eqlIgnoreCase(existing.repo, it.repo)) {
                            dup = true;
                            break;
                        }
                    }
                    if (dup) continue;
                    items[n] = it;
                    n += 1;
                }
            };
            // Newest first, keeping input order for equal timestamps, before capping.
            var i: usize = 1;
            while (i < n) : (i += 1) {
                const cur = items[i];
                var j = i;
                while (j > 0 and std.mem.order(u8, items[j - 1].updatedAt, cur.updatedAt) == .lt) : (j -= 1) {
                    items[j] = items[j - 1];
                }
                items[j] = cur;
            }
            const kept = @min(n, max_rows);
            m.merged = .{ .arena = arena, .page = .{ .repo = "", .items = items[0..kept], .hasNext = false, .viewer = viewer } };
        }
        m.project();
    }
    fn seenKey(it: Item, buf: *[max_key]u8) Str {
        return std.fmt.bufPrint(buf, "{s}:{s}:{d}", .{ it.repo, if (it.pull) "p" else "i", it.number }) catch "";
    }
    // Unread rows are the inbox-style ones whose updated time moved past what was seen.
    pub fn unread(m: *const Model, it: Item) bool {
        if (!m.inboxStyle()) return false;
        if (it.updatedAt.len == 0 or it.updatedAt.len > max_stamp) return false;
        var buf: [max_key]u8 = undefined;
        const key = seenKey(it, &buf);
        if (key.len == 0) return false;
        for (m.seen[0..m.seen_len]) |entry| {
            if (std.ascii.eqlIgnoreCase(entry.key_buf[0..entry.key_len], key)) {
                return !std.mem.eql(u8, entry.stamp_buf[0..entry.stamp_len], it.updatedAt);
            }
        }
        return true;
    }
    pub fn inboxStyle(m: *const Model) bool {
        return m.view == .inbox or m.state == .open;
    }
    pub fn unreadCount(m: *const Model) usize {
        const page = m.pageOf() orelse return 0;
        var n: usize = 0;
        for (page.items) |it| {
            if (m.unread(it)) n += 1;
        }
        return n;
    }
    pub fn toggleAuthorFilter(m: *Model, author: Str) void {
        if (author.len == 0) return;
        if (std.ascii.eqlIgnoreCase(m.filterText(.author), author)) {
            m.f_author_len = 0;
        } else {
            m.f_author_len = @min(author.len, m.f_author.len);
            @memcpy(m.f_author[0..m.f_author_len], author[0..m.f_author_len]);
        }
        m.filter_reset = true;
        m.project();
    }
    pub fn markRead(m: *Model, it: Item) void {
        if (it.updatedAt.len == 0 or it.updatedAt.len > max_stamp) return;
        var buf: [max_key]u8 = undefined;
        const key = seenKey(it, &buf);
        if (key.len == 0) return;
        var slot: ?*Seen = null;
        for (m.seen[0..m.seen_len]) |*entry| {
            if (std.ascii.eqlIgnoreCase(entry.key_buf[0..entry.key_len], key)) {
                slot = entry;
                break;
            }
        }
        if (slot == null) {
            if (m.seen_len >= max_entries) {
                // Recycle the oldest slot instead of growing without bound.
                slot = &m.seen[0];
                for (m.seen[1..m.seen_len]) |*entry| {
                    if (entry.stamp_len != 0 and (slot.?.stamp_len == 0 or std.mem.order(u8, entry.stamp_buf[0..entry.stamp_len], slot.?.stamp_buf[0..slot.?.stamp_len]) == .lt)) slot = entry;
                }
            } else {
                slot = &m.seen[m.seen_len];
                m.seen_len += 1;
            }
        }
        const entry = slot.?;
        for (key, 0..) |ch, i| entry.key_buf[i] = std.ascii.toLower(ch);
        entry.key_len = key.len;
        entry.stamp_len = it.updatedAt.len;
        @memcpy(entry.stamp_buf[0..entry.stamp_len], it.updatedAt);
    }
    pub fn markAllRead(m: *Model) void {
        const page = m.pageOf() orelse return;
        for (page.items) |it| m.markRead(it);
    }
    pub fn load(m: *Model, input: Str, kind: Kind, page: u32, number: u64) void {
        if (m.stopped) return;
        m.invalidate();
        const text = std.mem.trim(u8, input, " \t\r\n");
        if (!validRepo(text)) {
            m.clearList();
            m.phase = .invalid;
            return;
        }
        // Input may point into the previous response or repo_buf itself.
        std.mem.copyForwards(u8, &m.repo_buf, text);
        m.repo_len = text.len;
        m.clearList();
        m.kind = kind;
        m.page = page;
        m.parent = if (kind == .checks or kind == .files) number else 0;
        m.request("github.list", .{ .repo = m.repo(), .kind = @tagName(kind), .state = @tagName(m.state), .page = page, .number = m.parent });
    }
    // The tab owns the target, never an index or pointer into a sidebar page.
    pub fn bindEditor(m: *Model, title: Str) bool {
        const pull = std.mem.startsWith(u8, title, "PR #");
        if (!pull and !std.mem.startsWith(u8, title, "Issue #")) return false;
        var fields = std.mem.splitSequence(u8, title[if (pull) @as(usize, 4) else 7..], " · ");
        const number = std.fmt.parseInt(u64, fields.first(), 10) catch return false;
        const name = fields.next() orelse return false;
        if (fields.next() != null or number == 0 or number > 9007199254740991 or name.len == 0 or !validRepo(name)) return false;
        @memcpy(m.repo_buf[0..name.len], name);
        m.repo_len = name.len;
        m.editor_number = number;
        m.kind = if (pull) .pulls else .issues;
        return true;
    }
    pub fn activate(m: *Model, index: usize) void {
        if (m.editor_number != 0) return m.open(index);
        const page = m.pageOf() orelse return;
        if (index >= page.items.len) return;
        const it = page.items[index];
        const name = if (it.repo.len != 0) it.repo else m.resolved();
        const pull = m.kind == .pulls or (m.kind == .inbox and it.pull);
        m.editor_failed = true;
        const status = m.send("github.openEditor", .{ .repo = name, .kind = if (pull) @as(Str, "pulls") else "issues", .number = it.number }) orelse return;
        if (status != c.LITHE_NATIVE_OK) return;
        m.editor_request = m.seq;
        m.editor_failed = false;
        m.markRead(it);
    }
    pub fn open(m: *Model, index: usize) void {
        if (m.editor_number == 0) return;
        if (m.parent == 0) {
            m.invalidate();
            m.clearDetail();
            m.selected = 0;
            m.detail_seq +%= 1;
            m.request("github.detail", .{ .repo = m.repo(), .kind = @tagName(m.kind), .number = m.editor_number, .pr = 0 });
            return;
        }
        const page = m.pageOf() orelse return;
        if (index >= page.items.len) return;
        m.invalidate();
        m.clearDetail();
        m.selected = index;
        m.detail_seq +%= 1;
        const it = page.items[index];
        m.markRead(it);
        m.request("github.detail", .{ .repo = m.detailRepo(), .kind = @tagName(m.detailKind()), .number = it.number, .pr = m.parent });
    }
    pub fn back(m: *Model) void {
        if (m.selected == null) return;
        m.invalidate();
        m.clearDetail();
        m.selected = null;
        m.phase = .ready;
        if (m.notice != .working) m.notice = .none;
    }
    // Leave the checks or files list and reopen the PR it belongs to.
    pub fn reopenParent(m: *Model) void {
        if (m.parent == 0) return;
        m.parent = 0;
        m.invalidate();
        m.clearList();
        m.kind = .pulls;
        m.open(0);
    }
    pub fn openUrl(m: *Model, url: Str) void {
        if (m.stopped or !markdown.webUrl(url)) return;
        // The host bridge accepts lowercase schemes. Preserve path/query case.
        var normalized: [markdown.max_url]u8 = undefined;
        @memcpy(normalized[0..url.len], url);
        for (normalized[0..std.mem.indexOfScalar(u8, url, ':').?]) |*ch| ch.* = std.ascii.toLower(ch.*);
        _ = m.send("github.openUrl", .{ .url = normalized[0..url.len] });
    }
    pub fn openFile(m: *Model, path: Str, line: i64) void {
        if (m.stopped or path.len == 0) return;
        _ = m.send("github.openFile", .{ .path = path, .line = if (line > 0) line else 1 });
    }
    pub fn showDiff(m: *Model, title: Str, patch: Str, pr_number: u64) void {
        if (m.stopped or title.len == 0 or patch.len == 0) return;
        const limit: usize = 128 * 1024;
        var end = @min(patch.len, limit);
        while (end > 0 and end < patch.len and (patch[end] & 0xc0) == 0x80) end -= 1;
        var obuf: [64]u8 = undefined;
        var mbuf: [64]u8 = undefined;
        const orig_title = if (pr_number != 0)
            std.fmt.bufPrint(&obuf, "PR #{d} (base)", .{pr_number}) catch "Base"
        else
            "Base";
        const mod_title = if (pr_number != 0)
            std.fmt.bufPrint(&mbuf, "PR #{d} (head)", .{pr_number}) catch "Head"
        else
            "Head";
        _ = m.send("github.showDiff", .{ .title = title, .patch = patch[0..end], .originalTitle = orig_title, .modifiedTitle = mod_title });
    }
    pub fn loadBranch(m: *Model) void {
        if (m.stopped) return;
        if (m.branch_pending) |old| {
            m.branch_pending = null;
            if (m.cancel) |cancel| _ = cancel(m.owner, old);
        }
        m.branch_len = 0;
        m.branch_base_len = 0;
        m.branch_published = true;
        m.branch_prefill = false;
        const status = m.send("github.branch", .{}) orelse return;
        if (status == c.LITHE_NATIVE_OK) m.branch_pending = m.seq;
    }
    pub fn notify(m: *Model, level: Str, msg: Str) void {
        if (m.stopped or msg.len == 0) return;
        _ = m.send("github.notify", .{ .level = level, .text = msg });
    }
    fn reviewedPull(m: *const Model) bool {
        const it = m.item() orelse return false;
        const d = m.detail orelse return false;
        return m.detailKind() == .pulls and it.number != 0 and m.detailRepo().len != 0 and validHex(d.value.headSha, 40);
    }
    pub fn canMerge(m: *const Model) bool {
        if (!m.reviewedPull()) return false;
        const d = m.detail.?.value;
        return std.mem.eql(u8, d.state, "open") and std.mem.eql(u8, d.mergeable, "mergeable");
    }
    pub fn canCheckout(m: *const Model) bool {
        if (m.view != .repository or m.selectedRepo().len != 0 or !m.reviewedPull() or blank(m.item().?.headRef)) return false;
        const state = m.detail.?.value.state;
        return std.mem.eql(u8, state, "open") or std.mem.eql(u8, state, "draft");
    }
    pub fn previewCheckout(m: *Model) void {
        if (m.acting != null or !m.canCheckout()) return;
        m.preview = null;
        const it = m.item().?;
        m.action = .checkout;
        m.notice_number = it.number;
        m.message_len = 0;
        m.beginAct(m.send("github.act", .{ .repo = m.detailRepo(), .action = "checkoutPreview", .number = it.number, .headRef = it.headRef, .headSha = m.detail.?.value.headSha }), .previewing);
    }
    pub fn previewPublish(m: *Model) void {
        if (m.acting != null or m.sync_failed or m.account_pending != null or m.branch_len == 0 or m.resolved().len == 0) return;
        m.action = .publish;
        m.message_len = 0;
        m.publication = null;
        m.beginAct(m.send("github.act", .{ .repo = m.resolved(), .action = "publishPreview", .head = m.branchName() }), .previewing);
    }
    // Writes target the selected PR or issue; `create` and `publish` target the current repository.
    pub fn act(m: *Model, action: Action, body: Str, method: MergeMethod, form: *const Form) void {
        if (m.acting != null) return;
        const number = if (m.item()) |it| it.number else 0;
        const target = if (action == .create or action == .publish) m.resolved() else m.detailRepo();
        if (action != .create and action != .publish and number == 0) return;
        if (m.account_error or m.sync_failed or m.account_pending != null or m.login_len == 0) return;
        if (action == .publish and (m.publication == null or !std.mem.eql(u8, form.head(), m.branchName()))) return;
        if (action == .merge and !m.canMerge()) return;
        if (action == .checkout and (m.preview == null or !m.canCheckout())) return;
        defer m.preview = null;
        m.action = action;
        m.message_len = 0;
        m.notice_number = number;
        const status = switch (action) {
            .comment => m.send("github.act", .{ .repo = target, .action = "comment", .number = number, .body = body }),
            .approve, .request_changes => m.send("github.act", .{ .repo = target, .action = "review", .number = number, .event = if (action == .approve) "APPROVE" else "REQUEST_CHANGES", .body = body }),
            .merge => m.send("github.act", .{ .repo = target, .action = "merge", .number = number, .method = @tagName(method), .headSha = m.detail.?.value.headSha }),
            .checkout => m.send("github.act", .{ .repo = target, .action = "checkout", .number = number, .headRef = m.item().?.headRef, .headSha = m.detail.?.value.headSha, .previewToken = m.preview.?.token[0..] }),
            .create => m.send("github.act", .{ .repo = target, .action = "create", .title = form.title(), .head = form.head(), .base = form.base(), .body = form.body(), .draft = form.draft }),
            .publish => m.send("github.act", .{ .repo = target, .action = "publish", .head = form.head(), .previewToken = m.publication.?.proof[0..] }),
        };
        m.publication = null;
        m.beginAct(status, .working);
    }
    fn beginAct(m: *Model, result: ?u32, progress: Notice) void {
        const status = result orelse {
            m.notice = .failed;
            return;
        };
        m.notice = switch (status) {
            c.LITHE_NATIVE_OK => progress,
            c.LITHE_NATIVE_BUSY => .busy,
            else => .failed,
        };
        if (status == c.LITHE_NATIVE_OK) m.acting = m.seq;
    }
    pub fn search(m: *Model, input: Str) void {
        const query = std.mem.trim(u8, input, " \t\r\n");
        m.filter_too_long = query.len > m.filter.len;
        m.filter_len = if (m.filter_too_long) 0 else query.len;
        @memcpy(m.filter[0..m.filter_len], query[0..m.filter_len]);
        m.project();
    }
    fn filterBuf(m: *Model, field: FilterField) struct { buf: []u8, len: *usize } {
        return switch (field) {
            .author => .{ .buf = &m.f_author, .len = &m.f_author_len },
            .repo => .{ .buf = &m.f_repo, .len = &m.f_repo_len },
            .label => .{ .buf = &m.f_label, .len = &m.f_label_len },
            .assignee => .{ .buf = &m.f_assignee, .len = &m.f_assignee_len },
            .reviewer => .{ .buf = &m.f_reviewer, .len = &m.f_reviewer_len },
        };
    }
    pub fn filterText(m: *const Model, field: FilterField) Str {
        return switch (field) {
            .author => m.f_author[0..m.f_author_len],
            .repo => m.f_repo[0..m.f_repo_len],
            .label => m.f_label[0..m.f_label_len],
            .assignee => m.f_assignee[0..m.f_assignee_len],
            .reviewer => m.f_reviewer[0..m.f_reviewer_len],
        };
    }
    pub fn setFilterText(m: *Model, field: FilterField, text: Str) void {
        const target = m.filterBuf(field);
        const value = std.mem.trim(u8, text, " \t\r\n");
        target.len.* = @min(value.len, target.buf.len);
        @memcpy(target.buf[0..target.len.*], value[0..target.len.*]);
        m.project();
    }
    pub fn setReviewFilter(m: *Model, value: ReviewFilter) void {
        m.review_filter = value;
        m.project();
    }
    pub fn setMine(m: *Model, value: bool) void {
        m.mine = value;
        m.project();
    }
    // Number of active filters, including the keyword and kind tab.
    pub fn activeFilters(m: *const Model) usize {
        var count: usize = 0;
        if (m.f_author_len != 0) count += 1;
        if (m.f_repo_len != 0) count += 1;
        if (m.review_filter != .any) count += 1;
        if (m.f_label_len != 0) count += 1;
        if (m.f_assignee_len != 0) count += 1;
        if (m.f_reviewer_len != 0) count += 1;
        if (m.mine) count += 1;
        if (m.filter_len != 0) count += 1;
        if (m.kind_filter != .all) count += 1;
        return count;
    }
    pub fn resetFilters(m: *Model) void {
        m.filter_len = 0;
        m.filter_too_long = false;
        m.kind_filter = .all;
        m.f_author_len = 0;
        m.f_repo_len = 0;
        m.f_label_len = 0;
        m.f_assignee_len = 0;
        m.f_reviewer_len = 0;
        m.review_filter = .any;
        m.mine = false;
        m.filter_reset = true;
        m.project();
    }
    fn repoMatches(name: Str, want: Str) bool {
        if (std.ascii.eqlIgnoreCase(name, want)) return true;
        if (std.mem.indexOfScalar(u8, name, '/')) |slash| return std.ascii.eqlIgnoreCase(name[slash + 1 ..], want);
        return false;
    }
    fn matchesInbox(m: *const Model, it: Item, viewer: Str) bool {
        if (m.inboxStyle() and m.kind != .files and m.kind != .checks) {
            if (m.f_author_len != 0 and !std.ascii.eqlIgnoreCase(it.author, resolveUser(m.filterText(.author), viewer))) return false;
            if (m.review_filter != .any and it.review() != m.review_filter) return false;
            if (m.view == .inbox and m.f_repo_len != 0 and !repoMatches(it.repo, m.filterText(.repo))) return false;
            if (m.f_label_len != 0 and !listHas(it.labels, m.filterText(.label))) return false;
            if (m.f_assignee_len != 0 and !listHas(it.assignees, resolveUser(m.filterText(.assignee), viewer))) return false;
            if (m.f_reviewer_len != 0 and !listHas(it.reviewers, resolveUser(m.filterText(.reviewer), viewer))) return false;
            if (m.mine and !related(it, viewer)) return false;
        }
        return matchesQuery(it, viewer, m.filter[0..m.filter_len]);
    }
    fn project(m: *Model) void {
        m.count = 0;
        m.all_count = 0;
        m.issue_count = 0;
        m.pr_count = 0;
        m.tree_count = 0;
        m.list_key = if (m.list_key == std.math.maxInt(u32)) 100 else m.list_key + 1;
        const page = m.pageOf() orelse return;
        if (m.filter_too_long) return;
        if (m.kind == .files) {
            m.projectFiles(page);
            return;
        }
        for (page.items, 0..) |it, i| {
            if (!matchesInbox(m, it, page.viewer)) continue;
            m.all_count += 1;
            if (it.pull) m.pr_count += 1 else m.issue_count += 1;
            if (m.kind != .checks) {
                if (m.kind_filter == .pr and !it.pull) continue;
                if (m.kind_filter == .issues and it.pull) continue;
            }
            if (m.count >= m.matches.len) break;
            m.matches[m.count] = i;
            m.count += 1;
        }
    }
    // Files are shown as one scrollable, folded tree of directory chains.
    fn projectFiles(m: *Model, page: *const Page) void {
        var arena = std.heap.ArenaAllocator.init(alloc);
        defer arena.deinit();
        const a = arena.allocator();
        var root = BuildNode{};
        var matched: usize = 0;
        for (page.items, 0..) |it, i| {
            if (!matchesQuery(it, page.viewer, m.filter[0..m.filter_len])) continue;
            matched += 1;
            if (i > std.math.maxInt(u16)) continue;
            insertFileNode(a, &root, it.title, @intCast(i)) catch return;
        }
        m.all_count = matched;
        sortNodeChildren(&root);
        m.tree_count = 0;
        m.flattenTree(&root, 0, 0, m.filter_len != 0);
        m.count = m.tree_count;
    }
    fn flattenTree(m: *Model, node: *const BuildNode, depth: u8, parent_dir_len: usize, expand_all: bool) void {
        for (node.children.items) |child| {
            if (m.tree_count >= m.tree_rows.len) return;
            if (child.file) |index| {
                m.tree_rows[m.tree_count] = .{ .item = index, .depth = depth, .label = child.name };
                m.tree_count += 1;
                continue;
            }
            // Single-child folder chains read as one path, like a Git file tree.
            var end = child;
            while (end.children.items.len == 1 and end.children.items[0].file == null) end = end.children.items[0];
            const start = if (parent_dir_len == 0) 0 else parent_dir_len + 1;
            const label = if (start < end.dir.len) end.dir[start..] else end.dir;
            m.tree_rows[m.tree_count] = .{ .item = firstFileIndex(end), .folder = true, .depth = depth, .label = label, .dir = end.dir };
            m.tree_count += 1;
            if (!expand_all and m.isFolded(end.dir)) continue;
            m.flattenTree(end, depth + 1, end.dir.len, expand_all);
        }
    }
    pub fn isFolded(m: *const Model, dir: Str) bool {
        for (m.folded[0..m.folded_len]) |entry| if (std.mem.eql(u8, entry, dir)) return true;
        return false;
    }
    pub fn toggleFold(m: *Model, dir: Str) void {
        for (m.folded[0..m.folded_len], 0..) |entry, i| {
            if (std.mem.eql(u8, entry, dir)) {
                m.folded[i] = m.folded[m.folded_len - 1];
                m.folded_len -= 1;
                m.project();
                return;
            }
        }
        if (m.folded_len < m.folded.len) {
            m.folded[m.folded_len] = dir;
            m.folded_len += 1;
        }
        m.project();
    }
    // Lay the commits out in lanes, newest at the top and parents below.
    pub fn buildCommitGraph(m: *Model) void {
        m.commit_graph_len = 0;
        const detail = m.detail orelse return;
        const commits = detail.value.commits;
        var lanes: [max_lanes]Str = @splat("");
        var lane_count: usize = 0;
        for (commits, 0..) |commit, i| {
            if (i >= m.commit_graph.len) break;
            const oid = if (commit.oid.len != 0) commit.oid else commit.sha;
            var top: u16 = 0;
            for (0..lane_count) |l| if (lanes[l].len != 0) {
                top |= @as(u16, 1) << @intCast(l);
            };
            var lane: usize = max_lanes;
            for (0..lane_count) |l| {
                if (lanes[l].len != 0 and std.mem.eql(u8, lanes[l], oid)) {
                    lane = l;
                    break;
                }
            }
            if (lane == max_lanes) {
                for (0..lane_count) |l| if (lanes[l].len == 0) {
                    lane = l;
                    break;
                };
                if (lane == max_lanes and lane_count < max_lanes) {
                    lane = lane_count;
                    lane_count += 1;
                }
                if (lane == max_lanes) lane = max_lanes - 1;
            }
            var row = CommitGraphRow{ .lane = @intCast(lane), .top_mask = top };
            var next = lanes;
            var parents: usize = 0;
            if (commit.parents.len != 0 and commit.parents[0].len != 0) {
                next[lane] = commit.parents[0];
                row.parent_lanes[parents] = @intCast(lane);
                parents += 1;
            } else {
                next[lane] = "";
            }
            if (commit.parents.len > 1) {
                for (commit.parents[1..@min(commit.parents.len, row.parent_lanes.len + 1)]) |parent| {
                    if (parent.len == 0 or parents >= row.parent_lanes.len) continue;
                    var pl: usize = max_lanes;
                    for (0..lane_count) |l| {
                        if (l != lane and next[l].len != 0 and std.mem.eql(u8, next[l], parent)) {
                            pl = l;
                            break;
                        }
                    }
                    if (pl == max_lanes) {
                        for (0..lane_count) |l| if (next[l].len == 0) {
                            pl = l;
                            break;
                        };
                        if (pl == max_lanes and lane_count < max_lanes) {
                            pl = lane_count;
                            lane_count += 1;
                        }
                        if (pl == max_lanes) continue;
                        next[pl] = parent;
                    }
                    row.parent_lanes[parents] = @intCast(pl);
                    parents += 1;
                }
            }
            row.parent_count = @intCast(parents);
            row.lanes = @intCast(@max(lane_count, lane + 1));
            var bottom: u16 = 0;
            for (0..lane_count) |l| if (next[l].len != 0) {
                bottom |= @as(u16, 1) << @intCast(l);
            };
            row.bottom_mask = bottom;
            lanes = next;
            m.commit_graph[i] = row;
            m.commit_graph_len = i + 1;
        }
    }
    fn sameTargets(a: []const Str, b: []const Str) bool {
        if (a.len != b.len) return false;
        for (a, b) |x, y| if (!std.ascii.eqlIgnoreCase(x, y)) return false;
        return true;
    }
    fn receiveRepos(m: *Model, status: u32, result: [*c]const u8, len: u32) void {
        m.repos_pending = null;
        m.prefs_error = true;
        if (status != c.LITHE_NATIVE_OK or result == null or len == 0 or len > max_reply) {
            if (m.view == .repository and m.phase == .idle) m.phase = .failed;
            return;
        }
        const parsed = std.json.parseFromSlice(Repos, alloc, result[0..len], .{ .allocate = .alloc_always }) catch {
            if (m.view == .repository and m.phase == .idle) m.phase = .failed;
            return;
        };
        var ok = parsed.value.registered.len <= max_repos and validRepo(parsed.value.selected);
        for (parsed.value.registered) |entry| ok = ok and entry.len != 0 and validRepo(entry);
        if (!ok) {
            parsed.deinit();
            if (m.view == .repository and m.phase == .idle) m.phase = .failed;
            return;
        }
        m.prefs_error = false;
        if (m.repos_write) publish(m, prefs_event);
        const unchanged = m.repos != null and std.ascii.eqlIgnoreCase(m.selectedRepo(), parsed.value.selected);
        const refresh_inbox = m.view == .inbox and (m.repos == null or !sameTargets(m.repos.?.value.registered, parsed.value.registered));
        if (m.repos) |old| old.deinit();
        m.repos = parsed;
        if (m.editor_number != 0) return;
        if (refresh_inbox) m.inboxRefresh();
        if (unchanged) return;
        const selected = parsed.value.selected;
        m.repo_len = selected.len;
        @memcpy(m.repo_buf[0..selected.len], selected);
        if (m.view == .repository) m.loadRepoList(1);
    }
    fn receiveInbox(m: *Model, index: usize, status: u32, result: [*c]const u8, len: u32) void {
        m.inbox_ids[index] = 0;
        if (m.inbox_pending > 0) m.inbox_pending -= 1;
        var ok = false;
        if (status == c.LITHE_NATIVE_OK and result != null and len != 0 and len <= max_reply) {
            if (std.json.parseFromSlice(Page, alloc, result[0..len], .{ .allocate = .alloc_always })) |page| {
                if (validPage(page.value)) {
                    if (m.inbox_results[index]) |old| old.deinit();
                    m.inbox_results[index] = page;
                    ok = true;
                } else page.deinit();
            } else |_| {}
        }
        if (!ok) {
            const name = m.inbox_repo_bufs[index][0..m.inbox_repo_lens[index]];
            // The project origin simply has no repository to contribute.
            if (name.len != 0) m.appendFailed(name);
        }
        m.rebuildMerged();
        if (m.inbox_pending == 0) m.phase = .ready;
    }
    fn receiveAct(m: *Model, status: u32, result: [*c]const u8, len: u32) void {
        const previewing = m.notice == .previewing;
        m.acting = null;
        m.notice = .failed;
        if (status != c.LITHE_NATIVE_OK or result == null or len == 0 or len > max_reply) return;
        const parsed = std.json.parseFromSlice(Outcome, alloc, result[0..len], .{ .allocate = .alloc_always }) catch return;
        defer parsed.deinit();
        const out = parsed.value;
        if (!out.ok) {
            const text = out.message[0..@min(out.message.len, max_message)];
            if (std.unicode.utf8ValidateSlice(text)) {
                @memcpy(m.message_buf[0..text.len], text);
                m.message_len = text.len;
            }
            m.notice = .rejected;
            return;
        }
        if (previewing) {
            if (m.action == .publish) {
                if (!std.mem.eql(u8, out.branch, m.branchName()) or !validHex(out.headSha, 40) or !validHex(out.previewToken, 64)) return;
                m.publication = .{ .sha = out.headSha[0..40].*, .proof = out.previewToken[0..64].* };
                m.notice = .none;
                return;
            }
            if (!m.canCheckout() or out.number != m.notice_number or out.number != m.item().?.number) return;
            if (blank(out.branch) or out.branch.len > 255 or !validHex(out.previewToken, 64)) return;
            for (out.branch) |ch| if (std.ascii.isControl(ch)) return;
            m.preview = .{ .branch_len = out.branch.len, .token = out.previewToken[0..64].* };
            @memcpy(m.preview.?.branch[0..out.branch.len], out.branch);
            m.notice = .none;
            return;
        }
        if (out.previewToken.len != 0 or out.branch.len != 0) return;
        m.notice = .done;
        publish(m, data_event);
        if (out.number != 0) m.notice_number = out.number;
        switch (m.action) {
            .comment, .approve, .request_changes, .merge => {
                if (m.action != .merge) m.sent = true else m.toast = .merge;
                // Show the new comment, review or merged state.
                if (m.selected) |index| m.open(index);
            },
            .create => {
                m.created = true;
                m.toast = .create;
                if (out.number != 0) m.reopen_number = out.number;
                m.loadRepoList(1);
            },
            .checkout => {
                m.toast = .checkout;
            },
            .publish => {
                m.branch_published = true;
                m.toast = .publish;
            },
        }
    }
    fn receiveBranch(m: *Model, status: u32, result: [*c]const u8, len: u32) void {
        m.branch_pending = null;
        if (status != c.LITHE_NATIVE_OK or result == null or len == 0 or len > max_reply) return;
        const parsed = std.json.parseFromSlice(BranchInfo, alloc, result[0..len], .{ .allocate = .alloc_always, .ignore_unknown_fields = true }) catch return;
        defer parsed.deinit();
        const info = parsed.value;
        if (info.branch.len == 0 or info.branch.len > m.branch_buf.len) return;
        @memcpy(m.branch_buf[0..info.branch.len], info.branch);
        m.branch_len = info.branch.len;
        m.branch_published = info.published;
        const base_len = @min(info.base.len, m.branch_base_buf.len);
        @memcpy(m.branch_base_buf[0..base_len], info.base[0..base_len]);
        m.branch_base_len = base_len;
        m.branch_prefill = true;
    }
    fn receiveMore(m: *Model, status: u32, result: [*c]const u8, len: u32) void {
        m.phase = .ready;
        const target = m.comment_target orelse return;
        m.comment_target = null;
        m.more_failed = true;
        if (status != c.LITHE_NATIVE_OK or result == null or len == 0 or len > max_reply) return;
        const detail = std.json.parseFromSlice(Detail, alloc, result[0..len], .{ .allocate = .alloc_always }) catch return;
        const d = detail.value;
        var ok = short(d) and d.labels.len <= 50 and d.comments.len <= max_comments;
        for (d.comments) |comment| ok = ok and comment.author.len <= 256 and comment.created.len <= 64;
        if (!ok) return detail.deinit();
        if (m.comment_data) |page| page.deinit();
        m.detail_page = target;
        m.comment_data = detail;
        m.more_failed = false;
    }
    fn receive(m: *Model, id: u64, status: u32, result: [*c]const u8, len: u32) void {
        if (m.stopped) return;
        const current = m.pending == id or m.acting == id or m.compare_pending == id or m.thread_pending == id or std.mem.indexOfScalar(u64, &m.inbox_ids, id) != null;
        if (current and id != 0 and status == c.LITHE_NATIVE_OK and result != null and len <= 64) {
            const revoked = std.json.parseFromSlice(struct { signedOut: bool }, alloc, result[0..len], .{}) catch null;
            if (revoked) |msg| {
                defer msg.deinit();
                if (msg.value.signedOut) {
                    publish(m, identity_event);
                    m.resetIdentity();
                    m.account_error = false;
                    m.account_known = true;
                    return;
                }
            }
        }
        if (m.compare_pending == id) {
            m.compare_pending = null;
            m.compare_failed = true;
            if (status != c.LITHE_NATIVE_OK or result == null or len == 0 or len > max_reply) return;
            const parsed = std.json.parseFromSlice(Comparison, alloc, result[0..len], .{ .allocate = .alloc_always }) catch return;
            if (parsed.value.base.len > 255 or parsed.value.files.len > 300 or parsed.value.commits.len > 250) return parsed.deinit();
            m.comparison = parsed;
            m.compare_failed = false;
            return;
        }
        if (m.thread_pending == id) {
            m.thread_pending = null;
            m.thread_failed = true;
            if (status != c.LITHE_NATIVE_OK or result == null or len == 0 or len > max_reply) return;
            const parsed = std.json.parseFromSlice(Detail, alloc, result[0..len], .{ .allocate = .alloc_always }) catch return;
            if (parsed.value.threadsFailed or parsed.value.threads.len > max_comments) return parsed.deinit();
            for (parsed.value.threads) |thread| if (thread.path.len > 512 or thread.author.len > 256 or thread.created.len > 64) return parsed.deinit();
            if (m.thread_data) |old| old.deinit();
            m.thread_data = parsed;
            m.thread_page = m.thread_target;
            m.thread_failed = false;
            return;
        }
        if (m.editor_request == id) {
            m.editor_request = null;
            m.editor_failed = status != c.LITHE_NATIVE_OK;
            return;
        }
        if (m.account_pending == id) return m.receiveAccount(status, result, len);
        if (m.acting == id) return m.receiveAct(status, result, len);
        if (m.repos_pending == id) return m.receiveRepos(status, result, len);
        if (m.branch_pending == id) return m.receiveBranch(status, result, len);
        for (m.inbox_ids, 0..) |pid, index| {
            if (pid == id) return m.receiveInbox(index, status, result, len);
        }
        if (m.pending != id) return;
        m.pending = null;
        if (m.comment_target != null) return m.receiveMore(status, result, len);
        m.phase = .failed;
        if (status != c.LITHE_NATIVE_OK) return;
        m.phase = .malformed;
        if (result == null or len == 0 or len > max_reply) return;
        const options = std.json.ParseOptions{ .allocate = .alloc_always };
        if (m.selected != null) {
            const detail = std.json.parseFromSlice(Detail, alloc, result[0..len], options) catch return;
            const d = detail.value;
            var ok = short(d) and d.headRef.len <= 255 and d.branch.len <= 600 and d.labels.len <= 50 and d.comments.len <= max_comments and d.threads.len <= max_comments;
            ok = ok and d.reviewers.len <= 100 and d.assignees.len <= 100 and d.milestone.len <= 512 and d.commits.len <= max_commits;
            if (d.linkedIssues) |issues| ok = ok and issues.len <= 10;
            for (d.labels) |label| ok = ok and label.len <= 100;
            for (d.comments) |comment| ok = ok and comment.author.len <= 256 and comment.created.len <= 64;
            for (d.threads) |thread| ok = ok and thread.path.len <= 512 and thread.author.len <= 256 and thread.created.len <= 64;
            for (d.commits) |commit| {
                ok = ok and commit.oid.len <= 64 and commit.sha.len <= 64 and commit.message.len <= 4096 and commit.parents.len <= 8;
                for (commit.parents) |parent| ok = ok and parent.len <= 64;
            }
            if (!ok) {
                detail.deinit();
                return;
            }
            m.detail = detail;
            m.phase = .ready;
            m.buildCommitGraph();
        } else {
            const list = std.json.parseFromSlice(Page, alloc, result[0..len], options) catch return;
            if (!validPage(list.value)) {
                list.deinit();
                return;
            }
            if (m.list) |old| old.deinit();
            m.list = list;
            m.phase = .ready;
            m.project();
            if (m.reopen_number != 0) {
                const number = m.reopen_number;
                m.reopen_number = 0;
                for (list.value.items, 0..) |it, i| {
                    if (it.number == number) {
                        m.activate(i);
                        break;
                    }
                }
            }
        }
    }
};

// One icon-only button's paint callback data: the host call pointer and the
// vector path it draws inside the button bounds. Kept per instance so the
// pointer stays valid for as long as the control can be painted.
pub const PaintIcon = struct {
    call: c.VivaCall,
    cmds: []const c.VivaPathCommand,
    view_box: f32,
    stroke: f32,
    size: f32,
    accent: bool = false,
};
pub const max_paint_icons = 12;
// Paint callback data for one commit graph row; stable for the instance lifetime.
pub const CommitPaint = struct { instance: *Instance, row: usize };

// Model is the first field of the enclosing instance; use a shared wrapper
// rather than assuming Zig's automatic field layout matches a C structure.
pub const Instance = struct {
    model: Model,
    peer: ?*Instance = null,
    events: std.atomic.Value(u8) = .init(0),
    compare_open: bool = false,
    call: c.VivaCall,
    generation: u64,
    paint_icons: [max_paint_icons]PaintIcon = undefined,
    commit_paint: [max_commits]CommitPaint = undefined,
    zh: bool = false,
    clear_filter: bool = false,
    // The search field stays hidden until Cmd+F opens it for the current list.
    search_open: bool = false,
    focus_search: bool = false,
    copy: enum { idle, copied, failed } = .idle,
    body_start: usize = 0,
    body_seq: u64 = 0,
    wide_detail: bool = false,
    metadata_open: bool = false,
    commits_open: bool = false,
    next_section: ?Kind = null,
    markdown_budget: usize = 0,
    // Composer, merge dialog and new pull request form.
    clear_compose: bool = false,
    pressed: ?Action = null,
    merge_reset: bool = false,
    merge_method: MergeMethod = .squash,
    create_open: bool = false,
    draft_preview: bool = false,
    restore_draft: bool = false,
    account_open: bool = false,
    logout_confirm: bool = false,
    color_open: bool = false,
    color_index: usize = 0,
    color_reset: bool = false,
    dark: bool = false,
    color_valid: bool = false,
    color_value: [7]u8 = undefined,
    next_checks: i64 = 0,
    checks_due: bool = false,
    create_reset: bool = false,
    repo_open: bool = false,
    clicked_review: ReviewFilter = .any,
    fold_requested: bool = false,
    fold_dir: Str = "",
    add_open: bool = false,
    add_reset: bool = false,
    add_error: bool = false,
    form: Form = .{},
    pub fn from(raw: ?*anyopaque) *Instance {
        return @ptrCast(@alignCast(raw.?));
    }
};
// The native loader caches one image per digest. Never borrow a peer's model
// from another UI thread. Snapshot only the immutable redraw handles under lock.
const identity_event = 1;
const prefs_event = 2;
const data_event = 4;
var peers: ?*Instance = null;
var lock: std.atomic.Mutex = .unlocked;
fn acquire() void {
    while (!lock.tryLock()) std.atomic.spinLoopHint();
}
pub fn attach(s: *Instance) void {
    acquire();
    defer lock.unlock();
    s.peer = peers;
    peers = s;
}
pub fn detach(s: *Instance) void {
    acquire();
    defer lock.unlock();
    var link = &peers;
    while (link.*) |other| {
        if (other == s) {
            link.* = other.peer;
            s.peer = null;
            return;
        }
        link = &other.peer;
    }
}
fn publish(m: *Model, flags: u8) void {
    const Handle = struct { call: c.VivaCall, owner: u64, generation: u64 };
    var handles: std.ArrayList(Handle) = .empty;
    defer handles.deinit(alloc);
    acquire();
    var cursor = peers;
    while (cursor) |other| : (cursor = other.peer) {
        if (&other.model == m) continue;
        _ = other.events.fetchOr(flags, .release);
        handles.append(alloc, .{ .call = other.call, .owner = other.model.owner, .generation = other.generation }) catch break;
    }
    lock.unlock();
    for (handles.items) |h| _ = c.viva_request_redraw(h.call, h.owner, h.generation);
}
pub fn invalidate(s: *Instance, topic: Str) void {
    const flags: u8 = if (std.mem.eql(u8, topic, "account")) identity_event else if (std.mem.eql(u8, topic, "preferences")) prefs_event else return;
    _ = s.events.fetchOr(flags, .release);
}
pub fn sync(s: *Instance) void {
    const flags = s.events.swap(0, .acquire);
    if (flags == 0) return;
    const m = &s.model;
    if (flags & identity_event != 0) {
        m.resetIdentity();
        m.account_known = false;
        m.account_error = false;
        return;
    }
    if (m.login_len == 0) return;
    if (flags & prefs_event != 0) {
        // Never retarget an open PR draft or replace the previous value used by
        // an in-progress color edit. Apply the invalidation after the dialog.
        if (m.repos_pending != null or s.create_open or s.color_open or m.acting != null or m.account_pending != null) {
            _ = s.events.fetchOr(prefs_event, .release);
        } else m.loadRepos();
    }
    if (flags & data_event != 0) {
        if (m.acting != null or s.create_open or m.merge_open or m.preview != null or m.account_pending != null or m.repos_pending != null) {
            _ = s.events.fetchOr(data_event, .release);
            return;
        }
        if (m.selected) |index| m.open(index) else if (m.view == .inbox) m.inboxRefresh() else if (m.parent == 0) m.loadRepoList(m.page) else m.load(m.repo(), m.kind, m.page, m.parent);
    }
}
fn complete(raw: ?*anyopaque, id: u64, status: u32, result: [*c]const u8, len: u32) callconv(.c) void {
    const s = Instance.from(raw orelse return);
    // Completions may be delivered before the next draw. Retire the old IDs first.
    if (s.events.load(.acquire) & identity_event != 0) sync(s);
    s.model.receive(id, status, result, len);
}
