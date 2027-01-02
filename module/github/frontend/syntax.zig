//! Colors the lines of a change. It knows words, strings, numbers and line
//! comments of common languages; a line is all it sees, so a block comment is
//! only recognized where it starts or by its leading star.
const std = @import("std");
const Str = []const u8;
const mem = std.mem;

pub const Kind = enum { plain, keyword, string, comment, number, call };
pub const Span = struct { len: usize, kind: Kind };
const Family = enum { c, hash, dash, markup, none };

const keywords = std.StaticStringMap(void).initComptime(.{
    .{"and"},         .{"as"},        .{"async"},    .{"await"},  .{"break"},   .{"case"},      .{"catch"},      .{"chan"},
    .{"class"},       .{"const"},     .{"continue"}, .{"def"},    .{"default"}, .{"defer"},     .{"del"},        .{"delete"},
    .{"do"},          .{"elif"},      .{"else"},     .{"enum"},   .{"except"},  .{"export"},    .{"extends"},    .{"extern"},
    .{"fallthrough"}, .{"final"},     .{"finally"},  .{"fn"},     .{"for"},     .{"from"},      .{"fun"},        .{"func"},
    .{"function"},    .{"global"},    .{"go"},       .{"goto"},   .{"if"},      .{"impl"},      .{"implements"}, .{"import"},
    .{"in"},          .{"interface"}, .{"is"},       .{"let"},    .{"loop"},    .{"map"},       .{"match"},      .{"mod"},
    .{"move"},        .{"mut"},       .{"new"},      .{"not"},    .{"null"},    .{"nil"},       .{"None"},       .{"or"},
    .{"orelse"},      .{"override"},  .{"package"},  .{"pass"},   .{"private"}, .{"protected"}, .{"pub"},        .{"public"},
    .{"raise"},       .{"range"},     .{"ref"},      .{"return"}, .{"select"},  .{"self"},      .{"static"},     .{"struct"},
    .{"super"},       .{"switch"},    .{"this"},     .{"throw"},  .{"throws"},  .{"trait"},     .{"true"},       .{"false"},
    .{"True"},        .{"False"},     .{"try"},      .{"type"},   .{"typeof"},  .{"undefined"}, .{"union"},      .{"unsafe"},
    .{"use"},         .{"using"},     .{"val"},      .{"var"},    .{"void"},    .{"when"},      .{"where"},      .{"while"},
    .{"with"},        .{"yield"},     .{"then"},     .{"fi"},     .{"done"},    .{"esac"},      .{"local"},      .{"comptime"},
    .{"errdefer"},    .{"int"},       .{"bool"},     .{"string"}, .{"error"},   .{"float"},     .{"double"},     .{"char"},
    .{"long"},        .{"boolean"},   .{"uint32"},   .{"uint64"}, .{"int32"},   .{"int64"},     .{"byte"},       .{"any"},
});
fn family(path: Str) Family {
    const name = path[if (mem.lastIndexOfScalar(u8, path, '/')) |i| i + 1 else 0..];
    const dot = mem.lastIndexOfScalar(u8, name, '.') orelse return if (mem.eql(u8, name, "Makefile") or mem.eql(u8, name, "Dockerfile")) .hash else .none;
    const ext = name[dot + 1 ..];
    const Known = struct { Family, []const Str };
    for ([_]Known{
        .{ .c, &.{ "go", "rs", "zig", "c", "h", "cc", "cpp", "hpp", "m", "mm", "java", "kt", "kts", "swift", "js", "jsx", "ts", "tsx", "mjs", "cs", "php", "css", "scss", "json", "json5", "proto", "dart", "scala", "gradle", "groovy" } },
        .{ .hash, &.{ "py", "sh", "bash", "zsh", "rb", "yml", "yaml", "toml", "mk", "pl", "ps1", "cfg", "ini", "conf", "r", "tf" } },
        .{ .dash, &.{ "sql", "lua", "hs" } },
        .{ .markup, &.{ "html", "xml", "svg", "vue", "plist" } },
    }) |known| for (known[1]) |e| if (std.ascii.eqlIgnoreCase(e, ext)) return known[0];
    return .none;
}
/// spans covers the whole line. It returns at most `out.len` of them.
pub fn spans(line: Str, path: Str, out: []Span) []const Span {
    const lang = family(path);
    var n: usize = 0;
    var i: usize = 0;
    while (i < line.len) {
        const s = line[i..];
        var len: usize = 1;
        var kind: Kind = .plain;
        if (n + 1 >= out.len or lang == .none) {
            len = s.len;
        } else if (starts(lang, line, i)) {
            kind = .comment;
            len = if (mem.startsWith(u8, s, "/*")) (if (mem.indexOf(u8, s, "*/")) |end| end + 2 else s.len) else s.len;
        } else switch (s[0]) {
            '"', '\'', '`' => {
                while (len < s.len and s[len] != s[0]) len += if (s[len] == '\\') 2 else 1;
                // An apostrophe without a partner is a lifetime or prose.
                if (len < s.len) {
                    len += 1;
                    kind = .string;
                } else if (s[0] == '\'') len = 1 else {
                    len = s.len;
                    kind = .string;
                }
            },
            '0'...'9' => {
                while (len < s.len and (std.ascii.isAlphanumeric(s[len]) or s[len] == '.' or s[len] == '_')) len += 1;
                kind = .number;
            },
            'a'...'z', 'A'...'Z', '_' => {
                while (len < s.len and (std.ascii.isAlphanumeric(s[len]) or s[len] == '_')) len += 1;
                if (lang != .markup) kind = if (keywords.has(s[0..len]) and (i == 0 or line[i - 1] != '.')) .keyword else if (len < s.len and s[len] == '(') .call else .plain;
            },
            else => while (len < s.len and !(std.ascii.isAlphanumeric(s[len]) or s[len] == '_' or mem.indexOfScalar(u8, "\"'`/#-<*", s[len]) != null)) {
                len += 1;
            },
        }
        if (n != 0 and out[n - 1].kind == kind) out[n - 1].len += len else {
            out[n] = .{ .len = len, .kind = kind };
            n += 1;
        }
        i += len;
    }
    return out[0..n];
}
fn starts(lang: Family, line: Str, i: usize) bool {
    const s = line[i..];
    return switch (lang) {
        .c => mem.startsWith(u8, s, "//") or mem.startsWith(u8, s, "/*") or (s[0] == '*' and (s.len == 1 or s[1] == ' ' or s[1] == '/') and mem.trim(u8, line[0..i], " ").len == 0),
        .hash => s[0] == '#' and (i == 0 or line[i - 1] == ' '),
        .dash => mem.startsWith(u8, s, "--"),
        .markup => mem.startsWith(u8, s, "<!--"),
        .none => false,
    };
}

test "spans cover each line and stop at the limit" {
    var buf: [64]Span = undefined;
    for ([_]Str{ "func main() { x := \"a\\\"b\" // 注释", "'a", "\"open", "\"\\", "# 中文", "", " * star", "a/b/* c */ d", "1.5e3 + x_1" }) |line| for ([_]Str{ "a.go", "b.py", "c.txt", "Makefile", "x.sql", "y.html" }) |path| for ([_]usize{ 2, 3, 64 }) |limit| {
        var sum: usize = 0;
        for (spans(line, path, buf[0..limit])) |span| sum += span.len;
        try std.testing.expectEqual(line.len, sum);
    };
    const got = spans("return f(\"x\", 1) // no", "a.go", &buf);
    for ([_]Kind{ .keyword, .plain, .call, .plain, .string, .plain, .number, .plain, .comment }, got) |want, span| try std.testing.expectEqual(want, span.kind);
}
