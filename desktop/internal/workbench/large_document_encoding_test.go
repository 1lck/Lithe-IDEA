package workbench

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// encodedLargeText is text of more than three segments: the first is nothing but ASCII, so the
// encoding is detected from a later one, and lines of other characters and stretches of ASCII
// follow each other after it. sample is the characters its other lines hold.
func encodedLargeText(sample string) string {
	var b strings.Builder
	for b.Len() < largeSegmentBytes+largeSegmentBytes/4 {
		b.WriteString("plain ascii line of a log file, with nothing else in it\n")
	}
	for i := 0; b.Len() < 3*largeSegmentBytes+largeSegmentBytes/2; i++ {
		b.WriteString(sample)
		b.WriteString(strings.Repeat(" value", i%7))
		b.WriteString("\r\n")
		if i%500 == 0 {
			b.WriteString(strings.Repeat("ascii between the others\n", 4000))
		}
	}
	// The file does not end with a line break.
	b.WriteString(sample)
	return b.String()
}

// encodeWhole is text in encoding as Core encodes it whole, which is how a file of any other
// size is written.
func encodeWhole(t *testing.T, text, encoding string, bom bool) []byte {
	t.Helper()
	encoded, err := core.NewClient().EncodeFileText(context.Background(), text, encoding, &bom)
	if err != nil {
		t.Fatalf("%s: %v", encoding, err)
	}
	return encoded.Bytes
}

func writeEncodedLarge(t *testing.T, name string, data []byte) (root, path string) {
	t.Helper()
	root = t.TempDir()
	path = filepath.Join(root, name)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return root, path
}

// Only the first segment starts a file. A U+FEFF at a later boundary is text, not a BOM.
func TestLargeDocumentPreservesInteriorBOM(t *testing.T) {
	for _, encoding := range []string{"utf-8-bom", "utf-16le-bom", "utf-16be-bom"} {
		t.Run(encoding, func(t *testing.T) {
			// End the first line exactly at the first stream boundary, including the BOM.
			units := largeSegmentBytes - 3
			if isUTF16(encoding) {
				units = largeSegmentBytes/2 - 1
			}
			text := strings.Repeat("a", units-2) + "\r\n\ufeff中😀\nend"
			disk := encodeWhole(t, text, encoding, true)
			_, path := writeEncodedLarge(t, "marked.txt", disk)
			kernel := core.NewClient()
			read, err := openLargeDocument(t.Context(), kernel, path, largeDocumentMaxBytes)
			if err != nil || read.encoding != encoding || !read.hasBOM || read.lossy {
				t.Fatalf("encoding %q, BOM %t, lossy %t, error %v", read.encoding, read.hasBOM, read.lossy, err)
			}
			snapshot := read.content.Snapshot()
			if !snapshot.EqualBytes([]byte(text)) {
				t.Fatalf("decoded %d bytes, want %d including interior U+FEFF", snapshot.Len(), len(text))
			}
			out := &encodedRope{ctx: t.Context(), kernel: kernel, text: snapshot, encoding: read.encoding, bom: read.hasBOM}
			var saved bytes.Buffer
			if _, err := out.WriteTo(&saved); err != nil || !bytes.Equal(saved.Bytes(), disk) {
				t.Fatalf("saved %d bytes, want %d, error %v", saved.Len(), len(disk), err)
			}
		})
	}
}

// Exercise more segments than the parallel window, including a long line, a
// non-aligned suffix carried to each new buffer, and a final line without LF.
func TestLargeDocumentReusesCodecBuffersInOrder(t *testing.T) {
	var text strings.Builder
	for i := 0; i < largeCodecWorkers+4; i++ {
		line := string(rune('a'+i)) + strings.Repeat("x", 120) + "中文\r\n"
		text.WriteString(strings.Repeat(line, largeSegmentBytes/127))
	}
	text.WriteString(strings.Repeat("x", largeBufferBytes+1) + "长行\n尾")
	disk := encodeWhole(t, text.String(), "gbk", false)
	_, path := writeEncodedLarge(t, "log.txt", disk)
	kernel := core.NewClient()
	read, err := decodeLargeDocument(t.Context(), kernel, path, largeDocumentMaxBytes, "gbk")
	if err != nil || read.lossy || !read.content.Snapshot().EqualBytes([]byte(text.String())) {
		t.Fatalf("decoded %d bytes, want %d, lossy %t, error %v", read.content.Snapshot().Len(), text.Len(), read.lossy, err)
	}
	out := &encodedRope{ctx: t.Context(), kernel: kernel, text: read.content.Snapshot(), encoding: read.encoding}
	var saved bytes.Buffer
	if _, err := out.WriteTo(&saved); err != nil || !bytes.Equal(saved.Bytes(), disk) {
		t.Fatalf("saved %d bytes, want %d, error %v", saved.Len(), len(disk), err)
	}
	if identity := largeIdentityOf(read.disk); identity == nil || *identity != *out.written {
		t.Fatal("streamed save changed the disk identity")
	}
}

func TestLargeDocumentLossyContinuation(t *testing.T) {
	prefix := strings.Repeat("a", largeSegmentBytes-4) + "\n"
	disk := []byte("\ufeff" + prefix + "\xff\r\n")
	_, path := writeEncodedLarge(t, "bad.txt", disk)
	kernel := core.NewClient()
	if _, err := openLargeDocument(t.Context(), kernel, path, largeDocumentMaxBytes); !errors.Is(err, errUnsupportedEncoding) {
		t.Fatalf("auto-detected invalid continuation: %v", err)
	}
	read, err := decodeLargeDocument(t.Context(), kernel, path, largeDocumentMaxBytes, "utf-8-bom")
	if err != nil || !read.lossy || !read.content.Snapshot().EqualBytes([]byte(prefix+"\ufffd\r\n")) {
		t.Fatalf("explicit decoding: lossy %t, error %v", read.lossy, err)
	}
}

// A large file in another encoding opens in the encoding Core detects for the whole file, with
// the text Core decodes from the whole file, and saves as Core encodes the whole text: reading
// and writing it a segment at a time changes nothing of that.
func TestLargeDocumentOpensAndSavesOtherEncodings(t *testing.T) {
	cases := []struct {
		name, encoding string
		bom            bool
		sample         string
	}{
		{"utf-8 with a byte order mark", "utf-8", true, "注释 naïve 😀 行"},
		{"utf-16 little endian", "utf-16le", true, "注释 naïve 😀 行"},
		{"utf-16 big endian", "utf-16be", true, "注释 naïve 😀 行"},
		{"gbk", "gbk", false, "这是一行简体中文的日志内容，用来检测编码"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			text := encodedLargeText(c.sample)
			disk := encodeWhole(t, text, c.encoding, c.bom)
			whole, err := core.NewClient().DecodeFileBytes(context.Background(), disk, "")
			if err != nil || whole.Text != text {
				t.Fatalf("Core does not detect the file whole: %v", err)
			}
			h := newHarness(t, &testKernel{Client: core.NewClient()})
			root, path := writeEncodedLarge(t, "notes.txt", disk)
			d := openLarge(t, h, root, path)
			if !d.large || d.encoding != whole.Encoding || d.hasBOM != whole.HasBOM {
				t.Fatalf("large = %t, encoding %q (mark %t), want %q (mark %t)", d.large, d.encoding, d.hasBOM, whole.Encoding, whole.HasBOM)
			}
			if !d.view.TextSnapshot().EqualBytes([]byte(text)) {
				t.Fatal("the document does not hold the file's text")
			}
			if len(d.diskBytes) > 64 {
				t.Fatalf("the document keeps %d bytes of the file", len(d.diskBytes))
			}
			p := h.app.project
			// A check of the unchanged file changes nothing.
			revision := d.view.Revision()
			d.checkPending = true
			h.app.scheduleDocumentChecks(p)
			awaitDocumentState(t, h, func() bool { return !d.checking && !d.checkPending })
			if d.view.Revision() != revision || d.checkFailed || d.conflicted {
				t.Fatalf("a check of an unchanged file changed the document (failed = %t)", d.checkFailed)
			}
			// Two saves: the second is guarded by what the first wrote.
			for _, added := range []string{"\n" + c.sample + " 结尾\n", "again\n"} {
				text += added
				h.app.insertForTest(d, added)
				h.app.saveDocument(p, d.id)
				h.settle()
				got, err := os.ReadFile(path)
				if want := encodeWhole(t, text, c.encoding, c.bom); err != nil || !bytes.Equal(got, want) {
					t.Fatalf("saved %d bytes, want %d, error %v (%q)", len(got), len(want), err, h.app.notice)
				}
				if d.dirty() {
					t.Fatal("the document is still changed after its save")
				}
			}
			// A change on disk is read again in the same encoding.
			text = c.sample + "\n" + text
			if err := os.WriteFile(path, encodeWhole(t, text, c.encoding, c.bom), 0o600); err != nil {
				t.Fatal(err)
			}
			d.checkPending = true
			h.app.scheduleDocumentChecks(p)
			awaitDocumentState(t, h, func() bool { return d.view.TextSnapshot().EqualBytes([]byte(text)) })
			if d.dirty() || d.conflicted || d.encoding != whole.Encoding {
				t.Fatalf("after the reload: dirty = %t, conflicted = %t, encoding %q", d.dirty(), d.conflicted, d.encoding)
			}
			// The save after it is guarded by the file as it was read again.
			h.app.insertForTest(d, "last\n")
			h.app.saveDocument(p, d.id)
			h.settle()
			got, err := os.ReadFile(path)
			if want := encodeWhole(t, text+"last\n", c.encoding, c.bom); err != nil || !bytes.Equal(got, want) {
				t.Fatalf("after the reload, saved %d bytes, want %d, error %v", len(got), len(want), err)
			}
		})
	}
}

// A large document in another encoding is guarded as any other: a file changed on disk, even
// to bytes of the same length, is not replaced.
func TestLargeDocumentInAnotherEncodingDoesNotOverwriteExternalChanges(t *testing.T) {
	text := encodedLargeText("这是一行简体中文的日志内容，用来检测编码")
	disk := encodeWhole(t, text, "gbk", false)
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	root, path := writeEncodedLarge(t, "notes.txt", disk)
	d := openLarge(t, h, root, path)
	h.app.insertForTest(d, "local")
	external := bytes.Clone(disk)
	external[10] = 'Z'
	if err := os.WriteFile(path, external, 0o600); err != nil {
		t.Fatal(err)
	}
	h.app.saveDocument(h.app.project, d.id)
	h.settle()
	if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, external) {
		t.Fatalf("the external content was overwritten: error %v", err)
	}
	if !d.view.Dirty() {
		t.Fatal("the edit was marked saved after a conflict")
	}
	// Do not discard the changed buffer on cleanup: restore the baseline so that it saves.
	t.Cleanup(func() {
		if err := os.WriteFile(path, disk, 0o600); err != nil {
			t.Error(err)
			return
		}
		h.app.closeProject()
		h.settle()
	})
}

// A character the encoding cannot hold fails the save and leaves the file as it was; saving in
// another encoding writes the file in it, and a choice that cannot hold the text is undone.
func TestLargeDocumentSavesInAChosenEncoding(t *testing.T) {
	text := encodedLargeText("这是一行简体中文的日志内容，用来检测编码")
	disk := encodeWhole(t, text, "gbk", false)
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	root, path := writeEncodedLarge(t, "notes.txt", disk)
	d := openLarge(t, h, root, path)
	p := h.app.project
	if d.encoding != "gbk" {
		t.Fatalf("encoding %q", d.encoding)
	}
	text += "😀"
	h.app.insertForTest(d, "😀")
	h.app.saveDocument(p, d.id)
	h.settle()
	if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, disk) {
		t.Fatalf("a save that could not be encoded changed the file: error %v", err)
	}
	if !d.dirty() || d.encoding != "gbk" {
		t.Fatalf("after the failed save: dirty = %t, encoding %q", d.dirty(), d.encoding)
	}
	// UTF-16 holds it. No temporary file of the failed save is left beside the document.
	h.app.saveWithEncoding(p, d, "utf-16le-bom")
	h.settle()
	got, err := os.ReadFile(path)
	if want := encodeWhole(t, text, "utf-16le", true); err != nil || !bytes.Equal(got, want) {
		t.Fatalf("saved %d bytes in UTF-16, want %d, error %v (%q)", len(got), len(want), err, h.app.notice)
	}
	if entries, err := os.ReadDir(root); err != nil || len(entries) != 1 {
		t.Fatalf("%d files beside the document, error %v", len(entries), err)
	}
	if d.dirty() || !d.hasBOM {
		t.Fatalf("after the save: dirty = %t, mark = %t", d.dirty(), d.hasBOM)
	}
	// GBK does not: the choice is undone and the file stays UTF-16.
	h.app.saveWithEncoding(p, d, "gbk")
	h.settle()
	if after, err := os.ReadFile(path); err != nil || !bytes.Equal(after, got) {
		t.Fatalf("a refused encoding changed the file: error %v", err)
	}
	if d.encodingChanged || !isUTF16(d.encoding) {
		t.Fatalf("the refused choice was kept: encoding %q", d.encoding)
	}
	// Plain UTF-8 is the text itself, and the document keeps nothing of the file then.
	h.app.saveWithEncoding(p, d, "utf-8")
	h.settle()
	if after, err := os.ReadFile(path); err != nil || string(after) != text {
		t.Fatalf("saved %d bytes in UTF-8, want %d, error %v", len(after), len(text), err)
	}
	if d.diskBytes != nil || d.needsCodec() {
		t.Fatalf("a plain UTF-8 document keeps %d bytes of its file", len(d.diskBytes))
	}
	h.app.insertForTest(d, "plain\n")
	h.app.saveDocument(p, d.id)
	h.settle()
	if after, err := os.ReadFile(path); err != nil || string(after) != text+"plain\n" {
		t.Fatalf("the save after it: %d bytes, error %v", len(after), err)
	}
}

// A large file reopens in the encoding the user names: one Core does not detect, and UTF-16
// without a byte order mark.
func TestLargeDocumentReopensInAChosenEncoding(t *testing.T) {
	cases := []struct{ encoding, sample string }{
		{"shift-jis", "これは日本語のログの一行です"},
		{"big5", "這是一行繁體中文的日誌內容"},
		{"gb18030", "这是一行简体中文 😀 的日志"},
		{"euc-kr", "이것은 한국어 로그의 한 줄입니다"},
		{"windows-1251", "Это строка журнала на русском языке"},
		{"utf-16le", "注释 naïve 😀 行"},
		{"utf-16be", "注释 naïve 😀 行"},
	}
	for _, c := range cases {
		t.Run(c.encoding, func(t *testing.T) {
			text := encodedLargeText(c.sample)
			h := newHarness(t, &testKernel{Client: core.NewClient()})
			root, path := writeEncodedLarge(t, "notes.txt", encodeWhole(t, text, c.encoding, false))
			h.open(root)
			h.app.searchPreferences.MaxFileBytes = largeTestBudget
			h.app.openFile(h.app.project, path)
			h.settle()
			d := h.app.project.docs.byPath(path)
			if d == nil {
				// What Core finds no encoding for is not shown as text, and the user then has
				// no document to reopen: the same as for a file of any other size, which is
				// held to here. Reading and writing in the encoding is still held to Core's.
				disk := encodeWhole(t, text, c.encoding, false)
				if _, err := readDocumentEncodedLimit(context.Background(), core.NewClient(), func(context.Context, string, int64) ([]byte, error) {
					return disk, nil
				}, path, int64(len(disk))); err == nil {
					t.Fatal("Core detects the encoding of the file read whole, and not of the large document")
				}
				read, err := decodeLargeDocument(context.Background(), core.NewClient(), path, largeDocumentMaxBytes, c.encoding)
				if err != nil || read.lossy || !read.content.Snapshot().EqualBytes([]byte(text)) {
					t.Fatalf("decoded as %q: lossy = %t, error %v", read.encoding, read.lossy, err)
				}
				var out bytes.Buffer
				encoded := &encodedRope{ctx: context.Background(), kernel: core.NewClient(), text: read.content.Snapshot(), encoding: read.encoding}
				if _, err := encoded.WriteTo(&out); err != nil || !bytes.Equal(out.Bytes(), disk) {
					t.Fatalf("encoded %d bytes, want %d, error %v", out.Len(), len(disk), err)
				}
				if identity := largeIdentityOf(read.disk); identity == nil || *identity != *encoded.written {
					t.Fatal("the bytes written are not the bytes read by their identity")
				}
				return
			}
			h.app.reopenWithEncoding(h.app.project, d, c.encoding)
			h.settle()
			if !d.view.TextSnapshot().EqualBytes([]byte(text)) {
				t.Fatalf("reopened as %q, the document does not hold the file's text (%q)", d.encoding, h.app.notice)
			}
			if !d.large || d.dirty() || d.encodingID() != c.encoding {
				t.Fatalf("large = %t, dirty = %t, encoding %q", d.large, d.dirty(), d.encoding)
			}
			h.app.insertForTest(d, "\n"+c.sample)
			h.app.saveDocument(h.app.project, d.id)
			h.settle()
			got, err := os.ReadFile(path)
			if want := encodeWhole(t, text+"\n"+c.sample, c.encoding, false); err != nil || !bytes.Equal(got, want) {
				t.Fatalf("saved %d bytes, want %d, error %v (%q)", len(got), len(want), err, h.app.notice)
			}
		})
	}
}

// A large file that is not text in any encoding is still refused as not text, so that it opens
// in the hex viewer.
func TestLargeBinaryFileIsNotOpenedAsText(t *testing.T) {
	// Control characters among ASCII are not text. Every byte there is, is in no encoding: the
	// file is refused for that, as one of any other size is.
	controls := make([]byte, 3*largeSegmentBytes)
	every := make([]byte, 3*largeSegmentBytes)
	for i := range every {
		controls[i] = byte(i*7) & 0x7F
		every[i] = byte(i * 7)
	}
	_, path := writeEncodedLarge(t, "data.bin", controls)
	if _, err := openLargeDocument(context.Background(), core.NewClient(), path, largeDocumentMaxBytes); !errors.Is(err, errNotText) {
		t.Fatalf("error %v, want %v", err, errNotText)
	}
	_, other := writeEncodedLarge(t, "data.bin", every)
	_, want := readDocumentEncodedLimit(context.Background(), core.NewClient(), func(context.Context, string, int64) ([]byte, error) {
		return every, nil
	}, other, int64(len(every)))
	if _, err := openLargeDocument(context.Background(), core.NewClient(), other, largeDocumentMaxBytes); want == nil || !errors.Is(err, want) {
		t.Fatalf("error %v, and of the file read whole %v", err, want)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := openLargeDocument(ctx, core.NewClient(), path, largeDocumentMaxBytes); !errors.Is(err, context.Canceled) {
		t.Fatalf("a cancelled read: %v", err)
	}
}

// segmentEnd cuts where a line ends: after the byte 0x0A, and in UTF-16 after the unit 0x000A
// at an even offset, in either byte order.
func TestSegmentEndIsWhereALineEnds(t *testing.T) {
	cases := []struct {
		name, encoding string
		data           []byte
		want           int
	}{
		{"ascii", "gbk", []byte("ab\ncd\nef"), 6},
		{"no line break", "gbk", []byte("abcdef"), 0},
		{"not detected yet", "", []byte("ab\ncd"), 3},
		{"utf-16le", "utf-16le", []byte{'a', 0, '\n', 0, 'b', 0}, 4},
		{"utf-16be", "utf-16be", []byte{0, 'a', 0, '\n', 0, 'b'}, 4},
		// U+0A0A is no line break, and the bytes 0A 00 across two units are none either.
		{"utf-16 unit 0x0A0A", "utf-16le", []byte{'a', 0, 0x0A, 0x0A, 'b', 0}, 0},
		{"utf-16 across units", "utf-16le", []byte{0x41, 0x0A, 0x00, 0x41, 'b', 0}, 0},
		{"utf-16 not detected yet", "", []byte{'a', 0, '\n', 0, 'b', 0, 'c'}, 4},
	}
	for _, c := range cases {
		if got := segmentEnd(c.data, c.encoding); got != c.want {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
	}
}
