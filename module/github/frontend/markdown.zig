//! Presentation subset for the native panel. Keep a single interaction policy
//! for bounded pages, discussions and unsent drafts. All slices borrow the response;
//! never interpret HTML, fetch images, or resolve relative links as files.
const std = @import("std");
const Str = []const u8;
const mem = std.mem;
pub const chunk_bytes = 4096;
pub const max_url = 4096;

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

pub const Fence = struct {
    marker: u8 = 0,
    width: usize = 0,

    // On Next, account for each line on the page where it starts. Look
    // ahead by at most one page if a delimiter crosses the UTF-8 boundary.
    // This pass is independent of the rendering budget.
    pub fn advance(f: Fence, body: Str, start: usize, end: usize) Fence {
        var state = f;
        var pos = start;
        const limit = @min(body.len, end + chunk_bytes);
        while (pos < end) {
            const stop = mem.indexOfScalarPos(u8, body[0..limit], pos, '\n') orelse limit;
            if (pos == 0 or body[pos - 1] == '\n') {
                _ = state.consume(body[pos..stop]);
            }
            pos = stop + 1;
        }
        return state;
    }

    // A shorter fence or one with trailing text cannot end a code block.
    pub fn consume(f: *Fence, line: Str) bool {
        const s = mem.trim(u8, line, " \t\r");
        if (s.len < 3 or (s[0] != '`' and s[0] != '~')) return false;
        const n = run(s, s[0]);
        if (n < 3) return false;
        if (f.marker == 0) {
            f.* = .{ .marker = s[0], .width = @intCast(n) };
        } else if (f.marker == s[0] and n >= f.width and n == s.len) {
            f.* = .{};
        } else return false;
        return true;
    }
};

pub const Block = struct {
    text: Str,
    heading: usize = 0,
    quote: bool = false,
    bullet: Str = "",
    rule: bool = false,
};

pub fn block(line: Str) Block {
    var s = mem.trim(u8, line, " \t\r");
    var b = Block{ .text = s };
    if (mem.startsWith(u8, s, ">")) {
        b.quote = true;
        s = mem.trimStart(u8, s[1..], " \t");
    }
    const n = run(s, '#');
    if (n > 0 and n <= 6 and n < s.len and s[n] == ' ') {
        b.heading = n;
        s = s[n + 1 ..];
    } else if (s.len >= 3 and mem.indexOfScalar(u8, "-*_", s[0]) != null and run(s, s[0]) == s.len) {
        b.rule = true;
    } else if (s.len >= 2 and mem.indexOfScalar(u8, "-*+", s[0]) != null and s[1] == ' ') {
        b.bullet = "•";
        s = s[2..];
        if (s.len >= 4 and s[0] == '[' and s[2] == ']' and s[3] == ' ' and mem.indexOfScalar(u8, " xX", s[1]) != null) {
            b.bullet = if (s[1] == ' ') "☐" else "☑";
            s = s[4..];
        }
    }
    b.text = mem.trimStart(u8, s, " \t");
    return b;
}

pub const Span = struct {
    text: Str,
    kind: enum { plain, strong, emphasis, code, link, issue, mention } = .plain,
    url: Str = "",
};

fn link(label: Str, target: Str) Span {
    if (!webUrl(target)) return .{ .text = label };
    return .{ .text = label, .kind = .link, .url = target };
}

// Keep balanced parentheses in destinations, including Wikipedia-style URLs.
fn destinationEnd(s: Str) ?usize {
    var depth: usize = 0;
    for (s, 0..) |ch, i| switch (ch) {
        '(' => depth += 1,
        ')' => if (depth == 0) return i else {
            depth -= 1;
        },
        else => {},
    };
    return null;
}

pub const Inline = struct {
    rest: Str,

    fn take(it: *Inline, start: usize, length: usize, span: Span) Span {
        if (start != 0) {
            const before = it.rest[0..start];
            it.rest = it.rest[start..];
            return .{ .text = before };
        }
        it.rest = it.rest[length..];
        return span;
    }

    pub fn next(it: *Inline) ?Span {
        const text = it.rest;
        if (text.len == 0) return null;
        var i: usize = 0;
        while (i < text.len) : (i += 1) {
            const s = text[i..];
            switch (s[0]) {
                '\\' => if (s.len >= 2 and std.ascii.isPunctuation(s[1])) {
                    return it.take(i, 2, .{ .text = s[1..2] });
                },
                '`', '*', '_' => {
                    const n = run(s, s[0]);
                    if (s[0] != '`' and (n > 2 or (i > 0 and s[0] == '_' and std.ascii.isAlphanumeric(text[i - 1])))) {
                        i += n - 1;
                        continue;
                    }
                    const end = mem.indexOfPos(u8, s, n, s[0..n]) orelse {
                        i += n - 1;
                        continue;
                    };
                    if (end == n or (s[0] != '`' and (s[n] == ' ' or s[end - 1] == ' '))) continue;
                    return it.take(i, end + n, .{ .text = s[n..end], .kind = if (s[0] == '`') .code else if (n == 2) .strong else .emphasis });
                },
                '#', '@' => {
                    if (i > 0 and !std.ascii.isWhitespace(text[i - 1]) and text[i - 1] != '(') continue;
                    var end: usize = 1;
                    while (end < s.len and (if (s[0] == '#') std.ascii.isDigit(s[end]) else std.ascii.isAlphanumeric(s[end]) or s[end] == '-')) end += 1;
                    if (end == 1 or (end < s.len and !std.ascii.isWhitespace(s[end]) and mem.indexOfScalar(u8, ".,;:!?)", s[end]) == null)) continue;
                    if (s[0] == '#' and (end > 17 or s[1] == '0')) continue;
                    if (s[0] == '@' and (end > 40 or s[1] == '-' or s[end - 1] == '-')) continue;
                    return it.take(i, end, .{ .text = s[0..end], .kind = if (s[0] == '#') .issue else .mention });
                },
                '[' => {
                    const end = mem.indexOfScalar(u8, s, ']') orelse break;
                    if (end == 1 or !mem.startsWith(u8, s[end + 1 ..], "(")) continue;
                    const dest = s[end + 2 ..];
                    const close = destinationEnd(dest) orelse break;
                    const label = s[1..end];
                    if (i > 0 and text[i - 1] == '!') return it.take(i - 1, end + close + 4, .{ .text = label });
                    return it.take(i, end + close + 3, link(label, dest[0..close]));
                },
                '<' => {
                    const end = mem.indexOfScalar(u8, s, '>') orelse break;
                    const target = s[1..end];
                    if (webPrefix(target)) return it.take(i, end + 1, link(target, target));
                    i += end;
                },
                'h', 'H' => {
                    if ((i != 0 and !std.ascii.isWhitespace(text[i - 1])) or !webPrefix(s)) continue;
                    const end = mem.indexOfAny(u8, s, " \t<>\"") orelse s.len;
                    const target = mem.trimEnd(u8, s[0..end], ".,;:!?");
                    return it.take(i, target.len, link(target, target));
                },
                else => {},
            }
        }
        it.rest = "";
        return .{ .text = text };
    }
};

test "fenced code survives page boundaries and only matching delimiters close it" {
    const text = "intro\n~~~~zig\n~~~\n[code](https://example.org)\n~~~~\nnext";
    const initial = Fence{};
    const aligned = initial.advance("~~~\ncode", 0, 3);
    try std.testing.expectEqual('~', aligned.advance("~~~\ncode", 3, 8).marker);
    const split = initial.advance(text, 0, 8);
    try std.testing.expectEqual('~', split.marker);
    const code = split.advance(text, 8, 20);
    try std.testing.expectEqual('~', code.marker);
    try std.testing.expectEqual(0, code.advance(text, 20, text.len).marker);
}

test "task list and inline styles retain user text" {
    const task = block("- [x] **done** and `code`");
    try std.testing.expectEqualStrings("☑", task.bullet);
    var spans = Inline{ .rest = task.text };
    try std.testing.expect(spans.next().?.kind == .strong);
    try std.testing.expectEqualStrings(" and ", spans.next().?.text);
    try std.testing.expect(spans.next().?.kind == .code);
}

test "web destinations require a valid host, not just a URL prefix" {
    for ([_]Str{ "http://localhost:8080/", "HTTPS://example.org/a%20b?x=y#top", "https://[::1]/" }) |url| try std.testing.expect(webUrl(url));
    for ([_]Str{ "file:///etc/passwd", "javascript:alert(1)", "mailto:a@b", "//example.org", "relative", "https://", "https:///path", "https://:80", "https://a@b", "https://.bad", "http://[::1]oops", "http://x:1_2", "https://x/a b", "https://x/\n", "https://x/\\a", "https://x/%zz" }) |url| try std.testing.expect(!webUrl(url));
}

test "inline code, images and blocked destinations never become buttons" {
    var it = Inline{ .rest = "`[x](https://a)`![alt](https://b)[bad](javascript:alert(1))[ok](https://c/a_(b))" };
    const code = it.next().?;
    try std.testing.expect(code.kind == .code);
    try std.testing.expectEqualStrings("[x](https://a)", code.text);
    for ([_]Str{ "alt", "bad" }) |expected| {
        const span = it.next().?;
        try std.testing.expect(span.kind == .plain);
        try std.testing.expectEqualStrings(expected, span.text);
    }
    try std.testing.expectEqualStrings("https://c/a_(b)", it.next().?.url);
    try std.testing.expect(it.next() == null);
}

test "GitHub references respect code, email and identifier boundaries" {
    var it = Inline{ .rest = "See #42, @dev-team and \u{60}#3\u{60} or me@example.org, a#2 #0 #2x @-bad @org/team" };
    var found: usize = 0;
    while (it.next()) |span| switch (span.kind) {
        .issue, .mention => {
            try std.testing.expectEqualStrings(if (found == 0) "#42" else "@dev-team", span.text);
            found += 1;
        },
        else => {},
    };
    try std.testing.expectEqual(2, found);
}
