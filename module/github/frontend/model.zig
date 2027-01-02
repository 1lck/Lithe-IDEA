const std = @import("std");
const markdown = @import("markdown.zig");
const reader = @import("reader.zig");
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
    labelColors: []const Str = &.{},
    assignees: []const Str = &.{},
    reviewers: []const Str = &.{},
    reviewStatus: Str = "",
    draft: bool = false,
    partial: bool = false,
    additions: u64 = 0,
    deletions: u64 = 0,
    conflict: bool = false,
    checks: Str = "",
    oldPath: Str = "",
    viewed: bool = false,
    size: u64 = 0,

    // Only the backend can establish a viewer-specific request. REST search
    // supplies a draft flag but no viewer history; never infer from reviewers.
    pub fn review(it: Item) ReviewFilter {
        if (!it.pull or std.mem.eql(u8, it.state, "closed") or std.mem.eql(u8, it.state, "merged")) return .any;
        if (it.draft or std.mem.eql(u8, it.state, "draft")) return .draft;
        if (it.reviewStatus.len == 0 or std.mem.eql(u8, it.reviewStatus, "none")) return .any;
        return std.meta.stringToEnum(ReviewFilter, it.reviewStatus) orelse .unknown;
    }
};
// `stale` marks an answer the backend kept for a while: it shows while a new one is read.
pub const Page = struct { repo: Str, items: []const Item, hasNext: bool, viewer: Str = "", stale: bool = false };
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
pub const Detail = struct {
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
    additions: u64 = 0,
    deletions: u64 = 0,
    changedFiles: u64 = 0,
    checksTotal: u64 = 0,
    checksFailed: u64 = 0,
    checksPending: u64 = 0,
    labels: []const Str = &.{},
    labelColors: []const Str = &.{},
    comments: []const Comment = &.{},
    moreComments: bool = false,
    reviewers: []const Str = &.{},
    assignees: []const Str = &.{},
    milestone: Str = "",
    linkedIssues: ?[]const Str = null,
    commits: []const Commit = &.{},
    moreCommits: bool = false,
    stale: bool = false,
};
pub const Outcome = struct { ok: bool, number: u64 = 0, url: Str = "", message: Str = "", branch: Str = "", headSha: Str = "", previewToken: Str = "" };
const CheckoutPreview = struct {
    branch: [255]u8 = undefined,
    branch_len: usize,
    token: [64]u8,
};
pub const ReviewState = enum { queued, running, waiting, ready, posted, cancelled, failed };
// What the backend keeps of one AI review. Its text comes separately.
pub const ReviewRecord = struct {
    id: Str,
    repo: Str,
    number: u64,
    title: Str = "",
    headSha: Str = "",
    state: ReviewState,
    reason: Str = "",
    run: Str = "",
    pub fn active(r: ReviewRecord) bool {
        return r.state == .queued or r.state == .running or r.state == .waiting;
    }
};
pub const ReviewSettings = struct { prompt: Str = "", format: Str = "", agent: Str = "", ask: bool = false, auto: bool = false };
const Reviews = struct { settings: ReviewSettings, defaults: struct { prompt: Str, format: Str }, records: []const ReviewRecord };
const ReviewText = struct { id: Str, body: Str };
const Agents = struct { agents: []const struct { id: Str, name: Str } };
pub const ReviewCall = enum { start, save, remove, cancel, open, explain, ask, fix };
pub const Sort = enum { updated, newest, oldest, largest };
/// View presets are names for common filters.
pub const Preset = enum { pulls, mine, requested, drafts, issues, everything, other };
const Avatar = struct {
    login_buf: [39]u8 = undefined,
    login_len: usize = 0,
    state: enum { wanted, loading, ready, failed } = .wanted,
    request: u64 = 0,
    bytes: []u8 = &.{},
    // The image the surface registered for it.
    handle: u64 = 0,
};
const ReviewItem = struct { repo: Str, number: u64, title: Str };
// One pull request chosen for review. It outlives the page it was chosen on.
const Pick = struct {
    repo_buf: [max_repo]u8 = undefined,
    repo_len: usize = 0,
    number: u64 = 0,
    title_buf: [256]u8 = undefined,
    title_len: usize = 0,
    fn is(p: *const Pick, name: Str, number: u64) bool {
        return p.number == number and std.ascii.eqlIgnoreCase(p.repo_buf[0..p.repo_len], name);
    }
};
pub const BranchInfo = struct { branch: Str = "", published: bool = false, base: Str = "", branches: []const Str = &.{} };
/// What a new pull request can choose from.
pub const Options = struct {
    base: Str = "",
    // Whether the account may set people, labels and a milestone.
    assign: bool = false,
    labels: []const Str = &.{},
    labelColors: []const Str = &.{},
    users: []const Str = &.{},
    milestones: []const struct { number: u64, title: Str } = &.{},
    templates: []const struct { name: Str, body: Str } = &.{},
};
pub const Commits = struct { ahead: u64, behind: u64, commits: []const struct { title: Str, body: Str } };
pub const max_options = 100;
/// Chosen are places in a list of Options.
pub const Chosen = std.StaticBitSet(max_options);
const max_chosen = 50;
pub const Phase = enum { idle, loading, ready, cancelled, failed, invalid, busy, malformed };
pub const Action = enum { comment, approve, request_changes, merge, create, checkout, publish, ready, draft, close, reopen };
// A cancelled preview is read-only; only a sent write can have an unknown result.
pub const Notice = enum { none, previewing, working, done, rejected, failed, busy, unknown };
pub const MergeMethod = enum { merge, squash, rebase };
pub const alloc = std.heap.c_allocator;
pub const max_body = 65536;
pub const max_repo = 140;
const max_rows = 1500;
const max_avatars = 128;
const max_avatar_requests = 4;
const max_commits = 100;
const max_comments = 100;
const max_reply = 1024 * 1024;
const max_message = 512;
pub const max_repos = 64;
pub const max_picks = 20;
pub const max_prompt = 16 * 1024;
pub const max_format = 8 * 1024;
const max_number = 9007199254740991;
const no_head: [40]u8 = @splat('0');

pub fn isRunning(state: Str) bool {
    for ([_]Str{ "queued", "in_progress", "pending", "waiting", "requested" }) |name| if (std.ascii.eqlIgnoreCase(name, state)) return true;
    return false;
}
pub fn containsIgnoreCase(haystack: Str, needle: Str) bool {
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
    if (it.headRef.len > 255 or it.baseRef.len > 255 or it.updatedAt.len > 64 or it.reviewStatus.len > 32 or it.checks.len > 32) return false;
    if (it.labels.len > 20 or it.labelColors.len > 20 or it.assignees.len > 10 or it.reviewers.len > 100) return false;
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
pub fn clip(text: Str, limit: usize) Str {
    var end = @min(text.len, limit);
    while (end > 0 and end < text.len and text[end] & 0xc0 == 0x80) end -= 1;
    return text[0..end];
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
    reviewers: Chosen = .empty,
    assignees: Chosen = .empty,
    labels: Chosen = .empty,
    milestone: ?usize = null,
    // What was filled in for the user, until the user changes it.
    auto_title: u64 = 0,
    auto_body: u64 = 0,
    body_from: union(enum) { auto, template: usize, commits, blank } = .auto,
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
    /// own tells whether the user wrote the text, which then stays as it is.
    pub fn own(text: Str, filled: u64) bool {
        return !blank(text) and std.hash.Wyhash.hash(0, text) != filled;
    }
    /// toggle adds or removes one, up to what GitHub accepts at once.
    pub fn toggle(chosen: *Chosen, index: usize) void {
        if (chosen.isSet(index) or chosen.count() < max_chosen) chosen.toggle(index);
    }
};

/// Target is one pull request or issue, with the title the list had for it.
pub const Target = struct {
    repo_buf: [max_repo]u8 = undefined,
    repo_len: usize = 0,
    title_buf: [256]u8 = undefined,
    title_len: usize = 0,
    pull: bool,
    number: u64,
    fn init(name: Str, title_text: Str, pull: bool, number: u64) ?Target {
        if (number == 0 or number > max_number or name.len == 0 or !validRepo(name)) return null;
        const shown = clip(title_text, 256);
        var t = Target{ .repo_len = name.len, .title_len = shown.len, .pull = pull, .number = number };
        @memcpy(t.repo_buf[0..name.len], name);
        @memcpy(t.title_buf[0..shown.len], shown);
        return t;
    }
    pub fn repo(t: *const Target) Str {
        return t.repo_buf[0..t.repo_len];
    }
    pub fn title(t: *const Target) Str {
        return t.title_buf[0..t.title_len];
    }
};

/// Seed is what the list knew of a pull request or issue. Its page shows it until the rest is read.
pub const Seed = struct {
    title: Str = "",
    state: Str = "",
    author: Str = "",
    url: Str = "",
    headRef: Str = "",
    baseRef: Str = "",
    updatedAt: Str = "",
    additions: u64 = 0,
    deletions: u64 = 0,

    fn of(it: Item) Seed {
        return .{ .title = it.title, .state = if (it.draft) "draft" else it.state, .author = it.author, .url = it.url, .headRef = it.headRef, .baseRef = it.baseRef, .updatedAt = it.updatedAt, .additions = it.additions, .deletions = it.deletions };
    }
    fn valid(s: Seed) bool {
        return s.title.len != 0 and short(s) and s.headRef.len <= 255 and s.baseRef.len <= 255 and s.updatedAt.len <= 64;
    }
};
const Merged = struct { arena: std.heap.ArenaAllocator, page: Page };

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
    // The remote branches, the newest first.
    branches: ?std.json.Parsed(BranchInfo) = null,
    options: ?std.json.Parsed(Options) = null,
    options_pending: ?u64 = null,
    options_failed: bool = false,
    // The commits a new pull request would have, and the branches they were asked for.
    commits: ?std.json.Parsed(Commits) = null,
    commits_pending: ?u64 = null,
    commits_failed: bool = false,
    commits_for: u64 = 0,
    // Something arrived that the form can be filled from.
    suggest: bool = false,
    // The device code was not put on the clipboard yet.
    code_fresh: bool = false,
    repos: ?std.json.Parsed(Repos) = null,
    repo_buf: [max_repo]u8 = undefined,
    repo_len: usize = 0,
    view: View = .repository,
    state: StateFilter = .open,
    kind_filter: KindFilter = .pr,
    kind: Kind = .pulls,
    page: u32 = 1,
    // The pull request or issue this view reads; 0 in the sidebar.
    editor_number: u64 = 0,
    // The pull request page shows what the sidebar last opened.
    page_mode: bool = false,
    page_request: ?u64 = null,
    page_stale: bool = false,
    // What the page shall show next. Its instance takes it before it draws.
    target: ?Target = null,
    target_seed: ?std.json.Parsed(Seed) = null,
    seed: ?std.json.Parsed(Seed) = null,
    own_count: usize = 0,
    // A pull request on the page, which looks after the account for it.
    embedded: bool = false,
    pr: reader.Reader = .{},
    editor_request: ?u64 = null,
    editor_failed: bool = false,
    viewed_failed: bool = false,
    // The sidebar row whose pull request was opened last.
    opened: ?Target = null,
    sort: Sort = .updated,
    avatars: [max_avatars]Avatar = undefined,
    avatar_count: usize = 0,
    avatar_requests: usize = 0,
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
    // AI reviews. Lists and everything the user starts have a slot each, so a
    // conversation that takes a while to open does not hold back their progress.
    reviews: ?std.json.Parsed(Reviews) = null,
    reviews_pending: ?u64 = null,
    reviews_stale: bool = false,
    review_call: ReviewCall = .start,
    review_pending: ?u64 = null,
    review_note: enum { none, failed, text } = .none,
    review_note_buf: [max_message]u8 = undefined,
    review_note_len: usize = 0,
    review_saved: bool = false,
    // The write in flight sends an AI review and leaves the comment draft alone.
    review_sending: bool = false,
    review_text: ?std.json.Parsed(ReviewText) = null,
    review_text_state: ReviewState = .ready,
    review_text_pending: ?u64 = null,
    review_text_failed: bool = false,
    agents: ?std.json.Parsed(Agents) = null,
    agents_pending: ?u64 = null,
    picking: bool = false,
    picks: [max_picks]Pick = undefined,
    pick_count: usize = 0,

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
            if (m.page_request) |id| _ = cancel(m.owner, id);
            if (m.repos_pending) |id| _ = cancel(m.owner, id);
        }
        m.branch_pending = null;
        m.clearChoices();
        m.editor_request = null;
        m.page_request = null;
        m.page_stale = false;
        m.target = null;
        m.dropSeeds();
        m.repos_pending = null;
        m.clearReviews();
        m.publication = null;
        m.reopen_number = 0;
        m.notice = .none;
        m.state = .open;
        m.view = .repository;
        m.sort = .updated;
        m.resetFilters();
        m.pr.clear(m);
        m.phase = .idle;
        m.opened = null;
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
            m.code_fresh = true;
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
        if (m.reviews == null and (m.editor_number == 0 or m.kind == .pulls)) m.loadReviews();
        if (m.editor_number != 0) {
            if (m.phase == .idle) m.open(true);
        } else if (m.page_mode) m.loadTarget() else m.loadRepos();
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
    /// head is the newest commit of the pull request that is read, or zeros.
    pub fn head(m: *const Model) Str {
        if (m.detail) |d| if (d.value.headSha.len == 40) return d.value.headSha;
        return &no_head;
    }
    /// about is what can be said of it now: what was read, or what the list knew.
    pub fn about(m: *const Model) ?Detail {
        if (m.detail) |d| return d.value;
        const s = (m.seed orelse return null).value;
        return .{ .title = s.title, .body = "", .state = s.state, .url = s.url, .author = s.author, .headRef = s.headRef, .baseRef = s.baseRef, .updatedAt = s.updatedAt, .additions = s.additions, .deletions = s.deletions };
    }
    fn dropSeeds(m: *Model) void {
        for ([_]*?std.json.Parsed(Seed){ &m.seed, &m.target_seed }) |slot| {
            if (slot.*) |old| old.deinit();
            slot.* = null;
        }
    }
    /// item is the pull request or issue that is read.
    pub fn item(m: *const Model) ?Item {
        if (m.editor_number == 0) return null;
        const d = if (m.detail) |d| d.value else return .{ .number = m.editor_number, .repo = m.repo(), .pull = m.kind == .pulls, .title = "", .state = "", .author = "", .url = "" };
        return .{ .number = m.editor_number, .repo = m.repo(), .pull = m.kind == .pulls, .title = d.title, .state = d.state, .author = d.author, .url = d.url, .headRef = d.headRef, .baseRef = d.baseRef };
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
        // Keep the destination for Refresh, and what an earlier answer showed.
        m.phase = if (m.detail != null) .ready else .cancelled;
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
        if (m.comment_data) |page| page.deinit();
        m.comment_data = null;
        m.comment_target = null;
        m.more_failed = false;
        m.detail_page = 1;
    }
    pub fn loadComments(m: *Model, next_page: u32) void {
        if (m.stopped or m.pending != null or m.detail == null or next_page == 0 or next_page > 10000) return;
        m.more_failed = false;
        // The detail itself has the first page. What was read stays until it is
        // replaced, as this frame still draws it.
        if (next_page == 1) {
            m.detail_page = 1;
            return;
        }
        const target = m.item() orelse return;
        const status = m.send("github.detail", .{ .repo = m.repo(), .kind = @tagName(m.kind), .number = target.number, .pr = 0, .page = next_page }) orelse {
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
    // Not while a frame is drawn that still shows them.
    fn clearChoices(m: *Model) void {
        m.drop(&m.options_pending);
        m.drop(&m.commits_pending);
        if (m.branches) |old| old.deinit();
        if (m.options) |old| old.deinit();
        if (m.commits) |old| old.deinit();
        m.branches = null;
        m.options = null;
        m.commits = null;
        m.options_failed = false;
        m.commits_failed = false;
        m.commits_for = 0;
        m.suggest = false;
    }
    /// loadOptions asks for the people, labels, milestones and templates of the repository.
    pub fn loadOptions(m: *Model) void {
        m.drop(&m.options_pending);
        m.options_failed = m.send("github.options", .{ .repo = m.resolved() }) != @as(?u32, c.LITHE_NATIVE_OK);
        if (!m.options_failed) m.options_pending = m.seq;
    }
    /// choices are the options once they are known. What is chosen counts in them.
    pub fn choices(m: *const Model) ?*const Options {
        if (m.options_pending != null or m.options_failed) return null;
        return if (m.options) |*o| &o.value else null;
    }
    /// unpublished tells whether GitHub does not know the branch yet.
    pub fn unpublished(m: *const Model, name: Str) bool {
        return m.branch_len != 0 and !m.branch_published and std.mem.eql(u8, name, m.branchName());
    }
    /// loadCommits asks for the commits between the chosen branches, once for each pair.
    pub fn loadCommits(m: *Model, form: *const Form, again: bool) void {
        const from = form.head();
        const to = form.base();
        var wanted: u64 = 0;
        if (from.len != 0 and to.len != 0 and !std.mem.eql(u8, from, to) and !m.unpublished(from)) {
            var hash = std.hash.Wyhash.init(1);
            hash.update(from);
            hash.update(":");
            hash.update(to);
            wanted = hash.final();
        }
        if (wanted == m.commits_for and !again) return;
        m.drop(&m.commits_pending);
        m.commits_for = wanted;
        m.commits_failed = false;
        if (wanted == 0) return;
        m.commits_failed = m.send("github.commits", .{ .repo = m.resolved(), .head = from, .base = to }) != @as(?u32, c.LITHE_NATIVE_OK);
        if (!m.commits_failed) m.commits_pending = m.seq;
    }
    /// between are the commits of the chosen branches once they are known.
    pub fn between(m: *const Model) ?*const Commits {
        if (m.commits_for == 0 or m.commits_failed or m.commits_pending != null) return null;
        return if (m.commits) |*found| &found.value else null;
    }
    fn receiveOptions(m: *Model, bytes: ?Str) void {
        m.options_pending = null;
        m.options_failed = true;
        const parsed = std.json.parseFromSlice(Options, alloc, bytes orelse return, .{ .allocate = .alloc_always }) catch return;
        const o = parsed.value;
        if (o.base.len > 255 or @max(o.labels.len, o.users.len, o.milestones.len, o.templates.len) > max_options) return parsed.deinit();
        if (m.options) |old| old.deinit();
        m.options = parsed;
        m.options_failed = false;
        m.suggest = true;
    }
    fn receiveCommits(m: *Model, bytes: ?Str) void {
        m.commits_pending = null;
        m.commits_failed = true;
        const parsed = std.json.parseFromSlice(Commits, alloc, bytes orelse return, .{ .allocate = .alloc_always }) catch return;
        if (m.commits) |old| old.deinit();
        m.commits = parsed;
        m.commits_failed = false;
        m.suggest = true;
    }
    pub fn compare(m: *Model, form: *const Form) void {
        m.clearComparison();
        m.compare_failed = true;
        const rc = m.send("github.compare", .{ .repo = m.resolved(), .head = form.head(), .base = form.base() }) orelse return;
        if (rc != c.LITHE_NATIVE_OK) return;
        m.compare_failed = false;
        m.compare_pending = m.seq;
    }
    pub fn stop(m: *Model) void {
        // The host retires the bridge (cancelling workers) BEFORE stop.
        m.stopped = true;
        m.page_request = null;
        m.compare_pending = null;
        m.clearComparison();
        m.account_pending = null;
        m.pending = null;
        m.acting = null;
        m.repos_pending = null;
        m.branch_pending = null;
        m.reviews_pending = null;
        m.review_pending = null;
        m.review_text_pending = null;
        m.agents_pending = null;
        m.options_pending = null;
        m.commits_pending = null;
        m.clearChoices();
        m.clearReviews();
        m.clearInbox();
        m.clearList();
        m.dropSeeds();
        m.cancel = null;
        m.pr.clear(m);
        for (m.avatars[0..m.avatar_count]) |a| alloc.free(a.bytes);
        m.avatar_count = 0;
        if (m.repos) |value| value.deinit();
        m.repos = null;
        m.invoke = null;
        m.cancel = null;
    }
    /// drop gives up a request.
    pub fn drop(m: *Model, slot: *?u64) void {
        const id = slot.* orelse return;
        slot.* = null;
        if (m.cancel) |cancel| _ = cancel(m.owner, id);
    }
    pub fn send(m: *Model, name: Str, args: anytype) ?u32 {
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
    pub fn setSort(m: *Model, sort: Sort) void {
        m.sort = sort;
        m.project();
    }
    /// preset names the filters in use, if they have a name.
    pub fn preset(m: *const Model) Preset {
        const filters = m.activeFilters() - @intFromBool(m.filter_len != 0) - @intFromBool(m.kind_filter != .pr);
        if (filters == 0) return switch (m.kind_filter) {
            .pr => .pulls,
            .issues => .issues,
            .all => .everything,
        };
        if (filters != 1 or m.kind_filter != .pr) return .other;
        if (std.mem.eql(u8, m.filterText(.author), "@me")) return .mine;
        if (std.mem.eql(u8, m.filterText(.reviewer), "@me")) return .requested;
        return if (m.review_filter == .draft) .drafts else .other;
    }
    pub fn setPreset(m: *Model, value: Preset) void {
        const closed = m.state != .open;
        m.state = .open;
        m.resetFilters();
        switch (value) {
            .pulls, .other => {},
            .mine => m.setFilterText(.author, "@me"),
            .requested => m.setFilterText(.reviewer, "@me"),
            .drafts => m.setReviewFilter(.draft),
            .issues => m.setKindFilter(.issues),
            .everything => m.setKindFilter(.all),
        }
        if (closed and m.view == .repository) m.loadRepoList(1);
    }
    // The repository's list: open uses the inbox query, closed/all list PRs.
    pub fn loadRepoList(m: *Model, page: u32) void {
        if (m.stopped) return;
        m.invalidate();
        m.clearList();
        m.view = .repository;
        m.kind = if (m.state == .open) .inbox else .pulls;
        m.page = page;
        m.request("github.list", .{ .repo = m.repo(), .kind = @tagName(m.kind), .state = @tagName(m.state), .page = page, .number = 0 });
    }
    pub fn enterInbox(m: *Model) void {
        if (m.stopped or m.view == .inbox) return;
        m.endPicking();
        m.invalidate();
        m.clearList();
        m.view = .inbox;
        m.kind = .inbox;
        m.state = .open;
        m.inboxRefresh();
    }
    pub fn leaveInbox(m: *Model) void {
        if (m.view != .inbox) return;
        m.endPicking();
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
    pub fn inboxStyle(m: *const Model) bool {
        return m.view == .inbox or m.state == .open;
    }
    // The tab owns the target, never an index or pointer into a sidebar page.
    pub fn bindEditor(m: *Model, title: Str) bool {
        // The backend names the page in the language of the app. A tab restored
        // after a language change still has the other name.
        if (std.mem.eql(u8, title, "Pull Requests") or std.mem.eql(u8, title, "拉取请求")) {
            m.page_mode = true;
            return true;
        }
        const pull = std.mem.startsWith(u8, title, "PR #");
        if (!pull and !std.mem.startsWith(u8, title, "Issue #")) return false;
        var fields = std.mem.splitSequence(u8, title[if (pull) @as(usize, 4) else 7..], " · ");
        const number = std.fmt.parseInt(u64, fields.first(), 10) catch return false;
        const name = fields.next() orelse return false;
        if (fields.next() != null or number == 0 or number > max_number or name.len == 0 or !validRepo(name)) return false;
        @memcpy(m.repo_buf[0..name.len], name);
        m.repo_len = name.len;
        m.editor_number = number;
        m.kind = if (pull) .pulls else .issues;
        return true;
    }
    /// activate opens a row of the list on the page.
    pub fn activate(m: *Model, index: usize) void {
        const page = m.pageOf() orelse return;
        if (index >= page.items.len) return;
        const it = page.items[index];
        const pull = m.kind == .pulls or it.pull;
        m.openEditor(.{ .onPage = true, .repo = m.itemRepo(it), .kind = if (pull) @as(Str, "pulls") else "issues", .number = it.number, .item = Seed.of(it) });
        if (m.editor_failed) return;
        m.opened = .init(m.itemRepo(it), it.title, pull, it.number);
    }
    fn openEditor(m: *Model, args: anytype) void {
        m.editor_failed = true;
        const status = m.send("github.openEditor", args) orelse return;
        if (status != c.LITHE_NATIVE_OK) return;
        m.editor_request = m.seq;
        m.editor_failed = false;
    }
    /// openTab shows the pull request of the page in a tab of its own.
    pub fn openTab(m: *Model) void {
        m.openEditor(.{ .repo = m.repo(), .kind = @tagName(m.kind), .number = m.editor_number });
    }
    // The sidebar names a pull request while the page may already be open.
    fn loadTarget(m: *Model) void {
        if (m.page_request != null) {
            m.page_stale = true;
            return;
        }
        m.page_stale = false;
        if (m.send("github.page", struct {}{})) |status| if (status == c.LITHE_NATIVE_OK) {
            m.page_request = m.seq;
        };
    }
    fn receiveTarget(m: *Model, status: u32, result: [*c]const u8, len: u32) void {
        m.page_request = null;
        defer if (m.page_stale) m.loadTarget();
        if (status != c.LITHE_NATIVE_OK or result == null or len == 0 or len > 16 * 1024) return;
        const parsed = std.json.parseFromSlice(struct { repo: Str = "", kind: Str = "", number: u64, item: std.json.Value = .null }, alloc, result[0..len], .{}) catch return;
        defer parsed.deinit();
        const v = parsed.value;
        if (Target.init(v.repo, "", std.mem.eql(u8, v.kind, "pulls"), v.number)) |target| {
            m.target = target;
            if (m.target_seed) |old| old.deinit();
            m.target_seed = null;
            // The page can do without, so what cannot be read is not shown.
            const seed = std.json.parseFromValue(Seed, alloc, v.item, .{ .allocate = .alloc_always }) catch return;
            if (seed.value.valid()) m.target_seed = seed else seed.deinit();
        }
    }
    /// open loads the pull request or issue of this view. What was loaded stays until then.
    /// `cached` also accepts what the backend kept, and reads the files ahead of their tab.
    pub fn open(m: *Model, cached: bool) void {
        if (m.editor_number == 0) return;
        m.invalidate();
        m.comment_target = null;
        // What is checked out next is what the answer shows.
        if (m.notice == .previewing) m.cancelAct();
        m.preview = null;
        m.request("github.detail", .{ .repo = m.repo(), .kind = @tagName(m.kind), .number = m.editor_number, .pr = 0, .cached = cached });
        if (cached and m.kind == .pulls) m.pr.ahead(m);
    }
    /// refresh also reloads what the tabs of a pull request show.
    pub fn refresh(m: *Model) void {
        m.open(false);
        m.pr.refresh(m);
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
        return m.kind == .pulls and it.number != 0 and m.repo().len != 0 and validHex(d.value.headSha, 40);
    }
    pub fn canMerge(m: *const Model) bool {
        if (!m.reviewedPull()) return false;
        const d = m.detail.?.value;
        return std.mem.eql(u8, d.state, "open") and std.mem.eql(u8, d.mergeable, "mergeable");
    }
    pub fn canCheckout(m: *const Model) bool {
        if (!m.reviewedPull() or blank(m.item().?.headRef)) return false;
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
        m.beginAct(m.send("github.act", .{ .repo = m.repo(), .action = "checkoutPreview", .number = it.number, .headRef = it.headRef, .headSha = m.detail.?.value.headSha }), .previewing);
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
        const target = if (action == .create or action == .publish) m.resolved() else m.repo();
        if (action != .create and action != .publish and number == 0) return;
        if (m.account_error or m.sync_failed or m.account_pending != null or m.login_len == 0) return;
        if (action == .create) return m.createPull(target, form);
        if (action == .publish and (m.publication == null or !std.mem.eql(u8, form.head(), m.branchName()))) return;
        if (action == .merge and !m.canMerge()) return;
        if (action == .checkout and (m.preview == null or !m.canCheckout())) return;
        defer m.preview = null;
        m.review_sending = false;
        m.action = action;
        m.message_len = 0;
        m.notice_number = number;
        const status = switch (action) {
            .comment => m.send("github.act", .{ .repo = target, .action = "comment", .number = number, .body = body }),
            .approve, .request_changes => m.send("github.act", .{ .repo = target, .action = "review", .number = number, .event = if (action == .approve) "APPROVE" else "REQUEST_CHANGES", .body = body }),
            .merge => m.send("github.act", .{ .repo = target, .action = "merge", .number = number, .method = @tagName(method), .headSha = m.detail.?.value.headSha }),
            .checkout => m.send("github.act", .{ .repo = target, .action = "checkout", .number = number, .headRef = m.item().?.headRef, .headSha = m.detail.?.value.headSha, .previewToken = m.preview.?.token[0..] }),
            .create => unreachable,
            .publish => m.send("github.act", .{ .repo = target, .action = "publish", .head = form.head(), .previewToken = m.publication.?.proof[0..] }),
            .ready, .draft => m.send("github.act", .{ .repo = target, .action = @tagName(action), .number = number, .nodeId = if (m.detail) |d| d.value.id else "" }),
            .close, .reopen => m.send("github.act", .{ .repo = target, .action = @tagName(action), .number = number }),
        };
        m.publication = null;
        m.beginAct(status, .working);
    }
    // The repository an item of the shown list belongs to.
    fn createPull(m: *Model, target: Str, form: *const Form) void {
        m.action = .create;
        m.message_len = 0;
        m.notice_number = 0;
        m.publication = null;
        var bufs: [3][max_chosen]Str = undefined;
        var lists: [3][]const Str = @splat(&.{});
        var milestone: u64 = 0;
        if (m.choices()) |o| if (o.assign) {
            for (&bufs, &lists, [_]*const Chosen{ &form.reviewers, &form.assignees, &form.labels }, [_][]const Str{ o.users, o.users, o.labels }) |*buf, *out, chosen, all| {
                var n: usize = 0;
                for (all, 0..) |name, i| if (n < buf.len and chosen.isSet(i)) {
                    buf[n] = name;
                    n += 1;
                };
                out.* = buf[0..n];
            }
            if (form.milestone) |i| if (i < o.milestones.len) {
                milestone = o.milestones[i].number;
            };
        };
        m.beginAct(m.send("github.act", .{ .repo = target, .action = "create", .title = form.title(), .head = form.head(), .base = form.base(), .body = form.body(), .draft = form.draft, .reviewers = lists[0], .assignees = lists[1], .labels = lists[2], .milestone = milestone }), .working);
    }
    pub fn itemRepo(m: *const Model, it: Item) Str {
        return if (it.repo.len != 0) it.repo else m.resolved();
    }
    pub fn reviewable(m: *const Model, it: Item) bool {
        const list = m.kind == .pulls or (m.kind == .inbox and it.pull);
        return list and (std.mem.eql(u8, it.state, "open") or std.mem.eql(u8, it.state, "draft")) and m.itemRepo(it).len != 0;
    }
    /// reviewOf is the latest AI review of a pull request.
    pub fn reviewOf(m: *const Model, name: Str, number: u64) ?ReviewRecord {
        const parsed = m.reviews orelse return null;
        for (parsed.value.records) |r| {
            if (r.number == number and std.ascii.eqlIgnoreCase(r.repo, name)) return r;
        }
        return null;
    }
    pub fn loadReviews(m: *Model) void {
        if (m.reviews_pending != null) {
            m.reviews_stale = true;
            return;
        }
        m.reviews_stale = false;
        m.reviews_pending = m.sendReviews(.{ .action = "list" });
    }
    fn sendReviews(m: *Model, args: anytype) ?u64 {
        if (m.stopped) return null;
        if ((m.send("github.review", args) orelse c.LITHE_NATIVE_FAILED) == c.LITHE_NATIVE_OK) return m.seq;
        m.review_note = .failed;
        return null;
    }
    fn callReview(m: *Model, call: ReviewCall, args: anytype) void {
        if (m.review_pending != null) return;
        m.review_note = .none;
        m.review_call = call;
        m.review_pending = m.sendReviews(args);
    }
    pub fn loadAgents(m: *Model) void {
        if (m.agents != null or m.agents_pending != null) return;
        m.review_note = .none;
        m.agents_pending = m.sendReviews(.{ .action = "agents" });
    }
    pub fn startReview(m: *Model, title: Str) void {
        const it = m.item() orelse return;
        m.callReview(.start, .{ .action = "start", .items = &[_]ReviewItem{.{ .repo = m.repo(), .number = it.number, .title = clip(title, 256) }} });
    }
    pub fn startPicked(m: *Model) void {
        var items: [max_picks]ReviewItem = undefined;
        for (m.picks[0..m.pick_count], 0..) |*p, i| items[i] = .{ .repo = p.repo_buf[0..p.repo_len], .number = p.number, .title = p.title_buf[0..p.title_len] };
        if (m.pick_count != 0) m.callReview(.start, .{ .action = "start", .items = items[0..m.pick_count] });
    }
    pub fn saveReviewSettings(m: *Model, settings: ReviewSettings) void {
        m.callReview(.save, .{ .action = "save", .prompt = settings.prompt, .format = settings.format, .agent = settings.agent, .ask = settings.ask, .auto = settings.auto });
    }
    pub fn removeReview(m: *Model, r: ReviewRecord) void {
        m.callReview(.remove, .{ .action = "remove", .repo = r.repo, .number = r.number });
    }
    pub fn stopReview(m: *Model, r: ReviewRecord) void {
        m.callReview(.cancel, .{ .action = "cancel", .id = r.id });
    }
    pub fn openReview(m: *Model, r: ReviewRecord) void {
        m.callReview(.open, .{ .action = "open", .id = r.id });
    }
    /// converse opens a conversation about the pull request with an agent.
    pub fn converse(m: *Model, call: ReviewCall) void {
        const it = m.item() orelse return;
        m.callReview(call, .{ .action = @tagName(call), .repo = m.repo(), .number = it.number });
    }
    pub fn cancelReviewCall(m: *Model) void {
        const id = m.review_pending orelse return;
        m.review_pending = null;
        if (m.cancel) |cancel| _ = cancel(m.owner, id);
    }
    /// reviewText is what a finished review says, once it is here. Sending can change it.
    pub fn reviewText(m: *Model, r: ReviewRecord) ?Str {
        if (m.review_text) |t| {
            if (std.mem.eql(u8, t.value.id, r.id) and m.review_text_state == r.state) return t.value.body;
        }
        if (m.review_text_pending == null and !m.review_text_failed) {
            m.review_text_state = r.state;
            m.review_text_pending = m.sendReviews(.{ .action = "get", .id = r.id });
            m.review_text_failed = m.review_text_pending == null;
        }
        return null;
    }
    pub fn sendReview(m: *Model, r: ReviewRecord, action: Action, body: Str) void {
        if (m.acting != null or m.account_error or m.sync_failed or m.account_pending != null or m.login_len == 0) return;
        m.action = action;
        m.message_len = 0;
        m.notice_number = r.number;
        m.review_sending = true;
        m.beginAct(m.send("github.act", .{ .repo = r.repo, .action = "review", .number = r.number, .event = @as(Str, switch (action) {
            .approve => "APPROVE",
            .request_changes => "REQUEST_CHANGES",
            else => "COMMENT",
        }), .body = body, .headSha = r.headSha, .reviewId = r.id }), .working);
    }
    pub fn picked(m: *const Model, it: Item) bool {
        for (m.picks[0..m.pick_count]) |*p| if (p.is(m.itemRepo(it), it.number)) return true;
        return false;
    }
    pub fn togglePick(m: *Model, it: Item) void {
        const name = m.itemRepo(it);
        for (m.picks[0..m.pick_count], 0..) |*p, i| {
            if (!p.is(name, it.number)) continue;
            m.pick_count -= 1;
            m.picks[i] = m.picks[m.pick_count];
            return;
        }
        if (m.pick_count == max_picks or name.len > max_repo) return;
        const title = clip(it.title, 256);
        const p = &m.picks[m.pick_count];
        p.* = .{ .repo_len = name.len, .number = it.number, .title_len = title.len };
        @memcpy(p.repo_buf[0..name.len], name);
        @memcpy(p.title_buf[0..title.len], title);
        m.pick_count += 1;
    }
    pub fn endPicking(m: *Model) void {
        m.picking = false;
        m.pick_count = 0;
    }
    fn clearReviews(m: *Model) void {
        for ([_]*?u64{ &m.reviews_pending, &m.review_pending, &m.review_text_pending, &m.agents_pending }) |slot| {
            if (slot.*) |id| if (m.cancel) |cancel| {
                _ = cancel(m.owner, id);
            };
            slot.* = null;
        }
        if (m.reviews) |old| old.deinit();
        m.reviews = null;
        if (m.review_text) |old| old.deinit();
        m.review_text = null;
        if (m.agents) |old| old.deinit();
        m.agents = null;
        m.reviews_stale = false;
        m.review_text_failed = false;
        m.review_note = .none;
        m.endPicking();
    }
    // reviewReply is a successful answer about AI reviews. Otherwise it notes what went wrong.
    fn reviewReply(m: *Model, status: u32, result: [*c]const u8, len: u32) ?Str {
        m.review_note_len = 0;
        if (status == c.LITHE_NATIVE_OK and result != null and len != 0 and len <= max_reply) {
            if (std.json.parseFromSlice(struct { ok: bool = true, message: Str = "" }, alloc, result[0..len], .{ .ignore_unknown_fields = true })) |parsed| {
                defer parsed.deinit();
                if (parsed.value.ok) return result[0..len];
                const text = clip(parsed.value.message, max_message);
                @memcpy(m.review_note_buf[0..text.len], text);
                m.review_note_len = text.len;
            } else |_| {}
        }
        m.review_note = if (m.review_note_len == 0) .failed else .text;
        return null;
    }
    fn setReviews(m: *Model, bytes: Str) void {
        const parsed = std.json.parseFromSlice(Reviews, alloc, bytes, .{ .allocate = .alloc_always, .ignore_unknown_fields = true }) catch {
            m.review_note = .failed;
            return;
        };
        const v = parsed.value;
        var ok = v.settings.prompt.len <= max_prompt and v.settings.format.len <= max_format and v.defaults.prompt.len <= max_prompt and v.defaults.format.len <= max_format;
        for (v.records) |r| ok = ok and r.id.len != 0 and r.id.len <= 64 and r.repo.len != 0 and validRepo(r.repo) and r.headSha.len <= 40;
        if (!ok) {
            parsed.deinit();
            m.review_note = .failed;
            return;
        }
        if (m.reviews) |old| old.deinit();
        m.reviews = parsed;
        m.review_text_failed = false;
    }
    fn receiveReview(m: *Model, id: u64, status: u32, result: [*c]const u8, len: u32) bool {
        if (m.reviews_pending == id) {
            m.reviews_pending = null;
            if (m.reviewReply(status, result, len)) |bytes| m.setReviews(bytes);
            if (m.reviews_stale) m.loadReviews();
        } else if (m.review_pending == id) {
            m.review_pending = null;
            const bytes = m.reviewReply(status, result, len) orelse return true;
            switch (m.review_call) {
                .open, .explain, .ask, .fix => return true,
                .start => m.endPicking(),
                .save => m.review_saved = true,
                .remove, .cancel => {},
            }
            m.setReviews(bytes);
        } else if (m.agents_pending == id) {
            m.agents_pending = null;
            const bytes = m.reviewReply(status, result, len) orelse return true;
            m.agents = std.json.parseFromSlice(Agents, alloc, bytes, .{ .allocate = .alloc_always, .ignore_unknown_fields = true }) catch null;
            if (m.agents == null) m.review_note = .failed;
        } else if (m.review_text_pending == id) {
            m.review_text_pending = null;
            m.review_text_failed = true;
            const bytes = m.reviewReply(status, result, len) orelse return true;
            const parsed = std.json.parseFromSlice(ReviewText, alloc, bytes, .{ .allocate = .alloc_always, .ignore_unknown_fields = true }) catch {
                m.review_note = .failed;
                return true;
            };
            if (parsed.value.body.len > max_body) {
                parsed.deinit();
                m.review_note = .failed;
                return true;
            }
            if (m.review_text) |old| old.deinit();
            m.review_text = parsed;
            m.review_text_failed = false;
        } else return false;
        return true;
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
    /// avatar is the picture of an account, once it is here. Asking for it loads it.
    pub fn avatar(m: *Model, name: Str) ?*Avatar {
        if (name.len == 0 or name.len > 39) return null;
        for (name) |ch| if (!std.ascii.isAlphanumeric(ch) and ch != '-') return null;
        for (m.avatars[0..m.avatar_count]) |*a| {
            if (std.ascii.eqlIgnoreCase(a.login_buf[0..a.login_len], name)) return a;
        }
        if (m.avatar_count == max_avatars) return null;
        const a = &m.avatars[m.avatar_count];
        m.avatar_count += 1;
        a.* = .{ .login_len = name.len };
        @memcpy(a.login_buf[0..name.len], name);
        m.loadAvatars();
        return a;
    }
    fn loadAvatars(m: *Model) void {
        for (m.avatars[0..m.avatar_count]) |*a| {
            if (m.avatar_requests == max_avatar_requests) return;
            if (a.state != .wanted) continue;
            const status = m.send("github.avatar", .{ .login = a.login_buf[0..a.login_len] }) orelse return;
            a.state = if (status == c.LITHE_NATIVE_OK) .loading else .failed;
            if (a.state == .failed) continue;
            a.request = m.seq;
            m.avatar_requests += 1;
        }
    }
    fn receiveAvatar(m: *Model, id: u64, bytes: ?Str) bool {
        for (m.avatars[0..m.avatar_count]) |*a| {
            if (a.state != .loading or a.request != id) continue;
            m.avatar_requests -= 1;
            a.state = .failed;
            if (std.json.parseFromSlice(struct { ok: bool, data: Str = "" }, alloc, bytes orelse "", .{ .ignore_unknown_fields = true })) |parsed| {
                defer parsed.deinit();
                const decoder = std.base64.standard.Decoder;
                const size = decoder.calcSizeForSlice(parsed.value.data) catch 0;
                if (size != 0) if (alloc.alloc(u8, size)) |image| {
                    a.bytes = image;
                    if (decoder.decode(image, parsed.value.data)) {
                        a.state = .ready;
                    } else |_| {}
                } else |_| {};
            } else |_| {}
            m.loadAvatars();
            return true;
        }
        return false;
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
        if (m.kind_filter != .pr) count += 1;
        return count;
    }
    pub fn resetFilters(m: *Model) void {
        m.filter_len = 0;
        m.filter_too_long = false;
        m.kind_filter = .pr;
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
        if (m.inboxStyle()) {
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
        m.own_count = 0;
        m.all_count = 0;
        m.issue_count = 0;
        m.pr_count = 0;
        m.list_key = if (m.list_key == std.math.maxInt(u32)) 100 else m.list_key + 1;
        const page = m.pageOf() orelse return;
        if (m.filter_too_long) return;
        for (page.items, 0..) |it, i| {
            if (!matchesInbox(m, it, page.viewer)) continue;
            m.all_count += 1;
            if (it.pull) m.pr_count += 1 else m.issue_count += 1;
            if (m.kind == .inbox) {
                if (m.kind_filter == .pr and !it.pull) continue;
                if (m.kind_filter == .issues and it.pull) continue;
            }
            if (m.count >= m.matches.len) break;
            m.matches[m.count] = i;
            m.count += 1;
        }
        // The answer already has the most recently updated first.
        if (m.sort != .updated) std.mem.sort(usize, m.matches[0..m.count], Order{ .items = page.items, .by = m.sort }, Order.before);
        m.groupOwn(page);
    }
    const Order = struct {
        items: []const Item,
        by: Sort,
        fn before(o: Order, x: usize, y: usize) bool {
            const a = &o.items[x];
            const b = &o.items[y];
            return switch (o.by) {
                .updated => false,
                .newest => a.number > b.number,
                .oldest => a.number < b.number,
                .largest => a.additions + a.deletions > b.additions + b.deletions,
            };
        }
    };
    // What the viewer opened comes first. Both groups keep their order.
    fn groupOwn(m: *Model, page: *const Page) void {
        const me = if (page.viewer.len != 0) page.viewer else m.login();
        if (me.len == 0) return;
        var rest: [max_rows]usize = undefined;
        var others: usize = 0;
        for (m.matches[0..m.count]) |i| {
            if (std.ascii.eqlIgnoreCase(page.items[i].author, me)) {
                m.matches[m.own_count] = i;
                m.own_count += 1;
            } else {
                rest[others] = i;
                others += 1;
            }
        }
        @memcpy(m.matches[m.own_count..m.count], rest[0..others]);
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
        m.endPicking();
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
            .comment, .approve, .request_changes => {
                m.sent = !m.review_sending;
                m.refresh();
            },
            .merge, .ready, .draft, .close, .reopen => {
                m.toast = m.action;
                m.refresh();
            },
            .create => {
                m.created = true;
                // It exists, but GitHub may have refused a reviewer or a label.
                if (out.message.len != 0) m.notify("warning", clip(out.message, max_message)) else m.toast = .create;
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
        if (m.branches) |old| old.deinit();
        m.branches = parsed;
        const info = parsed.value;
        if (info.branch.len == 0 or info.branch.len > m.branch_buf.len) return;
        @memcpy(m.branch_buf[0..info.branch.len], info.branch);
        m.branch_len = info.branch.len;
        m.branch_published = info.published;
        const base_len = @min(info.base.len, m.branch_base_buf.len);
        @memcpy(m.branch_base_buf[0..base_len], info.base[0..base_len]);
        m.branch_base_len = base_len;
        m.branch_prefill = true;
        m.suggest = true;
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
        if (m.receiveAvatar(id, if (status == c.LITHE_NATIVE_OK and result != null and len != 0 and len <= max_reply) result[0..len] else null)) return;
        const current = m.pending == id or m.acting == id or m.compare_pending == id or m.options_pending == id or m.commits_pending == id or m.pr.expects(id) or std.mem.indexOfScalar(u64, &m.inbox_ids, id) != null;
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
        if (m.pr.receive(m, id, if (status == c.LITHE_NATIVE_OK and result != null and len != 0 and len <= max_reply) result[0..len] else null)) return;
        if (m.editor_request == id) {
            m.editor_request = null;
            m.editor_failed = status != c.LITHE_NATIVE_OK;
            return;
        }
        if (m.page_request == id) return m.receiveTarget(status, result, len);
        if (m.receiveReview(id, status, result, len)) return;
        if (m.account_pending == id) return m.receiveAccount(status, result, len);
        if (m.acting == id) return m.receiveAct(status, result, len);
        if (m.repos_pending == id) return m.receiveRepos(status, result, len);
        if (m.branch_pending == id) return m.receiveBranch(status, result, len);
        if (m.options_pending == id or m.commits_pending == id) {
            const bytes: ?Str = if (status == c.LITHE_NATIVE_OK and result != null and len != 0 and len <= max_reply) result[0..len] else null;
            return if (m.options_pending == id) m.receiveOptions(bytes) else m.receiveCommits(bytes);
        }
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
        if (m.editor_number != 0) {
            const detail = std.json.parseFromSlice(Detail, alloc, result[0..len], options) catch return;
            const d = detail.value;
            var ok = short(d) and d.headRef.len <= 255 and d.branch.len <= 600 and d.labels.len <= 50 and d.comments.len <= max_comments;
            ok = ok and d.reviewers.len <= 100 and d.assignees.len <= 100 and d.milestone.len <= 512 and d.commits.len <= max_commits;
            if (d.linkedIssues) |issues| ok = ok and issues.len <= 10;
            for (d.labels) |label| ok = ok and label.len <= 100;
            for (d.comments) |comment| ok = ok and comment.author.len <= 256 and comment.created.len <= 64;
            for (d.commits) |commit| {
                ok = ok and commit.oid.len <= 64 and commit.sha.len <= 64 and commit.message.len <= 4096 and commit.parents.len <= 8;
                for (commit.parents) |parent| ok = ok and parent.len <= 64;
            }
            if (!ok) {
                detail.deinit();
                return;
            }
            const moved = m.detail != null and !std.mem.eql(u8, m.head(), d.headSha);
            m.clearDetail();
            m.detail = detail;
            m.phase = .ready;
            if (m.kind == .pulls) m.pr.arrived(m, moved);
            if (d.stale) m.open(false);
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

/// MenuRow is one row of a menu that can be searched, and its place in what it lists.
pub const MenuRow = struct { name: Str, index: usize = 0, typed: bool = false };
// Model is the first field of the enclosing instance; use a shared wrapper
// rather than assuming Zig's automatic field layout matches a C structure.
pub const Instance = struct {
    model: Model,
    // What the controls of the last frame draw. Children use that of the page.
    frame: std.heap.ArenaAllocator = .init(alloc),
    page: ?*Instance = null,
    peer: ?*Instance = null,
    events: std.atomic.Value(u8) = .init(0),
    compare_open: bool = false,
    call: c.VivaCall,
    generation: u64,
    // The cell of the fixed-pitch face and the width of the surface, as last painted.
    cell: f32 = 0.6,
    widths: std.AutoHashMapUnmanaged(u64, f32) = .empty,
    unmeasured: std.ArrayList(struct { key: u64, text: Str, font: f32, weight: f32, mono: bool }) = .empty,
    width: f32 = 0,
    // The library runs in a process of its own. Viva cannot measure text, lay
    // out by callback or paint fixed-pitch text there.
    apart: bool = false,
    zh: bool = false,
    clear_filter: bool = false,
    focus_search: bool = false,
    // The header gives up its second half while the content is scrolled.
    compact: bool = false,
    // Where the content was scrolled to, whether a frame was drawn only to learn
    // it, and how many were since the page last stood still.
    offset: f32 = 0,
    looked: bool = false,
    looks: u8 = 0,
    drawn_ms: i64 = 0,
    // The first row the list showed in this frame, and whether to show the top again.
    top_row: u32 = 0,
    scroll_top: bool = false,
    // What was pressed inside a list. It may change the rows, so it waits for the end of the list.
    press_row: ?u32 = null,
    press_viewed: ?u32 = null,
    pick_commit: ?u32 = null,
    show_sha: [40]u8 = undefined,
    show_sha_len: usize = 0,
    about_closed: bool = false,
    write_open: bool = false,
    checkout_open: bool = false,
    commit_open: bool = false,
    close_open: bool = false,
    reset_search: bool = false,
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
    // The surface of a control under the pointer.
    hover: c.VivaColor = .{ .r = 245, .g = 245, .b = 245, .a = 255, .token = c.VIVA_COLOR_LITERAL },
    color_valid: bool = false,
    color_value: [7]u8 = undefined,
    next_checks: i64 = 0,
    checks_due: bool = false,
    create_reset: bool = false,
    // Fields that take what the form says in the next frame.
    fill_title: bool = false,
    fill_body: bool = false,
    draft_reset: bool = false,
    // The open menu of the new pull request, and what was typed to search it.
    create_menu: enum { none, head, base, title, template, reviewers, assignees, labels, milestone } = .none,
    menu_reset: bool = false,
    menu_query: [128]u8 = undefined,
    menu_query_len: usize = 0,
    menu_rows: []const MenuRow = &.{},
    code_copied: bool = false,
    repo_open: bool = false,
    sort_open: bool = false,
    preset_open: bool = false,
    // AI review settings dialog, and the review that is being edited.
    review_settings_open: bool = false,
    review_settings_reset: bool = false,
    review_defaults: bool = false,
    review_agent: usize = 0,
    // Whether review_agent counts the agents, or was set before they were known.
    review_agents: bool = false,
    review_ask: bool = false,
    review_auto: bool = false,
    review_limit: bool = false,
    prompt_buf: [max_prompt]u8 = undefined,
    prompt_len: usize = 0,
    format_buf: [max_format]u8 = undefined,
    format_len: usize = 0,
    review_shown: bool = false,
    review_restore: bool = false,
    review_edit_buf: [64]u8 = undefined,
    review_edit_len: usize = 0,
    review_body: [max_body]u8 = undefined,
    review_body_len: usize = 0,
    add_reset: bool = false,
    add_error: bool = false,
    form: Form = .{},
    // The page keeps one child for each pull request it showed, so that changing
    // between them loses no draft and interrupts no request. Children share the
    // owner of the page; the upper bits of a request ID name the child.
    children: ?*Instance = null,
    next: ?*Instance = null,
    shown: ?*Instance = null,
    // Detached, but the previous frame may still name them.
    retired: ?*Instance = null,
    tag: u64 = 0,
    used: u64 = 0,
    about: ?Target = null,
    menu_open: bool = false,
    /// root is the surface this view is drawn on.
    pub fn root(s: *Instance) *Instance {
        return s.page orelse s;
    }
    pub fn from(raw: ?*anyopaque) *Instance {
        return @ptrCast(@alignCast(raw.?));
    }
};
// The native loader caches one image per digest. Never borrow a peer's model
// from another UI thread. Snapshot only the immutable redraw handles under lock.
const identity_event = 1;
const prefs_event = 2;
const data_event = 4;
const reviews_event = 8;
const page_event = 16;
var peers: ?*Instance = null;
var lock: std.atomic.Mutex = .unlocked;
fn acquire() void {
    while (!lock.tryLock()) std.atomic.spinLoopHint();
}
const child_shift = 40;
const max_children = 8;
// Work that closing a child would lose.
fn busy(s: *const Instance) bool {
    const m = &s.model;
    return m.acting != null or m.review_pending != null or s.review_edit_len != 0 or !blank(s.form.body());
}
fn retire(page: *Instance, child: *Instance) void {
    var link = &page.children;
    while (link.*) |other| : (link = &other.next) {
        if (other != child) continue;
        link.* = child.next;
        break;
    }
    if (page.shown == child) page.shown = null;
    detach(child);
    // Cancels what is under way: unlike the page, the child ends before the bridge.
    child.model.resetIdentity();
    child.model.stop();
    child.next = page.retired;
    page.retired = child;
}
/// release frees the children the previous frame was the last to name.
pub fn release(page: *Instance) void {
    while (page.retired) |child| {
        page.retired = child.next;
        alloc.destroy(child);
    }
}
pub fn retireAll(page: *Instance) void {
    while (page.children) |child| retire(page, child);
}
/// stopAll ends the children with the page. The bridge is gone by then.
pub fn stopAll(page: *Instance) void {
    while (page.children) |child| {
        page.children = child.next;
        detach(child);
        child.model.stop();
        child.next = page.retired;
        page.retired = child;
    }
    page.shown = null;
}
/// show makes a pull request the one on the page.
pub fn show(page: *Instance, target: *const Target) void {
    page.used += 1;
    var count: usize = 0;
    var oldest: ?*Instance = null;
    var cursor = page.children;
    while (cursor) |child| : (cursor = child.next) {
        const about = &child.about.?;
        if (about.number == target.number and about.pull == target.pull and std.ascii.eqlIgnoreCase(about.repo(), target.repo())) {
            child.used = page.used;
            if (page.shown != child) remount(child);
            page.shown = child;
            return;
        }
        count += 1;
        if (!busy(child) and child != page.shown and (oldest == null or child.used < oldest.?.used)) oldest = child;
    }
    if (count >= max_children) if (oldest) |child| retire(page, child);
    const child = alloc.create(Instance) catch return;
    page.tag += 1;
    child.* = .{ .page = page, .apart = page.apart, .cell = page.cell, .width = page.width, .call = page.call, .generation = page.generation, .zh = page.zh, .dark = page.dark, .about = target.*, .used = page.used, .tag = page.tag, .model = .{
        .owner = page.model.owner,
        .invoke = page.model.invoke,
        .cancel = page.model.cancel,
        .seq = page.tag << child_shift,
        .embedded = true,
        .editor_number = target.number,
        .kind = if (target.pull) .pulls else .issues,
        .account_known = true,
        .login_buf = page.model.login_buf,
        .login_len = page.model.login_len,
    } };
    const m = &child.model;
    m.repo_len = target.repo_len;
    @memcpy(m.repo_buf[0..m.repo_len], target.repo());
    child.next = page.children;
    page.children = child;
    page.shown = child;
    attach(child);
    m.seed = page.model.target_seed;
    page.model.target_seed = null;
    if (target.pull) m.loadReviews();
    m.open(true);
}
/// remount makes the fields of a child take back what was typed before it was hidden.
pub fn remount(child: *Instance) void {
    child.restore_draft = true;
    child.review_restore = true;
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
    const flags: u8 = if (std.mem.eql(u8, topic, "account")) identity_event else if (std.mem.eql(u8, topic, "preferences")) prefs_event else if (std.mem.eql(u8, topic, "reviews")) reviews_event else if (std.mem.eql(u8, topic, "page")) page_event else return;
    _ = s.events.fetchOr(flags, .release);
    // The host knows only the page. An account change replaces its children,
    // and they have no repository list of their own.
    if (flags != reviews_event) return;
    var child = s.children;
    while (child) |other| : (child = other.next) _ = other.events.fetchOr(flags, .release);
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
    if (flags & page_event != 0 and m.page_mode) m.loadTarget();
    if (flags & prefs_event != 0 and !m.embedded and !m.page_mode) {
        // Never retarget an open PR draft or replace the previous value used by
        // an in-progress color edit. Apply the invalidation after the dialog.
        if (m.repos_pending != null or s.create_open or s.color_open or m.acting != null or m.account_pending != null) {
            _ = s.events.fetchOr(prefs_event, .release);
        } else m.loadRepos();
    }
    if (flags & reviews_event != 0 and (m.editor_number == 0 or m.kind == .pulls)) m.loadReviews();
    if (flags & data_event != 0) {
        if (m.acting != null or s.create_open or m.merge_open or m.preview != null or m.account_pending != null or m.repos_pending != null) {
            _ = s.events.fetchOr(data_event, .release);
            return;
        }
        if (m.page_mode) return;
        if (m.editor_number != 0) m.refresh() else if (m.view == .inbox) m.inboxRefresh() else m.loadRepoList(m.page);
    }
}
fn complete(raw: ?*anyopaque, id: u64, status: u32, result: [*c]const u8, len: u32) callconv(.c) void {
    const page = Instance.from(raw orelse return);
    const s = if (id >> child_shift == 0) page else child: {
        var cursor = page.children;
        while (cursor) |other| : (cursor = other.next) if (other.tag == id >> child_shift) break :child other;
        return;
    };
    // Completions may be delivered before the next draw. Retire the old IDs first.
    if (s.events.load(.acquire) & identity_event != 0) sync(s);
    s.model.receive(id, status, result, len);
}
