//! What the reading view holds besides the pull request itself: its changed
//! files with their patches, checks, build artifacts and history. Each loads on
//! its own when it is first looked at and stays visible while it is refreshed.
const std = @import("std");
const model = @import("model.zig");
const c = model.c;
const Str = model.Str;
const Model = model.Model;
const Allocator = std.mem.Allocator;
const alloc = model.alloc;

pub const Tab = enum { summary, activity, code, artifacts, checks };
pub const Note = struct { path: Str, line: i64, author: Str, body: Str, created: Str, reply: bool };
pub const Event = struct { kind: Str, actor: Str, created: Str, body: Str = "", text: Str = "", state: Str = "", sha: Str = "", url: Str = "", notes: []const Note = &.{}, moreNotes: bool = false };
const Patches = struct { patches: []const struct { number: u64, title: Str, body: Str } };
const Timeline = struct { events: []const Event, before: Str = "" };

const max_history = 50;
const max_loading = 4;
// The backend reads the patches of so many files at once.
const batch = 10;
const max_folded = 256;
pub const tab_width = 4;

/// Loaded is one answer of the backend and the request that replaces it.
pub fn Loaded(comptime T: type) type {
    return struct {
        const Self = @This();
        data: ?std.json.Parsed(T) = null,
        pending: ?u64 = null,
        failed: bool = false,
        // Something changed after the request was sent: ask again.
        stale: bool = false,

        fn ask(self: *Self, m: *Model, name: Str, args: anytype) void {
            if (self.pending != null) {
                self.stale = true;
                return;
            }
            self.stale = false;
            self.failed = (m.send(name, args) orelse c.LITHE_NATIVE_FAILED) != c.LITHE_NATIVE_OK;
            if (!self.failed) self.pending = m.seq;
        }
        // What was shown stays when the answer is unusable.
        fn take(self: *Self, bytes: ?Str) bool {
            self.pending = null;
            self.failed = true;
            const parsed = std.json.parseFromSlice(T, alloc, bytes orelse return false, .{ .allocate = .alloc_always }) catch return false;
            if (self.data) |old| old.deinit();
            self.data = parsed;
            self.failed = false;
            return true;
        }
        fn clear(self: *Self, m: *Model) void {
            m.drop(&self.pending);
            if (self.data) |old| old.deinit();
            self.* = .{};
        }
    };
}

pub const LineKind = enum(u8) { hunk, context, added, removed, note };
pub const Line = struct { kind: LineKind, old: u32 = 0, new: u32 = 0, text: Str };
/// Pair is one row of the side by side view: indices of lines, or none.
pub const Pair = struct { left: ?u32 = null, right: ?u32 = null };
pub const Patch = struct {
    open: bool = false,
    state: enum { none, loading, ready, failed, outdated } = .none,
    // Files that were asked for together share the request.
    request: ?u64 = null,
    // Asked for by itself, because the files around it are too large together.
    alone: bool = false,
    // The commit it was asked for with.
    head: [40]u8 = undefined,
    body: Str = "",
    arena: std.heap.ArenaAllocator.State = .{},
    lines: []const Line = &.{},
    pairs: []const Pair = &.{},
    // The widest line in character cells.
    cells: u32 = 0,
    // What the reader ticked, and what GitHub knows.
    viewed: bool = false,
    saved: bool = false,
    saving: ?u64 = null,

    fn forget(p: *Patch) void {
        p.body = "";
        p.arena.promote(alloc).deinit();
        p.arena = .{};
        p.lines = &.{};
        p.pairs = &.{};
        p.cells = 0;
    }
};
pub const RowKind = enum(u8) { folder, file, line, pair, message, end };
/// Row is one row of the code view.
pub const Row = struct { kind: RowKind, depth: u8 = 0, file: u32 = 0, index: u32 = 0 };
const Folder = struct { label: Str, dir: Str };

pub const Reader = struct {
    tab: Tab = .summary,
    files: Loaded(model.Page) = .{},
    checks: Loaded(model.Page) = .{},
    artifacts: Loaded(model.Page) = .{},
    check: Loaded(model.Detail) = .{},
    check_open: ?u64 = null,
    // The newest page first.
    history: [max_history]?std.json.Parsed(Timeline) = @splat(null),
    history_len: usize = 0,
    history_pending: ?u64 = null,
    history_more: bool = false,
    history_failed: bool = false,
    history_stale: bool = false,
    patches: []Patch = &.{},
    // Whether the backend may answer with what it kept. A refresh wants new patches.
    cached: bool = true,
    // The commit whose changes are shown, or every change of the pull request.
    sha: [40]u8 = undefined,
    sha_len: usize = 0,
    // How the changes are shown.
    split: bool = false,
    wrap: bool = true,
    blanks: bool = false,
    tree: bool = false,
    hide_tests: bool = false,
    // How many cells lines that are not wrapped are moved to the left.
    shift: f32 = 0,
    query: [128]u8 = undefined,
    query_len: usize = 0,
    folded: [max_folded]u64 = undefined,
    folded_len: usize = 0,
    rows: std.ArrayList(Row) = .empty,
    folders: std.ArrayList(Folder) = .empty,
    rows_ready: bool = false,
    // Files the filters leave, and how many of all are viewed.
    shown: usize = 0,

    pub fn commit(r: *const Reader) Str {
        return r.sha[0..r.sha_len];
    }
    pub fn fileItems(r: *const Reader) []const model.Item {
        return if (r.files.data) |d| d.value.items else &.{};
    }
    pub fn viewedCount(r: *const Reader) usize {
        var n: usize = 0;
        for (r.patches) |p| n += @intFromBool(p.viewed);
        return n;
    }
    pub fn anyOpen(r: *const Reader) bool {
        for (r.patches) |p| if (p.open) return true;
        return false;
    }

    /// need loads what a tab shows, the first time it is shown.
    pub fn need(r: *Reader, m: *Model) void {
        switch (r.tab) {
            .summary => {},
            .activity => if (r.history_len == 0 and !r.history_failed and r.history_pending == null) r.loadHistory(m, false),
            .code => {
                r.ahead(m);
                r.pump(m);
            },
            .artifacts => if (r.artifacts.data == null and !r.artifacts.failed and r.artifacts.pending == null) r.loadArtifacts(m),
            .checks => if (r.checks.data == null and !r.checks.failed and r.checks.pending == null) r.loadChecks(m),
        }
    }
    /// ahead loads the files unless that was done. Their first patches follow.
    pub fn ahead(r: *Reader, m: *Model) void {
        if (r.files.data == null and !r.files.failed and r.files.pending == null) r.loadFiles(m, true);
    }
    /// arrived goes on with what needs the pull request itself. `moved` tells that it has other commits now.
    pub fn arrived(r: *Reader, m: *Model, moved: bool) void {
        if (moved and r.files.data != null and r.files.pending == null) r.loadFiles(m, false);
        r.pump(m);
    }
    /// refresh asks again for everything that was loaded before.
    pub fn refresh(r: *Reader, m: *Model) void {
        r.cached = false;
        if (r.files.data != null or r.files.failed or r.files.pending != null) r.loadFiles(m, false);
        if (r.checks.data != null or r.checks.failed) r.loadChecks(m);
        if (r.artifacts.data != null or r.artifacts.failed) r.loadArtifacts(m);
        if (r.history_len != 0 or r.history_failed) r.loadHistory(m, false);
        if (r.check_open) |number| r.openCheck(m, number);
    }
    pub fn busy(r: *const Reader) bool {
        return r.files.pending != null or r.checks.pending != null or r.artifacts.pending != null or r.history_pending != null;
    }
    fn loadFiles(r: *Reader, m: *Model, cached: bool) void {
        r.files.ask(m, "github.list", .{ .repo = m.repo(), .kind = "files", .number = m.editor_number, .sha = r.commit(), .cached = cached });
    }
    pub fn loadChecks(r: *Reader, m: *Model) void {
        r.checks.ask(m, "github.list", .{ .repo = m.repo(), .kind = "checks", .number = m.editor_number });
    }
    fn loadArtifacts(r: *Reader, m: *Model) void {
        r.artifacts.ask(m, "github.list", .{ .repo = m.repo(), .kind = "artifacts", .number = m.editor_number });
    }
    /// openCheck shows what one check printed.
    pub fn openCheck(r: *Reader, m: *Model, number: u64) void {
        if (r.check_open != number) r.check.clear(m);
        r.check_open = number;
        r.check.ask(m, "github.detail", .{ .repo = m.repo(), .kind = "checks", .number = number, .pr = m.editor_number });
    }
    pub fn closeCheck(r: *Reader, m: *Model) void {
        r.check.clear(m);
        r.check_open = null;
    }
    pub fn loadHistory(r: *Reader, m: *Model, more: bool) void {
        if (r.history_pending != null) {
            r.history_stale = !more;
            return;
        }
        r.history_stale = false;
        r.history_more = more;
        const before = if (more) r.earlier() else "";
        if (more and (before.len == 0 or r.history_len == max_history)) return;
        r.history_failed = (m.send("github.list", .{ .repo = m.repo(), .kind = "timeline", .number = m.editor_number, .before = before }) orelse c.LITHE_NATIVE_FAILED) != c.LITHE_NATIVE_OK;
        if (!r.history_failed) r.history_pending = m.seq;
    }
    /// earlier is where the events before the oldest loaded one begin, or empty.
    pub fn earlier(r: *const Reader) Str {
        if (r.history_len == 0) return "";
        return r.history[r.history_len - 1].?.value.before;
    }
    /// event counts from the oldest loaded one.
    pub fn event(r: *const Reader, index: usize) ?Event {
        var rest = index;
        var i = r.history_len;
        while (i > 0) {
            i -= 1;
            const events = r.history[i].?.value.events;
            if (rest < events.len) return events[rest];
            rest -= events.len;
        }
        return null;
    }
    pub fn eventCount(r: *const Reader) usize {
        var n: usize = 0;
        for (r.history[0..r.history_len]) |page| n += page.?.value.events.len;
        return n;
    }
    pub fn showCommit(r: *Reader, m: *Model, sha: Str) void {
        if (sha.len > r.sha.len or std.mem.eql(u8, sha, r.commit())) return;
        @memcpy(r.sha[0..sha.len], sha);
        r.sha_len = sha.len;
        r.dropPatches(m);
        r.files.clear(m);
        r.rows_ready = false;
        r.loadFiles(m, true);
    }
    pub fn toggle(r: *Reader, file: usize) void {
        const p = &r.patches[file];
        p.open = !p.open;
        // It failed before anyone looked at it.
        if (p.open and p.state == .failed) p.state = .none;
        r.rows_ready = false;
    }
    pub fn openAll(r: *Reader, open: bool) void {
        const items = r.fileItems();
        for (r.patches, 0..) |*p, i| p.open = open and r.visible(items[i]);
        r.rows_ready = false;
    }
    pub fn setViewed(r: *Reader, file: usize, viewed: bool) void {
        const p = &r.patches[file];
        p.viewed = viewed;
        if (viewed) p.open = false;
        r.rows_ready = false;
    }
    pub fn search(r: *Reader, text: Str) void {
        const query = std.mem.trim(u8, text, " \t\r\n");
        r.query_len = @min(query.len, r.query.len);
        @memcpy(r.query[0..r.query_len], query[0..r.query_len]);
        r.rows_ready = false;
    }
    pub fn fold(r: *Reader, dir: Str) void {
        const key = std.hash.Wyhash.hash(0, dir);
        r.rows_ready = false;
        for (r.folded[0..r.folded_len], 0..) |entry, i| if (entry == key) {
            r.folded_len -= 1;
            r.folded[i] = r.folded[r.folded_len];
            return;
        };
        if (r.folded_len == r.folded.len) return;
        r.folded[r.folded_len] = key;
        r.folded_len += 1;
    }
    pub fn isFolded(r: *const Reader, dir: Str) bool {
        return std.mem.indexOfScalar(u64, r.folded[0..r.folded_len], std.hash.Wyhash.hash(0, dir)) != null;
    }

    // Requests the first patches and the open ones, and sends the ticks, a few at a time.
    fn pump(r: *Reader, m: *Model) void {
        // Patches are of the commit that the pull request names.
        if (m.detail == null) return;
        var loading: usize = 0;
        var last: ?u64 = null;
        for (r.patches) |p| {
            loading += @intFromBool(p.saving != null);
            if (p.request == null or p.request == last) continue;
            last = p.request;
            loading += 1;
        }
        const items = r.fileItems();
        for (r.patches, 0..) |*p, i| {
            if (loading >= max_loading) return;
            if (p.viewed != p.saved and p.saving == null) {
                const d = m.detail orelse return;
                const status = m.send("github.act", .{ .repo = m.repo(), .action = if (p.viewed) "viewed" else "unviewed", .number = m.editor_number, .nodeId = d.value.id, .path = items[i].title }) orelse return;
                if (status != c.LITHE_NATIVE_OK) {
                    p.viewed = p.saved;
                    continue;
                }
                p.saving = m.seq;
                loading += 1;
            }
            // Only the first batch goes ahead of the reader.
            if (p.state != .none or (!p.open and (i >= batch or p.alone))) continue;
            const first = i - i % batch;
            const status = (if (p.alone)
                m.send("github.detail", .{ .repo = m.repo(), .kind = "files", .number = items[i].number, .pr = m.editor_number, .sha = r.commit() })
            else
                m.send("github.list", .{ .repo = m.repo(), .kind = "patches", .number = m.editor_number, .sha = r.commit(), .headSha = m.head(), .page = first / batch + 1, .cached = r.cached })) orelse return;
            const sent = status == c.LITHE_NATIVE_OK;
            const group = if (p.alone) r.patches[i..][0..1] else r.patches[first..@min(first + batch, r.patches.len)];
            const alone = p.alone;
            for (group) |*q| if (q.state == .none and q.alone == alone) {
                q.state = if (sent) .loading else .failed;
                q.request = if (sent) m.seq else null;
                q.head = m.head()[0..40].*;
            };
            loading += @intFromBool(sent);
            r.rows_ready = false;
        }
    }
    pub fn retry(r: *Reader, m: *Model, file: usize) void {
        // What failed together is asked for together.
        const first = file - file % batch;
        for (r.patches[first..@min(first + batch, r.patches.len)]) |*p| if (p.state == .failed) {
            p.state = .none;
        };
        if (r.files.data == null or r.files.pending == null) r.pump(m);
    }
    fn dropPatches(r: *Reader, m: *Model) void {
        var last: ?u64 = null;
        for (r.patches) |*p| {
            if (p.request != last) {
                last = p.request;
                m.drop(&p.request);
            }
            p.request = null;
            p.saving = null;
            p.forget();
        }
        alloc.free(r.patches);
        r.patches = &.{};
    }
    // New files keep what the reader did with the same paths, and their patches
    // while the pull request has no newer commits.
    fn setFiles(r: *Reader, m: *Model, old: ?std.json.Parsed(model.Page)) void {
        defer if (old) |o| o.deinit();
        const items = r.fileItems();
        const next = alloc.alloc(Patch, items.len) catch {
            r.dropPatches(m);
            r.files.clear(m);
            r.files.failed = true;
            return;
        };
        const head = m.head();
        for (items, next) |it, *p| p.* = .{ .viewed = it.viewed, .saved = it.viewed };
        if (old) |before| {
            var places: std.StringHashMapUnmanaged(usize) = .empty;
            defer places.deinit(alloc);
            for (before.value.items, 0..) |it, i| places.put(alloc, it.title, i) catch break;
            for (items, next) |it, *p| {
                const i = places.get(it.title) orelse continue;
                const was = &r.patches[i];
                p.open = was.open;
                // A tick under way is newer than this answer.
                if (was.viewed != was.saved) {
                    p.viewed = was.viewed;
                    p.saved = was.saved;
                    p.saving = was.saving;
                    was.saving = null;
                }
                if ((was.state == .ready or was.state == .loading) and std.mem.eql(u8, &was.head, head) and it.number == before.value.items[i].number) {
                    const open = .{ p.open, p.viewed, p.saved, p.saving };
                    p.* = was.*;
                    p.open, p.viewed, p.saved, p.saving = open;
                    was.* = .{};
                }
            }
        }
        // A request that goes on for one of these files is not cancelled with the others.
        for (r.patches) |*was| if (was.request) |id| {
            for (next) |p| if (p.request == id) {
                was.request = null;
                break;
            };
        };
        r.dropPatches(m);
        r.patches = next;
        r.rows_ready = false;
    }
    fn setPatch(p: *Patch, path: Str, title: Str, body: Str) void {
        // The list and the patch are separate answers: a push may lie between.
        if (!std.mem.eql(u8, title, path)) {
            p.state = .outdated;
            return;
        }
        p.forget();
        p.state = if (fill(p, body)) .ready else |_| .failed;
        if (p.state == .failed) p.forget();
    }
    fn fill(p: *Patch, body: Str) !void {
        var arena = p.arena.promote(alloc);
        defer p.arena = arena.state;
        p.body = try arena.allocator().dupe(u8, body);
        try parse(arena.allocator(), p, p.body);
    }
    // One answer has a file that was asked for alone, or those of a batch.
    fn setPatches(r: *Reader, id: u64, bytes: ?Str) void {
        r.rows_ready = false;
        const items = r.fileItems();
        var single: ?std.json.Parsed(model.Detail) = null;
        defer if (single) |parsed| parsed.deinit();
        var many: ?std.json.Parsed(Patches) = null;
        defer if (many) |parsed| parsed.deinit();
        for (r.patches, 0..) |*p, i| {
            if (p.request != id) continue;
            p.request = null;
            p.state = .failed;
            const answer = bytes orelse continue;
            if (p.alone) {
                if (single == null) single = std.json.parseFromSlice(model.Detail, alloc, answer, .{}) catch continue;
                setPatch(p, items[i].title, single.?.value.title, single.?.value.body);
                continue;
            }
            if (many == null) many = std.json.parseFromSlice(Patches, alloc, answer, .{}) catch continue;
            for (many.?.value.patches) |row| {
                if (row.number != items[i].number) continue;
                setPatch(p, items[i].title, row.title, row.body);
                break;
            } else {
                p.alone = true;
                p.state = .none;
            }
        }
    }

    pub fn receive(r: *Reader, m: *Model, id: u64, bytes: ?Str) bool {
        if (r.files.pending == id) {
            const old = r.files.data;
            r.files.data = null;
            if (r.files.take(bytes) and valid(r.files.data.?.value)) {
                r.setFiles(m, old);
            } else {
                if (r.files.data) |bad| bad.deinit();
                r.files.data = old;
                r.files.failed = true;
            }
            // Either this was asked for again meanwhile, or the backend had kept it.
            if (r.files.stale or (!r.files.failed and r.files.data.?.value.stale)) r.loadFiles(m, false);
            r.pump(m);
        } else if (r.checks.pending == id) {
            _ = r.checks.take(bytes);
            if (r.checks.stale) r.loadChecks(m);
        } else if (r.artifacts.pending == id) {
            _ = r.artifacts.take(bytes);
            if (r.artifacts.stale) r.loadArtifacts(m);
        } else if (r.check.pending == id) {
            _ = r.check.take(bytes);
            if (r.check.stale) if (r.check_open) |number| r.openCheck(m, number);
        } else if (r.history_pending == id) {
            r.history_pending = null;
            r.history_failed = true;
            if (bytes) |b| if (std.json.parseFromSlice(Timeline, alloc, b, .{ .allocate = .alloc_always })) |page| {
                if (!r.history_more) r.dropHistory();
                r.history[r.history_len] = page;
                r.history_len += 1;
                r.history_failed = false;
            } else |_| {};
            if (r.history_stale) r.loadHistory(m, false);
        } else {
            for (r.patches) |*p| {
                if (p.request == id) {
                    r.setPatches(id, bytes);
                } else if (p.saving == id) {
                    p.saving = null;
                    const ok = if (bytes) |b| if (std.json.parseFromSlice(model.Outcome, alloc, b, .{})) |out| ok: {
                        defer out.deinit();
                        break :ok out.value.ok;
                    } else |_| false else false;
                    if (ok) p.saved = !p.saved else {
                        p.viewed = p.saved;
                        m.viewed_failed = true;
                    }
                } else continue;
                r.pump(m);
                return true;
            }
            return false;
        }
        return true;
    }
    /// expects tells whether an answer is still wanted.
    pub fn expects(r: *const Reader, id: u64) bool {
        for ([_]?u64{ r.files.pending, r.checks.pending, r.artifacts.pending, r.check.pending, r.history_pending }) |slot| if (slot == id) return true;
        for (r.patches) |p| if (p.request == id or p.saving == id) return true;
        return false;
    }
    fn dropHistory(r: *Reader) void {
        for (r.history[0..r.history_len]) |*page| {
            page.*.?.deinit();
            page.* = null;
        }
        r.history_len = 0;
    }
    pub fn clear(r: *Reader, m: *Model) void {
        r.dropPatches(m);
        r.files.clear(m);
        r.checks.clear(m);
        r.artifacts.clear(m);
        r.check.clear(m);
        m.drop(&r.history_pending);
        r.dropHistory();
        r.rows.deinit(alloc);
        r.folders.deinit(alloc);
        r.* = .{};
    }

    pub fn running(r: *const Reader) bool {
        const d = r.checks.data orelse return false;
        for (d.value.items) |it| if (model.isRunning(it.state)) return true;
        return false;
    }

    fn visible(r: *const Reader, it: model.Item) bool {
        if (r.hide_tests and isTest(it.title)) return false;
        return r.query_len == 0 or std.ascii.findIgnoreCase(it.title, r.query[0..r.query_len]) != null;
    }
    /// widest is the longest line of the open files, in cells.
    pub fn widest(r: *const Reader) u32 {
        var n: u32 = 0;
        for (r.patches) |p| if (p.open) {
            n = @max(n, p.cells);
        };
        return n;
    }
    /// layout lists the rows of the code view: files, and the lines of open ones.
    pub fn layout(r: *Reader) []const Row {
        if (r.rows_ready) return r.rows.items;
        r.rows.clearRetainingCapacity();
        r.folders.clearRetainingCapacity();
        r.shown = 0;
        r.rows_ready = true;
        if (r.tree) r.addTree() catch {} else for (r.fileItems(), 0..) |it, i| {
            if (r.visible(it)) r.addFile(@intCast(i), 0) catch break;
        }
        return r.rows.items;
    }
    fn addFile(r: *Reader, file: u32, depth: u8) !void {
        const p = &r.patches[file];
        r.shown += 1;
        try r.rows.append(alloc, .{ .kind = .file, .file = file, .depth = depth });
        if (!p.open) return;
        const count = if (p.state != .ready) 0 else if (r.split) p.pairs.len else p.lines.len;
        if (count == 0) try r.rows.append(alloc, .{ .kind = .message, .file = file });
        for (0..count) |i| try r.rows.append(alloc, .{ .kind = if (r.split) .pair else .line, .file = file, .index = @intCast(i) });
        try r.rows.append(alloc, .{ .kind = .end, .file = file });
    }
    fn addTree(r: *Reader) !void {
        var arena = std.heap.ArenaAllocator.init(alloc);
        defer arena.deinit();
        var root = Node{};
        for (r.fileItems(), 0..) |it, i| {
            if (r.visible(it)) try root.insert(arena.allocator(), it.title, @intCast(i));
        }
        root.sort();
        try r.addNode(&root, 0, 0);
    }
    fn addNode(r: *Reader, node: *const Node, depth: u8, above: usize) !void {
        for (node.children.items) |child| {
            if (child.file) |file| {
                try r.addFile(file, depth);
                continue;
            }
            // A chain of folders with nothing else in them reads as one.
            var end = child;
            while (end.children.items.len == 1 and end.children.items[0].file == null) end = end.children.items[0];
            try r.folders.append(alloc, .{ .label = end.dir[if (above == 0) 0 else above + 1..], .dir = end.dir });
            try r.rows.append(alloc, .{ .kind = .folder, .depth = depth, .index = @intCast(r.folders.items.len - 1) });
            if (r.query_len == 0 and r.isFolded(end.dir)) continue;
            try r.addNode(end, depth +| 1, end.dir.len);
        }
    }
};

const Node = struct {
    name: Str = "",
    dir: Str = "",
    file: ?u32 = null,
    children: std.ArrayList(*Node) = .empty,

    fn insert(root: *Node, a: Allocator, path: Str, file: u32) !void {
        var parent = root;
        var start: usize = 0;
        while (std.mem.indexOfScalarPos(u8, path, start, '/')) |slash| {
            const name = path[start..slash];
            parent = for (parent.children.items) |child| {
                if (child.file == null and std.mem.eql(u8, child.name, name)) break child;
            } else try parent.add(a, .{ .name = name, .dir = path[0..slash] });
            start = slash + 1;
        }
        _ = try parent.add(a, .{ .name = path[start..], .file = file });
    }
    fn add(parent: *Node, a: Allocator, value: Node) !*Node {
        const node = try a.create(Node);
        node.* = value;
        try parent.children.append(a, node);
        return node;
    }
    fn before(_: void, x: *Node, y: *Node) bool {
        if ((x.file == null) != (y.file == null)) return x.file == null;
        return std.ascii.lessThanIgnoreCase(x.name, y.name);
    }
    fn sort(node: *Node) void {
        std.mem.sort(*Node, node.children.items, {}, before);
        for (node.children.items) |child| child.sort();
    }
};

fn valid(page: model.Page) bool {
    for (page.items) |it| if (it.title.len == 0 or it.number == 0) return false;
    return true;
}

pub fn isTest(path: Str) bool {
    const name = path[if (std.mem.lastIndexOfScalar(u8, path, '/')) |i| i + 1 else 0..];
    var parts = std.mem.splitScalar(u8, path[0 .. path.len - name.len], '/');
    while (parts.next()) |part| {
        for ([_]Str{ "test", "tests", "__tests__", "testdata", "spec", "specs", "e2e" }) |known| if (std.ascii.eqlIgnoreCase(part, known)) return true;
    }
    if (std.mem.startsWith(u8, name, "test_")) return true;
    for ([_]Str{ "_test.", ".test.", ".spec.", "_spec.", "Test.", "Tests." }) |mark| if (std.mem.indexOf(u8, name, mark) != null) return true;
    return false;
}

/// cellsOf is how many character cells one code point takes in a fixed-pitch face.
pub fn cellsOf(cp: u21) u32 {
    if (cp < 0x300) return 1;
    if (cp <= 0x36f or cp == 0x200b or cp == 0x200d or (cp >= 0xfe00 and cp <= 0xfe0f)) return 0;
    const wide = (cp >= 0x1100 and cp <= 0x115f) or (cp >= 0x2e80 and cp <= 0xa4cf) or (cp >= 0xac00 and cp <= 0xd7a3) or
        (cp >= 0xf900 and cp <= 0xfaff) or (cp >= 0xfe30 and cp <= 0xfe6f) or (cp >= 0xff00 and cp <= 0xff60) or
        (cp >= 0xffe0 and cp <= 0xffe6) or (cp >= 0x1f300 and cp <= 0x1f64f) or (cp >= 0x1f900 and cp <= 0x1f9ff) or (cp >= 0x20000 and cp <= 0x3fffd);
    return if (wide) 2 else 1;
}
pub fn cellCount(text: Str) u32 {
    var n: u32 = 0;
    var it = (std.unicode.Utf8View.init(text) catch return @intCast(text.len)).iterator();
    while (it.nextCodepoint()) |cp| n += cellsOf(cp);
    return n;
}

fn lineNumber(text: Str) ?u32 {
    const end = std.mem.indexOfAny(u8, text, ", ") orelse text.len;
    return std.fmt.parseInt(u32, text[0..end], 10) catch null;
}
// Tabs become spaces: cells are counted to place and to wrap the text.
fn expand(a: Allocator, text: Str) !Str {
    const line = std.mem.trimEnd(u8, text, "\r");
    if (std.mem.indexOfScalar(u8, line, '\t') == null) return line;
    var out: std.ArrayList(u8) = .empty;
    for (line) |ch| {
        if (ch != '\t') try out.append(a, ch) else try out.appendNTimes(a, ' ', tab_width - out.items.len % tab_width);
    }
    return out.items;
}
fn parse(a: Allocator, p: *Patch, body: Str) !void {
    var lines: std.ArrayList(Line) = .empty;
    var old: u32 = 0;
    var new: u32 = 0;
    var inside = false;
    var it = std.mem.splitScalar(u8, std.mem.trimEnd(u8, body, "\n"), '\n');
    while (it.next()) |raw| {
        if (std.mem.startsWith(u8, raw, "@@ -")) {
            const plus = std.mem.indexOfScalarPos(u8, raw, 4, '+') orelse return error.Invalid;
            old = lineNumber(raw[4..]) orelse return error.Invalid;
            new = lineNumber(raw[plus + 1 ..]) orelse return error.Invalid;
            inside = true;
            try lines.append(a, .{ .kind = .hunk, .text = raw });
            continue;
        }
        if (!inside) continue;
        const text = if (raw.len == 0) "" else try expand(a, raw[1..]);
        var line = Line{ .kind = .context, .text = text };
        switch (if (raw.len == 0) ' ' else raw[0]) {
            '+' => {
                line.kind = .added;
                line.new = new;
                new += 1;
            },
            '-' => {
                line.kind = .removed;
                line.old = old;
                old += 1;
            },
            '\\' => line.kind = .note,
            else => {
                line.old = old;
                line.new = new;
                old += 1;
                new += 1;
            },
        }
        p.cells = @max(p.cells, cellCount(text));
        try lines.append(a, line);
    }
    p.lines = lines.items;
    // Side by side, the removed lines of a change stand next to the added ones.
    var pairs: std.ArrayList(Pair) = .empty;
    var i: u32 = 0;
    while (i < p.lines.len) {
        if (p.lines[i].kind != .removed and p.lines[i].kind != .added) {
            try pairs.append(a, .{ .left = i, .right = i });
            i += 1;
            continue;
        }
        const first = i;
        while (i < p.lines.len and p.lines[i].kind == .removed) i += 1;
        const middle = i;
        while (i < p.lines.len and p.lines[i].kind == .added) i += 1;
        for (0..@max(middle - first, i - middle)) |k| {
            const n: u32 = @intCast(k);
            try pairs.append(a, .{ .left = if (first + n < middle) first + n else null, .right = if (middle + n < i) middle + n else null });
        }
    }
    p.pairs = pairs.items;
}
