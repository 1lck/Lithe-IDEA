package workbench

import (
	"bytes"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

// attachmentPNG is a PNG of width by height pixels.
func attachmentPNG(t *testing.T, width, height int) []byte {
	t.Helper()
	picture := image.NewNRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		for x := range width {
			picture.Set(x, y, color.NRGBA{R: uint8(x), G: uint8(y), B: 200, A: 255})
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, picture); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// projectFiles writes each name, with some text, in the root of the project h opened, and
// answers their paths.
func projectFiles(t *testing.T, h *harness, names ...string) []string {
	t.Helper()
	paths := make([]string, len(names))
	for at, name := range names {
		paths[at] = filepath.Join(h.app.project.root, name)
		if err := os.MkdirAll(filepath.Dir(paths[at]), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(paths[at], []byte("text of "+name), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return paths
}

// focusPrompt clicks into the prompt field of the conversation shown.
func (h *harness) focusPrompt() {
	h.t.Helper()
	h.click(center(h.pageHit("Prompt").Bounds))
	h.settle()
}

// pastePrompt pastes into the focused prompt field and paints what it did.
func (h *harness) pastePrompt() {
	h.t.Helper()
	if handled, err := h.driver.ShortcutChord(primaryModifier(), 'v'); err != nil || !handled {
		h.t.Fatalf("paste: handled=%v err=%v", handled, err)
	}
	h.settle()
}

// promptAttachments is the attachments of each agents.prompt Core got.
func promptAttachments(t *testing.T, kernel *agentCore) [][]string {
	t.Helper()
	var sent [][]string
	for _, args := range kernel.sent("agents.prompt") {
		var prompt struct {
			Text        string              `json:"text"`
			Attachments []map[string]string `json:"attachments"`
		}
		if err := json.Unmarshal(args, &prompt); err != nil {
			t.Fatal(err)
		}
		var paths []string
		for _, attachment := range prompt.Attachments {
			paths = append(paths, attachment["path"])
		}
		sent = append(sent, paths)
	}
	return sent
}

// Each path is attached once, and the ones past the most a prompt carries are counted, not
// attached.
func TestAgentAttachKeepsEachPathOnceUpToTheLimit(t *testing.T) {
	conversation := sampleAgentConversation()
	if left := conversation.attach("/w/a.go", "", "/w/b.go", "/w/a.go"); left != 0 {
		t.Fatalf("left = %d, want 0", left)
	}
	if !slices.Equal(conversation.attachments, []string{"/w/a.go", "/w/b.go"}) {
		t.Fatalf("attachments = %q, want a.go and b.go once each, in order", conversation.attachments)
	}
	var more []string
	for at := range agentAttachmentLimit {
		more = append(more, "/w/more-"+strconv.Itoa(at))
	}
	if left := conversation.attach(more...); left != 2 {
		t.Fatalf("left = %d, want the 2 that did not fit", left)
	}
	if len(conversation.attachments) != agentAttachmentLimit {
		t.Fatalf("%d attachments, want %d", len(conversation.attachments), agentAttachmentLimit)
	}
	conversation.detach("/w/a.go")
	if slices.Contains(conversation.attachments, "/w/a.go") || len(conversation.attachments) != agentAttachmentLimit-1 {
		t.Fatalf("detach left %q", conversation.attachments)
	}
}

// The + button inserts picked files into the prompt in picker order. Closing
// the picker without a pick leaves the draft unchanged.
func TestAgentAttachButtonAttachesThePickedFiles(t *testing.T) {
	conversation := sampleAgentConversation()
	h, _ := showComposer(t, conversation)
	picked := projectFiles(t, h, "notes.md", filepath.Join("src", "cart.go"))

	if err := h.driver.QueueOpenFiles(picked, nil); err != nil {
		t.Fatal(err)
	}
	h.click(center(h.pageHit("Attach files").Bounds))
	h.settleUntil("the picked files to be attached", func() bool { return len(conversation.attachments) == 2 })
	if !slices.Equal(conversation.attachments, picked) {
		t.Fatalf("attachments = %q, want %q", conversation.attachments, picked)
	}
	options, asked := h.driver.LastOpenFilesRequest()
	if !asked || !options.AllowMultiple || options.Title != "Attach to Prompt" {
		t.Fatalf("the picker was asked %v with %+v, want several files titled Attach to Prompt", asked, options)
	}
	h.await("picked file references", func() bool { return conversation.prompt == "@notes.md @cart.go " && !conversation.composer.loading })

	if err := h.driver.QueueOpenFiles(nil, app.ErrCanceled); err != nil {
		t.Fatal(err)
	}
	h.click(center(h.pageHit("Attach files").Bounds))
	if len(conversation.attachments) != 2 || len(h.app.notifications.list) != 0 {
		t.Fatalf("a closed picker: attachments %q, notifications %d", conversation.attachments, len(h.app.notifications.list))
	}

	conversation.prompt = "@cart.go "
	h.redraw()
	h.await("removed file reference", func() bool { return len(conversation.attachments) == 1 })
	if !slices.Equal(conversation.attachments, picked[1:]) {
		t.Fatalf("after removing notes.md the attachments are %q", conversation.attachments)
	}
}

// Files dragged over the conversation light up the prompt card, and dropped they are attached.
func TestAgentDroppedFilesAreAttached(t *testing.T) {
	conversation := sampleAgentConversation()
	h := showAgentConversation(t, conversation)
	dropped := projectFiles(t, h, "plan.md", "shot.png")
	at := center(h.pageHit("Prompt").Bounds)

	if _, err := h.driver.Drop(gfx.FileDropEvent{Phase: gfx.FileDropOver, X: at.X, Y: at.Y}); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if !conversation.drop.Over() {
		t.Fatal("files dragged over the conversation are not shown as droppable")
	}
	accepted, err := h.driver.Drop(gfx.FileDropEvent{Phase: gfx.FileDropDrop, X: at.X, Y: at.Y, Paths: dropped})
	if err != nil || !accepted {
		t.Fatalf("drop: accepted=%v err=%v", accepted, err)
	}
	h.settle()
	if !slices.Equal(conversation.attachments, dropped) {
		t.Fatalf("attachments = %q, want the dropped %q", conversation.attachments, dropped)
	}
	if conversation.drop.Over() {
		t.Fatal("the prompt card still shows a drag after the drop")
	}
}

// A paste of the files a file manager copied attaches them instead of typing their names, and a
// paste of text types the text.
func TestAgentPasteAttachesCopiedFilesAndTypesText(t *testing.T) {
	conversation := sampleAgentConversation()
	h, _ := showComposer(t, conversation)
	copied := projectFiles(t, h, "report.txt", "chart.png")
	h.focusPrompt()

	h.driver.SetClipboardFiles(copied)
	h.pastePrompt()
	h.await("copied file references", func() bool { return conversation.prompt == "@report.txt @chart.png " })
	if !slices.Equal(conversation.attachments, copied) {
		t.Fatalf("a paste of copied files: prompt %q, attachments %q", conversation.prompt, conversation.attachments)
	}

	h.driver.SetClipboard("why is the total off by a cent?")
	h.pastePrompt()
	if conversation.prompt != "@report.txt @chart.png why is the total off by a cent?" || len(conversation.attachments) != 2 {
		t.Fatalf("a paste of text: prompt %q, attachments %q", conversation.prompt, conversation.attachments)
	}
}

// A paste of a picture with no file saves it as a private PNG in the cache folder and attaches
// that file, named as a pasted picture; the prompt waits for the save before it can be sent.
func TestAgentPastedPictureIsSavedAndAttached(t *testing.T) {
	conversation := sampleAgentConversation()
	conversation.prompt = "what is wrong in this screenshot?"
	h := showAgentConversation(t, conversation)
	folder := t.TempDir()
	h.app.pasteDirectory = func() (string, error) { return folder, nil }
	picture := attachmentPNG(t, 120, 80)
	if err := h.driver.SetClipboardImage(picture); err != nil {
		t.Fatal(err)
	}
	h.focusPrompt()

	if handled, err := h.driver.ShortcutChord(primaryModifier(), 'v'); err != nil || !handled {
		t.Fatalf("paste: handled=%v err=%v", handled, err)
	}
	if conversation.pasting == 1 && conversation.canSendPrompt() {
		t.Fatal("the prompt can be sent while its picture is still being saved")
	}
	h.settleUntil("the pasted picture to be attached", func() bool {
		return len(conversation.attachments) == 1 && len(conversation.composer.pendingFiles) == 0
	})
	saved := conversation.attachments[0]
	if filepath.Dir(saved) != folder || !strings.HasPrefix(filepath.Base(saved), "paste-") {
		t.Fatalf("the picture was saved at %q, want a paste- file in the cache folder", saved)
	}
	if data, err := os.ReadFile(saved); err != nil || !bytes.Equal(data, picture) {
		t.Fatalf("saved %d bytes, %v; want the clipboard's picture", len(data), err)
	}
	if conversation.prompt != "what is wrong in this screenshot?" || !conversation.canSendPrompt() {
		t.Fatalf("after the paste: prompt %q, can send %v", conversation.prompt, conversation.canSendPrompt())
	}
	h.settleUntil("the picture's thumbnail", func() bool {
		preview := h.app.agentsView.thumbs.byPath[saved]
		return preview != nil && preview.kind == agentThumbImage && preview.bitmap.Pix != nil
	})
}

// A picture too large for the clipboard to hand over, or a clipboard that cannot be read, takes
// the paste and says why; a clipboard with no picture leaves the paste to the field.
func TestAgentPictureThatCannotBePastedSaysWhy(t *testing.T) {
	tests := []struct {
		name    string
		err     error
		taken   bool
		message string
	}{
		{"no picture", app.ErrNoImage, false, ""},
		{"unsupported", app.ErrUnsupported, false, ""},
		{"too large", app.ErrTooLarge, true, "The picture on the clipboard is too large to paste. Save it as a file and attach the file instead."},
		{"unreadable", errors.New("pasteboard busy"), true, "Could not paste the picture: pasteboard busy"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			conversation := sampleAgentConversation()
			h := showAgentConversation(t, conversation)
			h.app.clipboardImage = func() ([]byte, error) { return nil, test.err }
			if got := h.app.pasteIntoPrompt(conversation, ""); got != test.taken {
				t.Fatalf("taken = %v, want %v", got, test.taken)
			}
			h.settle()
			if len(conversation.attachments) != 0 || conversation.pasting != 0 {
				t.Fatalf("attachments %q, pasting %d", conversation.attachments, conversation.pasting)
			}
			if test.message == "" && len(h.app.notifications.list) != 0 || test.message != "" && !h.notified(test.message) {
				t.Fatalf("notifications %d, want %q", len(h.app.notifications.list), test.message)
			}
		})
	}
}

// A prompt of attachments only is sent with each path, shows them in the user's card, and when
// Core refuses it the attachments go back to the prompt field.
func TestAgentPromptSendsItsAttachmentsAndARefusedOneGivesThemBack(t *testing.T) {
	conversation := sampleAgentConversation()
	h, fake := showComposer(t, conversation)
	kernel := &fake.agentCore
	kernel.mu.Lock()
	kernel.answers = map[string]string{"agents.prompt": `{"turn":1}`}
	kernel.mu.Unlock()
	attached := projectFiles(t, h, "order.json")
	conversation.attach(attached...)
	h.redraw()
	h.await("attachment classification before send", conversation.canSendPrompt)

	h.click(center(h.pageHit("Send").Bounds))
	h.settleUntil("the prompt to reach Core", func() bool { return !conversation.busy })
	if sent := promptAttachments(t, kernel); len(sent) != 1 || !slices.Equal(sent[0], attached) {
		t.Fatalf("Core got attachments %q, want %q", sent, attached)
	}
	entries := conversation.transcript.Entries
	if len(entries) != 1 || entries[0].Kind != agents.EntryUser || !slices.Equal(entries[0].Attachments, attached) {
		t.Fatalf("entries = %+v, want the prompt with its attachment", entries)
	}
	if len(conversation.attachments) != 0 {
		t.Fatalf("the sent attachments stayed in the prompt field: %q", conversation.attachments)
	}
	h.await("sent file link", func() bool {
		_, ok := h.findPageHit("@order.json")
		return ok
	})

	kernel.mu.Lock()
	kernel.failures = map[string]error{"agents.prompt": errors.New("session closed")}
	kernel.mu.Unlock()
	// A real send is confirmed by the projected user row before another send.
	var confirmed agents.ProjectionBatch
	encoded, err := json.Marshal(map[string]any{"Pages": []any{map[string]any{"reset": true, "revision": 1, "rows": []agents.Entry{{Kind: agents.EntryUser, Serial: 1, Turn: 1, Text: entries[0].Text, Attachments: attached}}}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(encoded, &confirmed); err != nil {
		t.Fatal(err)
	}
	conversation.transcript.Install(confirmed)
	fixtureEvent(conversation.transcript, agents.Event{Kind: "turnEnded", Turn: 1, Reason: "completed"})
	conversation.prompt = "and this one?"
	conversation.attach(attached...)
	h.redraw()
	h.await("restored file mention before send", conversation.canSendPrompt)
	restore := conversation.prompt
	h.click(center(h.pageHit("Send").Bounds))
	h.settleUntil("Core to refuse the prompt", func() bool { return !conversation.busy })
	if conversation.prompt != strings.TrimSpace(restore) || !slices.Equal(conversation.attachments, attached) {
		t.Fatalf("after the refusal: prompt %q, attachments %q", conversation.prompt, conversation.attachments)
	}
	if got := len(conversation.transcript.Entries); got != 1 {
		t.Fatalf("%d entries, want the refused prompt taken back", got)
	}
}

// A chip names a pasted picture as such, a file in the project by its path there and any other
// file by its name.
func TestAgentAttachmentNameSaysWhereTheFileIs(t *testing.T) {
	root, folder := t.TempDir(), t.TempDir()
	a := &App{pasteDirectory: func() (string, error) { return folder, nil }}
	p := &project{root: root}
	for path, want := range map[string]string{
		filepath.Join(folder, "paste-1.png"):        "Pasted image",
		filepath.Join(folder, "kept.png"):           "@kept.png",
		filepath.Join(root, "src", "cart.go"):       "@src/cart.go",
		filepath.Join(t.TempDir(), "elsewhere.txt"): "@elsewhere.txt",
	} {
		if got := a.agentAttachmentName(i18n.English, p, path); got != want {
			t.Errorf("agentAttachmentName(%q) = %q, want %q", path, got, want)
		}
	}
}

// What a chip shows of a path: a folder, a picture with its square thumbnail, a picture that
// does not decode without one, any other file, or nothing there.
func TestReadAgentThumbTellsWhatAPathIs(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, data []byte) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	wide := write("wide.png", attachmentPNG(t, 300, 100))
	broken := write("broken.png", append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 32)...))
	text := write("notes.txt", []byte("plain words"))

	if kind, bitmap := readAgentThumb(wide, 7); kind != agentThumbImage || bitmap.Width != min(agentThumbEdge, 100) || bitmap.Height != min(agentThumbEdge, 100) || bitmap.ID != 7 {
		t.Fatalf("a wide picture: kind %v, %dx%d id %d; want a bounded square without upscaling", kind, bitmap.Width, bitmap.Height, bitmap.ID)
	}
	for path, want := range map[string]agentThumbKind{
		broken:                         agentThumbImage,
		text:                           agentThumbFile,
		dir:                            agentThumbFolder,
		filepath.Join(dir, "gone.txt"): agentThumbMissing,
	} {
		if kind, bitmap := readAgentThumb(path, 1); kind != want || bitmap.Pix != nil {
			t.Errorf("readAgentThumb(%s) = %v with pixels %v, want %v without", filepath.Base(path), kind, bitmap.Pix != nil, want)
		}
	}
}
