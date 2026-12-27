package sessions

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestReadLines(t *testing.T) {
	limits := chunkLimits{chunk: 8, line: 10}
	for _, test := range []struct {
		name, text   string
		start, limit uint64
		want         string
		progress     lineProgress
	}{
		{"lines share a chunk up to the limit", "ab\ncd\nefg\n", 0, 100, `0"ab\ncd\n" 6"efg\n"`, lineProgress{10, 10, 0}},
		{"a longer line is a chunk alone", "a\n12345678\nb\n", 0, 100, `0"a\n" 2"12345678\n" 11"b\n"`, lineProgress{13, 13, 0}},
		{"a line above the limit is skipped and ends the chunk", "a\n1234567890\nb\n", 0, 100, `0"a\n" 13"b\n"`, lineProgress{15, 15, 1}},
		{"an unfinished line waits", "a\nbc", 0, 100, `0"a\n"`, lineProgress{2, 4, 0}},
		{"an unfinished long line is not counted", "a\n123456789012", 0, 100, `0"a\n"`, lineProgress{2, 14, 0}},
		{"offsets are of the file", "a\n", 40, 100, `40"a\n"`, lineProgress{42, 2, 0}},
		{"the limit cuts the pass", "a\nb\nc\n", 0, 3, `0"a\n"`, lineProgress{2, 3, 0}},
		{"nothing", "", 5, 100, ``, lineProgress{5, 0, 0}},
	} {
		var got []string
		progress, err := readLines(strings.NewReader(test.text), test.start, test.limit, limits, func(offset uint64, bytes []byte) error {
			got = append(got, fmt.Sprintf("%d%q", offset, bytes))
			return nil
		})
		if joined := strings.Join(got, " "); err != nil || joined != test.want || progress != test.progress {
			t.Errorf("%s: %s, %+v, %v", test.name, joined, progress, err)
		}
	}
	refused := errors.New("refused")
	if _, err := readLines(strings.NewReader("a\n"), 0, 100, limits, func(uint64, []byte) error { return refused }); err != refused {
		t.Fatalf("the failure of a chunk became %v", err)
	}
	// Lines longer than the read buffer.
	long := strings.Repeat("x", 200<<10) + "\n"
	count := 0
	if _, err := readLines(strings.NewReader(long+long), 0, 1<<30, defaultLimits, func(_ uint64, bytes []byte) error {
		count += len(bytes)
		return nil
	}); err != nil || count != 2*len(long) {
		t.Fatalf("read %d bytes of long lines, %v", count, err)
	}
}

func TestPlanRead(t *testing.T) {
	text := []byte(strings.Repeat("0123456789\n", 1000))
	read := uint64(len(text) - 11)
	print, err := fingerprint(bytes.NewReader(text), read)
	if err != nil {
		t.Fatal(err)
	}
	stamp := fileStamp{read, 7}
	last := &cursor{offset: read, stamp: &stamp, fingerprint: print}
	changed := func(at int) []byte {
		copied := bytes.Clone(text)
		copied[at] = 'x'
		return copied
	}
	for _, test := range []struct {
		name  string
		text  []byte
		stamp fileStamp
		last  *cursor
		want  readPlan
	}{
		{"a new file", text, stamp, nil, readFromStart},
		{"the same stamp", text, stamp, last, readNothing},
		{"an unfinished pass", text, stamp, &cursor{offset: read, fingerprint: print}, readAppended},
		{"a longer file", text, fileStamp{uint64(len(text)), 8}, last, readAppended},
		{"a shorter file", text, fileStamp{read - 1, 8}, last, readFromStart},
		{"another start", changed(3), fileStamp{uint64(len(text)), 8}, last, readFromStart},
		{"other last lines", changed(int(read) - 3), fileStamp{uint64(len(text)), 8}, last, readFromStart},
	} {
		if got, err := planRead(bytes.NewReader(test.text), test.stamp, test.last); err != nil || got != test.want {
			t.Errorf("%s: plan %v, %v", test.name, got, err)
		}
	}
}
