package documentio

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/rope"
)

// The editor's rope is what a large document saves from and is compared with.
var (
	_ Text     = rope.Rope{}
	_ Baseline = rope.Rope{}
)

// streamContent is size bytes of numbered lines, so that any two parts of it differ.
func streamContent(size int) []byte {
	var b bytes.Buffer
	for i := 0; b.Len() < size; i++ {
		b.WriteString("line ")
		b.WriteString(strings.Repeat("0", i%7))
		b.WriteString(string(rune('a' + i%26)))
		b.WriteString(" of the stream\n")
	}
	return b.Bytes()[:size]
}

func writeStreamFile(t *testing.T, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestReadStreamGivesTheFileInOrderedParts(t *testing.T) {
	for _, size := range []int{0, 1, 511, StreamPart - 1, StreamPart, StreamPart + 1, 3*StreamPart + 17} {
		want := streamContent(size)
		path := writeStreamFile(t, want)
		var got bytes.Buffer
		largest := 0
		read, err := ReadStream(context.Background(), path, int64(size), func(part []byte) error {
			largest = max(largest, len(part))
			got.Write(part)
			return nil
		})
		if err != nil || read != int64(size) || !bytes.Equal(got.Bytes(), want) {
			t.Fatalf("size %d: read %d, err %v, equal %t", size, read, err, bytes.Equal(got.Bytes(), want))
		}
		if largest > StreamPart {
			t.Fatalf("size %d: a part of %d bytes", size, largest)
		}
	}
}

func TestReadStreamRefusesAFileOverItsLimit(t *testing.T) {
	path := writeStreamFile(t, streamContent(4096))
	called := false
	_, err := ReadStream(context.Background(), path, 4095, func([]byte) error { called = true; return nil })
	if !errors.Is(err, ErrTooLarge) || called {
		t.Fatalf("err %v, part called %t", err, called)
	}
	if _, err = ReadStream(context.Background(), path, -1, func([]byte) error { return nil }); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("negative limit: %v", err)
	}
}

func TestReadStreamRefusesAFileThatGrowsPastItsLimit(t *testing.T) {
	path := writeStreamFile(t, streamContent(2*StreamPart))
	grown := false
	_, err := ReadStream(context.Background(), path, 2*StreamPart, func([]byte) error {
		if grown {
			return nil
		}
		grown = true
		file, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
		if err != nil {
			return err
		}
		if _, err = file.Write(streamContent(StreamPart)); err != nil {
			return errors.Join(err, file.Close())
		}
		return file.Close()
	})
	if !errors.Is(err, ErrTooLarge) {
		t.Fatalf("err %v", err)
	}
}

func TestReadStreamStopsWhenCancelledOrRefused(t *testing.T) {
	path := writeStreamFile(t, streamContent(3*StreamPart))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	parts := 0
	_, err := ReadStream(ctx, path, 3*StreamPart, func([]byte) error {
		parts++
		cancel()
		return nil
	})
	if !errors.Is(err, context.Canceled) || parts != 1 {
		t.Fatalf("cancelled: err %v after %d parts", err, parts)
	}
	refused := errors.New("not text")
	parts = 0
	_, err = ReadStream(context.Background(), path, 3*StreamPart, func([]byte) error {
		parts++
		return refused
	})
	if !errors.Is(err, refused) || parts != 1 {
		t.Fatalf("refused: err %v after %d parts", err, parts)
	}
}

func TestReadStreamRefusesWhatIsNotARegularFile(t *testing.T) {
	dir := t.TempDir()
	if _, err := ReadStream(context.Background(), dir, 1<<20, func([]byte) error { return nil }); !errors.Is(err, ErrNotRegular) {
		t.Fatalf("directory: %v", err)
	}
	if _, err := ReadStream(context.Background(), filepath.Join(dir, "missing"), 1<<20, func([]byte) error { return nil }); !os.IsNotExist(err) {
		t.Fatalf("missing: %v", err)
	}
}

func TestBytesEqualReader(t *testing.T) {
	data := streamContent(2*streamBuffer + 99)
	changed := bytes.Clone(data)
	changed[len(changed)-1] ^= 1
	cases := []struct {
		name string
		src  []byte
		want bool
	}{
		{"same", data, true},
		{"shorter", data[:len(data)-1], false},
		{"longer", append(bytes.Clone(data), 'x'), false},
		{"changed", changed, false},
		{"empty", nil, false},
	}
	for _, c := range cases {
		got, err := Bytes(data).EqualReader(bytes.NewReader(c.src))
		if err != nil || got != c.want {
			t.Fatalf("%s: %t, %v", c.name, got, err)
		}
	}
	if got, err := Bytes(nil).EqualReader(bytes.NewReader(nil)); err != nil || !got {
		t.Fatalf("empty and empty: %t, %v", got, err)
	}
	if got, err := Bytes(nil).EqualReader(bytes.NewReader([]byte("x"))); err != nil || got {
		t.Fatalf("empty and one byte: %t, %v", got, err)
	}
}

func TestGuardedTextWriteSavesARopeOverItsBaseline(t *testing.T) {
	original := streamContent(3*StreamPart + 5)
	path := writeStreamFile(t, original)
	if err := os.Chmod(path, 0o640); err != nil {
		t.Fatal(err)
	}
	baseline := rope.New(original)
	edited := baseline.Insert(len(original)/2, []byte("an edit in the middle\n"))
	if err := WriteGuardedText(path, edited, baseline, nil, 8*StreamPart); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil || !edited.EqualBytes(got) {
		t.Fatalf("saved %d bytes, want %d, err %v", len(got), edited.Len(), err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o640 {
		t.Fatalf("mode %v", info.Mode().Perm())
	}
	// The next save is compared with the text just written.
	if err = WriteGuardedText(path, baseline, edited, nil, 8*StreamPart); err != nil {
		t.Fatal(err)
	}
	if got, err = os.ReadFile(path); err != nil || !bytes.Equal(got, original) {
		t.Fatalf("second save: equal %t, err %v", bytes.Equal(got, original), err)
	}
}

func TestGuardedTextWriteRejectsAChangeOfOneByte(t *testing.T) {
	original := streamContent(2*StreamPart + 5)
	disk := bytes.Clone(original)
	// The same length as the baseline, so only reading the file can tell them apart.
	disk[len(disk)-3] ^= 1
	path := writeStreamFile(t, disk)
	err := WriteGuardedText(path, rope.New([]byte("local")), rope.New(original), nil, 8*StreamPart)
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("err %v; want conflict", err)
	}
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, disk) {
		t.Fatalf("file changed by a refused save: err %v", err)
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(entries) != 1 {
		t.Fatalf("a refused save left %d entries, err %v", len(entries), err)
	}
}

func TestGuardedTextWriteEnforcesItsLimit(t *testing.T) {
	original := streamContent(4096)
	path := writeStreamFile(t, original)
	baseline := rope.New(original)
	if err := WriteGuardedText(path, baseline, baseline, nil, 4095); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("file over limit: %v", err)
	}
	longer := baseline.Insert(0, []byte("x"))
	if err := WriteGuardedText(path, longer, baseline, nil, 4096); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("text over limit: %v", err)
	}
	if err := WriteGuardedText(path, baseline, baseline, nil, -1); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("negative limit: %v", err)
	}
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, original) {
		t.Fatalf("file changed by a refused save: err %v", err)
	}
}

func TestWriteMissingTextCreatesFromARope(t *testing.T) {
	path := filepath.Join(t.TempDir(), "restored", "file")
	text := rope.New(streamContent(StreamPart + 9))
	if err := WriteMissingText(path, text, 2*StreamPart); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil || !text.EqualBytes(got) {
		t.Fatalf("created %d bytes, err %v", len(got), err)
	}
	if err = WriteMissingText(path, text, 2*StreamPart); !errors.Is(err, ErrConflict) {
		t.Fatalf("existing file: %v", err)
	}
	if err = WriteMissingText(filepath.Join(t.TempDir(), "file"), text, StreamPart); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("over limit: %v", err)
	}
}
