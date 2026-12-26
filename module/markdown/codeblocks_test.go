package main

import (
	"testing"
)

func TestScanFenceBlocksHandlesBackticksTildesQuotesCRLFAndUnclosed(t *testing.T) {
	src := "```go title=demo\r\nfmt.Println(\"中文🙂\")\r\n```\r\n\r\n> ~~~python\n> print(1)\n> ~~~\n\n```sh\necho unclosed\n"
	blocks := scanFenceBlocks(src)
	if len(blocks) != 3 {
		t.Fatalf("got %d fence blocks, want 3", len(blocks))
	}
	if blocks[0].Lang != "go" || blocks[0].Line != 1 {
		t.Fatalf("block[0] = %+v, want lang=go line=1", blocks[0])
	}
	if blocks[1].Lang != "python" || blocks[1].Line != 5 {
		t.Fatalf("block[1] = %+v, want lang=python line=5", blocks[1])
	}
	if blocks[2].Lang != "sh" || blocks[2].End != len(src) {
		t.Fatalf("block[2] = %+v, want unclosed block ending at EOF", blocks[2])
	}
}

func TestCodeBlockIndexingIsolatesIdenticalBlocks(t *testing.T) {
	dir := t.TempDir()
	store, err := loadSettingsStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	w := &previewWindow{
		m:         &module{settings: store},
		rawSource: "```go\nx := 1\n```\n\n```go\nx := 1\n```\n\n```\n```\n",
		version:   1,
	}
	w.rebuildDocument()
	if len(w.code.blocks) != 3 {
		t.Fatalf("got %d indexed code blocks, want 3", len(w.code.blocks))
	}
	b0, b1, b2 := w.code.blocks[0], w.code.blocks[1], w.code.blocks[2]
	if b0.key == b1.key {
		t.Fatalf("identical code blocks should have distinct keys: %+v vs %+v", b0.key, b1.key)
	}
	if b2.language != "" || b2.text != "" {
		t.Fatalf("empty unnamed code block = %+v, want empty language and text", b2)
	}
	// Folding middle block leaves first and third blocks untouched.
	w.code.options = map[codeBlockKey]codeBlockOptions{b1.key: {folded: true, numbers: true}}
	if w.codeOptions(b0.key).folded || !w.codeOptions(b1.key).folded || w.codeOptions(b2.key).folded {
		t.Fatalf("middle block fold leaked into neighbors")
	}
}

func TestSettingsStoreRoundTrip(t *testing.T) {
	dir := t.TempDir()
	store, err := loadSettingsStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.update(func(s *moduleSettings) {
		s.CodeLineNumbersByDefault = true
		s.DisableCodeWrapByDefault = true
	}); err != nil {
		t.Fatal(err)
	}
	reloaded, err := loadSettingsStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	got := reloaded.get()
	if !got.CodeLineNumbersByDefault || !got.DisableCodeWrapByDefault {
		t.Fatalf("reloaded settings = %+v, want both true", got)
	}
}
