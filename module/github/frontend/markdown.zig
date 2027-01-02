//! Prepares GitHub text for display. It cuts a text into the parts the panel
//! lays out on its own and turns what only GitHub knows, such as references,
//! into ordinary links. HTML is never interpreted and images are not fetched.
const std = @import("std");
const Str = []const u8;
const mem = std.mem;
const Allocator = mem.Allocator;
const Out = std.ArrayList(u8);
pub const max_url = 4096;
const max_columns = 12;

pub fn webUrl(url: Str) bool {
    if (url.len > max_url or !webPrefix(url)) return false;
    for (url, 0..) |ch, i| {
        if (ch <= ' ' or ch == 127 or ch == '\\' or ch == '<' or ch == '>' or ch == '"') return false;
        if (ch == '%' and (i + 2 >= url.len or !std.ascii.isHex(url[i + 1]) or !std.ascii.isHex(url[i + 2]))) return false;
    }
    const uri = std.Uri.parse(url) catch return false;
    const host = (uri.host orelse return false).percent_encoded;
    if (uri.user != null or host.len == 0) return false;
    const rest = url[uri.scheme.len + 3 + host.len ..];
    const port = rest[0 .. mem.indexOfAny(u8, rest, "/?#") orelse rest.len];
    if (port.len != 0) {
        if (port[0] != ':' or uri.port == null) return false;
        for (port[1..]) |ch| if (!std.ascii.isDigit(ch)) return false;
    }
    if (host[0] == '[') {
        _ = std.Io.net.IpAddress.parseLiteral(host) catch return false;
    } else std.Io.net.HostName.validate(host) catch return false;
    return true;
}
fn webPrefix(text: Str) bool {
    return std.ascii.startsWithIgnoreCase(text, "https://") or std.ascii.startsWithIgnoreCase(text, "http://");
}
fn run(text: Str, marker: u8) usize {
    var n: usize = 0;
    while (n < text.len and text[n] == marker) n += 1;
    return n;
}

pub const Code = struct { source: Str, text: Str };
pub const Table = struct { source: Str, columns: usize, cells: []const Str };
pub const Block = union(enum) { heading: Str, text: Str, code: Code, table: Table };

const Fence = struct {
    marker: u8 = 0,
    width: usize = 0,
    // A shorter fence or one with trailing text cannot end a code block.
    fn consume(f: *Fence, line: Str) bool {
        const s = mem.trim(u8, line, " \t\r");
        if (s.len < 3 or (s[0] != '`' and s[0] != '~')) return false;
        const n = run(s, s[0]);
        if (n < 3) return false;
        if (f.marker == 0) {
            if (s[0] == '`' and mem.indexOfScalar(u8, s[n..], '`') != null) return false;
            f.* = .{ .marker = s[0], .width = n };
        } else if (f.marker == s[0] and n >= f.width and n == s.len) {
            f.* = .{};
        } else return false;
        return true;
    }
};

/// split cuts a text into headings, code, tables and everything between them.
/// Code and tables inside of lists stay there. `repo` is what #1 belongs to.
pub fn split(a: Allocator, body: Str, repo: Str) Allocator.Error![]const Block {
    var blocks: std.ArrayList(Block) = .empty;
    var text: Out = .empty;
    var fence = Fence{};
    var code_start: ?usize = null;
    var code_text: usize = 0;
    var comment = false;
    var at: usize = 0;
    while (at < body.len) {
        const start = at;
        const end = mem.indexOfScalarPos(u8, body, at, '\n') orelse body.len;
        at = @min(body.len, end + 1);
        const raw = mem.trimEnd(u8, body[start..end], "\r");
        if (fence.marker != 0) {
            const closed = fence.consume(raw);
            if (code_start) |from| {
                if (!closed and at < body.len) continue;
                const last = if (closed) start else body.len;
                try blocks.append(a, .{ .code = .{ .source = body[from..end], .text = mem.trimEnd(u8, body[code_text..@max(code_text, last)], "\r\n") } });
                code_start = null;
                fence = .{};
            } else try appendLine(a, &text, raw);
            continue;
        }
        var line = raw;
        if (comment or mem.indexOf(u8, line, "<!--") != null) {
            line = try uncomment(a, line, &comment);
            if (mem.trim(u8, line, " \t").len == 0) continue;
        }
        if (fence.consume(line)) {
            if (line[0] != ' ' and line[0] != '\t') {
                try flush(a, &blocks, &text);
                code_start = start;
                code_text = at;
                if (at >= body.len) try blocks.append(a, .{ .code = .{ .source = body[start..end], .text = "" } });
            } else try appendLine(a, &text, line);
            continue;
        }
        const level = run(line, '#');
        if (level > 0 and level <= 6 and level < line.len and line[level] == ' ') {
            try flush(a, &blocks, &text);
            try blocks.append(a, .{ .heading = try links(a, line, repo) });
            continue;
        }
        if (columnsOf(line)) |columns| {
            const rule_end = mem.indexOfScalarPos(u8, body, at, '\n') orelse body.len;
            if (isRule(body[@min(at, rule_end)..rule_end], columns)) {
                try flush(a, &blocks, &text);
                at = @min(body.len, rule_end + 1);
                var cells: std.ArrayList(Str) = .empty;
                try addRow(a, &cells, line, columns, repo);
                while (at < body.len) {
                    const stop = mem.indexOfScalarPos(u8, body, at, '\n') orelse body.len;
                    const row = mem.trim(u8, body[at..stop], " \t\r");
                    if (mem.indexOfScalar(u8, row, '|') == null) break;
                    try addRow(a, &cells, row, columns, repo);
                    at = @min(body.len, stop + 1);
                }
                try blocks.append(a, .{ .table = .{ .source = mem.trimEnd(u8, body[start..at], "\r\n"), .columns = columns, .cells = cells.items } });
                continue;
            }
        }
        try appendLine(a, &text, try links(a, line, repo));
    }
    try flush(a, &blocks, &text);
    return blocks.items;
}
fn appendLine(a: Allocator, text: *Out, line: Str) !void {
    try text.appendSlice(a, line);
    try text.append(a, '\n');
}
fn flush(a: Allocator, blocks: *std.ArrayList(Block), text: *Out) !void {
    const kept = mem.trimEnd(u8, mem.trimStart(u8, text.items, "\r\n"), " \t\r\n");
    if (kept.len != 0) try blocks.append(a, .{ .text = kept });
    text.* = .empty;
}
fn uncomment(a: Allocator, line: Str, inside: *bool) !Str {
    var out: Out = .empty;
    var rest = line;
    while (rest.len != 0) {
        if (inside.*) {
            const end = mem.indexOf(u8, rest, "-->") orelse break;
            rest = rest[end + 3 ..];
            inside.* = false;
        } else {
            const start = mem.indexOf(u8, rest, "<!--") orelse rest.len;
            try out.appendSlice(a, rest[0..start]);
            if (start == rest.len) break;
            rest = rest[start + 4 ..];
            inside.* = true;
        }
    }
    return out.items;
}
// A table row, without the bars around it.
fn inner(line: Str) Str {
    var s = mem.trim(u8, line, " \t\r");
    if (s.len != 0 and s[0] == '|') s = s[1..];
    if (s.len != 0 and s[s.len - 1] == '|' and (s.len < 2 or s[s.len - 2] != '\\')) s = s[0 .. s.len - 1];
    return s;
}
const Cells = struct {
    rest: ?Str,
    fn next(it: *Cells) ?Str {
        const s = it.rest orelse return null;
        for (s, 0..) |ch, i| if (ch == '|' and (i == 0 or s[i - 1] != '\\')) {
            it.rest = s[i + 1 ..];
            return mem.trim(u8, s[0..i], " \t");
        };
        it.rest = null;
        return mem.trim(u8, s, " \t");
    }
};
fn columnsOf(line: Str) ?usize {
    if (line.len == 0 or line[0] == ' ' or line[0] == '\t' or mem.indexOfScalar(u8, line, '|') == null) return null;
    var it = Cells{ .rest = inner(line) };
    var n: usize = 0;
    while (it.next() != null) n += 1;
    return if (n <= max_columns) n else null;
}
fn isRule(line: Str, columns: usize) bool {
    if (mem.indexOfScalar(u8, line, '-') == null) return false;
    var it = Cells{ .rest = inner(line) };
    var n: usize = 0;
    while (it.next()) |cell| : (n += 1) {
        const dashes = mem.trim(u8, cell, ":");
        if (dashes.len == 0 or run(dashes, '-') != dashes.len) return false;
    }
    return n == columns;
}
fn addRow(a: Allocator, cells: *std.ArrayList(Str), line: Str, columns: usize, repo: Str) !void {
    var it = Cells{ .rest = inner(line) };
    for (0..columns) |_| {
        const cell = it.next() orelse "";
        try cells.append(a, try links(a, try mem.replaceOwned(u8, a, cell, "\\|", "|"), repo));
    }
}

fn destinationEnd(s: Str) ?usize {
    // Parentheses in destinations are balanced, as in Wikipedia's.
    var depth: usize = 0;
    for (s[0..@min(s.len, 1024)], 0..) |ch, i| switch (ch) {
        '(' => depth += 1,
        ')' => if (depth == 0) return i else {
            depth -= 1;
        },
        else => {},
    };
    return null;
}
fn labelEnd(s: Str) ?usize {
    var depth: usize = 0;
    for (s[0..@min(s.len, 1024)], 0..) |ch, i| switch (ch) {
        '[' => depth += 1,
        ']' => {
            depth -= 1;
            if (depth == 0) return i;
        },
        else => {},
    };
    return null;
}
fn attribute(tag: Str, name: Str) Str {
    var at: usize = 0;
    while (std.ascii.findIgnoreCasePos(tag, at, name)) |i| {
        at = i + name.len;
        if (i == 0 or !std.ascii.isWhitespace(tag[i - 1]) or at + 1 >= tag.len or tag[at] != '=') continue;
        const quote = tag[at + 1];
        if (quote != '"' and quote != '\'') return "";
        const end = mem.indexOfScalarPos(u8, tag, at + 2, quote) orelse return "";
        return tag[at + 2 .. end];
    }
    return "";
}
fn isName(ch: u8) bool {
    return std.ascii.isAlphanumeric(ch) or ch == '-' or ch == '_' or ch == '.';
}
fn digits(s: Str) usize {
    var n: usize = 0;
    while (n < s.len and std.ascii.isDigit(s[n])) n += 1;
    return if (n == 0 or n > 10 or s[0] == '0' or (n < s.len and (std.ascii.isAlphanumeric(s[n]) or s[n] == '_'))) 0 else n;
}
// The repository and number in the address of a pull request or an issue.
fn reference(url: Str) ?struct { repo: Str, number: Str } {
    const host = "https://github.com/";
    if (!mem.startsWith(u8, url, host)) return null;
    const path = url[host.len..];
    for ([_]Str{ "/pull/", "/issues/" }) |kind| {
        const i = mem.indexOf(u8, path, kind) orelse continue;
        const number = path[i + kind.len ..];
        if (mem.count(u8, path[0..i], "/") == 1 and digits(number) == number.len and number.len != 0) return .{ .repo = path[0..i], .number = number };
    }
    return null;
}
fn image(a: Allocator, out: *Out, alt: Str, url: Str) !void {
    const name = if (mem.trim(u8, alt, " ").len == 0) "image" else alt;
    if (webUrl(url)) try out.print(a, "[{s}]({s})", .{ name, url }) else try out.appendSlice(a, name);
}

/// links writes references to issues, accounts and pictures as Markdown links.
/// Code and existing links stay as they are.
pub fn links(a: Allocator, text: Str, repo: Str) Allocator.Error!Str {
    if (mem.indexOfAny(u8, text, "#@<!/") == null) return text;
    var out: Out = .empty;
    var i: usize = 0;
    while (i < text.len) {
        // No construct is longer, so a text of unclosed ones costs little.
        const s = text[i..@min(text.len, i + max_url)];
        // References also start right after Chinese text.
        const free = i == 0 or !(std.ascii.isAlphanumeric(text[i - 1]) or mem.indexOfScalar(u8, "_/&#@", text[i - 1]) != null);
        var used: usize = 1;
        switch (s[0]) {
            '\\' => used = @min(s.len, 2),
            '`' => {
                const n = run(s, '`');
                used = if (mem.indexOfPos(u8, s, n, s[0..n])) |end| end + n else n;
            },
            '!' => if (s.len > 1 and s[1] == '[') if (labelEnd(s[1..])) |end| {
                if (mem.startsWith(u8, s[end + 2 ..], "(")) if (destinationEnd(s[end + 3 ..])) |close| {
                    const dest = s[end + 3 ..][0..close];
                    try image(a, &out, s[2 .. end + 1], dest[0 .. mem.indexOfScalar(u8, dest, ' ') orelse dest.len]);
                    i += end + close + 4;
                    continue;
                };
            },
            '[' => if (labelEnd(s)) |end| {
                if (mem.startsWith(u8, s[end + 1 ..], "(")) if (destinationEnd(s[end + 2 ..])) |close| {
                    // A badge is a picture inside of a link.
                    const label = s[1..end];
                    if (mem.startsWith(u8, label, "![")) {
                        const alt = label[2 .. mem.indexOfScalar(u8, label, ']') orelse label.len];
                        try image(a, &out, alt, s[end + 2 ..][0..close]);
                        i += end + close + 3;
                        continue;
                    }
                    used = end + close + 3;
                };
            },
            '<' => if (mem.indexOfScalar(u8, s, '>')) |end| {
                const tag = s[1..end];
                if (webPrefix(tag)) {
                    used = end + 1;
                } else if (std.ascii.startsWithIgnoreCase(tag, "img ")) {
                    try image(a, &out, attribute(tag, "alt"), attribute(tag, "src"));
                    i += end + 1;
                    continue;
                } else if (std.ascii.eqlIgnoreCase(tag, "summary") or std.ascii.eqlIgnoreCase(tag, "/summary")) {
                    try out.appendSlice(a, "**");
                    i += end + 1;
                    continue;
                } else if (std.ascii.startsWithIgnoreCase(tag, "a ")) if (std.ascii.findIgnoreCasePos(s, end, "</a>")) |close| {
                    const url = attribute(tag, "href");
                    if (webUrl(url)) {
                        try out.print(a, "[{s}]({s})", .{ s[end + 1 .. close], url });
                        i += close + 4;
                        continue;
                    }
                };
            },
            '#' => if (free and repo.len != 0) {
                const n = digits(s[1..]);
                if (n != 0) {
                    try out.print(a, "[#{s}](https://github.com/{s}/issues/{s})", .{ s[1..][0..n], repo, s[1..][0..n] });
                    i += n + 1;
                    continue;
                }
            },
            '@' => if (free) {
                var n: usize = 1;
                while (n < s.len and (std.ascii.isAlphanumeric(s[n]) or s[n] == '-')) n += 1;
                const name = mem.trimEnd(u8, s[1..n], "-");
                if (name.len != 0 and name.len < 40 and name[0] != '-' and (n == s.len or (s[n] != '/' and s[n] != '_'))) {
                    try out.print(a, "[@{s}](https://github.com/{s})", .{ name, name });
                    i += name.len + 1;
                    continue;
                }
            },
            else => if (webPrefix(s)) {
                used = mem.indexOfAny(u8, s, " \t<>\"`") orelse s.len;
                for (s[0..used], 0..) |ch, k| if (ch >= 0x80) {
                    used = k;
                    break;
                };
                used = mem.trimEnd(u8, s[0..used], ".,;:!?)*").len;
                if (reference(s[0..used])) |ref| {
                    try out.print(a, "[{s}#{s}]({s})", .{ if (std.ascii.eqlIgnoreCase(ref.repo, repo)) "" else ref.repo, ref.number, s[0..used] });
                    i += used;
                    continue;
                }
            } else if (std.ascii.isAlphanumeric(s[0])) {
                while (used < s.len and isName(s[used])) used += 1;
                const owner = used;
                if (used < s.len and s[used] == '/' and free) {
                    var end = used + 1;
                    while (end < s.len and isName(s[end])) end += 1;
                    const n = if (end > owner + 1 and end < s.len and s[end] == '#') digits(s[end + 1 ..]) else 0;
                    if (n != 0) {
                        const number = s[end + 1 ..][0..n];
                        try out.print(a, "[{s}#{s}](https://github.com/{s}/issues/{s})", .{ s[0..end], number, s[0..end], number });
                        i += end + 1 + n;
                        continue;
                    }
                }
            },
        }
        try out.appendSlice(a, s[0..used]);
        i += used;
    }
    return out.items;
}
/// plain is roughly what a cell shows, to weigh the columns of a table by.
pub fn plain(text: Str) usize {
    var n: usize = 0;
    var widest: usize = 0;
    var i: usize = 0;
    while (i < text.len) : (i += 1) {
        if (text[i] == ']' and i + 1 < text.len and text[i + 1] == '(') {
            i += 1 + (destinationEnd(text[i + 2 ..]) orelse 0) + 1;
            continue;
        }
        if (std.ascii.startsWithIgnoreCase(text[i..], "<br")) {
            widest = @max(widest, n);
            n = 0;
        }
        // Chinese characters take two cells and three bytes.
        n += if (text[i] < 0x80) @intFromBool(text[i] != '`' and text[i] != '*') else if (text[i] & 0xc0 == 0xc0) 2 else 0;
    }
    return @max(widest, n);
}

const testing = std.testing;
test "web destinations require a valid host, not just a URL prefix" {
    for ([_]Str{ "http://localhost:8080/", "HTTPS://example.org/a%20b?x=y#top", "https://[::1]/" }) |url| try testing.expect(webUrl(url));
    for ([_]Str{ "file:///etc/passwd", "javascript:alert(1)", "mailto:a@b", "//example.org", "relative", "https://", "https:///path", "https://:80", "https://a@b", "https://.bad", "http://[::1]oops", "http://x:1_2", "https://x/a b", "https://x/\n", "https://x/\\a", "https://x/%zz" }) |url| try testing.expect(!webUrl(url));
}
fn expectLinks(want: Str, text: Str) !void {
    var arena = std.heap.ArenaAllocator.init(testing.allocator);
    defer arena.deinit();
    try testing.expectEqualStrings(want, try links(arena.allocator(), text, "o/r"));
}
test "references become links" {
    try expectLinks("见[#42](https://github.com/o/r/issues/42)。", "见#42。");
    try expectLinks("[a/b.c#7](https://github.com/a/b.c/issues/7), [@dev-team](https://github.com/dev-team)", "a/b.c#7, @dev-team");
    try expectLinks("[#3](https://github.com/o/r/pull/3) [x/y#4](https://github.com/x/y/issues/4)", "https://github.com/o/r/pull/3 https://github.com/x/y/issues/4");
    try expectLinks("[Shot](https://x/a.png) [CI](https://ci/x) [image](https://x/b)", "![Shot](https://x/a.png) [![CI](https://b/c.svg)](https://ci/x) <img width=\"1\" src=\"https://x/b\">");
    try expectLinks("[docs](https://d/) **More**", "<a href=\"https://d/\">docs</a> <summary>More</summary>");
}
test "code, mail and identifiers are not references" {
    for ([_]Str{ "`#3 @me`", "me@example.org a#2 #0 #2x @-bad @org/team", "[x#1](https://a/#2)", "<https://a/#1>", "https://a/b#1", "\\#5", "&#39;", "## title", "#", "@", "![", "[a](", "<" }) |text| try expectLinks(text, text);
    try expectLinks("bad", "![bad](javascript:alert(1))");
}
test "a text is cut at headings, code and tables" {
    var arena = std.heap.ArenaAllocator.init(testing.allocator);
    defer arena.deinit();
    const text =
        \\<!-- hint
        \\two lines -->
        \\## Title
        \\- item
        \\  ```
        \\  | kept |
        \\  ```
        \\
        \\~~~~zig
        \\~~~
        \\# code
        \\~~~~
        \\| A | B |
        \\| :-- | --: |
        \\| `a\|b` | #1 |
        \\| one |
        \\after <!-- gone --> text
        \\| no | table |
    ;
    const blocks = try split(arena.allocator(), text, "o/r");
    try testing.expectEqual(5, blocks.len);
    try testing.expectEqualStrings("## Title", blocks[0].heading);
    try testing.expectEqualStrings("- item\n  ```\n  | kept |\n  ```", blocks[1].text);
    try testing.expectEqualStrings("~~~\n# code", blocks[2].code.text);
    try testing.expectEqualStrings("~~~~zig\n~~~\n# code\n~~~~", blocks[2].code.source);
    const table = blocks[3].table;
    try testing.expectEqual(2, table.columns);
    for ([_]Str{ "A", "B", "`a|b`", "[#1](https://github.com/o/r/issues/1)", "one", "" }, table.cells) |want, cell| try testing.expectEqualStrings(want, cell);
    try testing.expectEqualStrings("after  text\n| no | table |", blocks[4].text);
}
test "text that ends early keeps what it has" {
    var arena = std.heap.ArenaAllocator.init(testing.allocator);
    defer arena.deinit();
    for ([_]Str{ "```", "```\ncode", "```\ncode\n", "```\r\ncode\r\n```\r\n" }, [_]Str{ "", "code", "code", "code" }) |text, want| {
        const blocks = try split(arena.allocator(), text, "");
        try testing.expectEqual(1, blocks.len);
        try testing.expectEqualStrings(want, blocks[0].code.text);
    }
    try testing.expectEqual(0, (try split(arena.allocator(), "\n<!-- only -->\n", "")).len);
    _ = try split(arena.allocator(), "| a |\n|---|", "");
}
