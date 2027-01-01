package ui

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"

	"alma-herdr/core"
	"alma-herdr/theme"
)

// pngOf is a picture of one color.
func pngOf(t testing.TB, w, h int, c color.Color) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, c)
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func writePNG(t testing.TB, path string, w, h int, c color.Color) string {
	t.Helper()
	if err := os.WriteFile(path, pngOf(t, w, h, c), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// openPictures is a finished conversation: the user sent sent.png, a tool gave
// back two pictures, and the reply mentions reply.png and one that is not there.
func openPictures(t *testing.T) (a *App, sess *headless.Session, dir string) {
	t.Helper()
	dir = t.TempDir()
	sent, reply := writePNG(t, filepath.Join(dir, "sent.png"), 300, 100, color.White), writePNG(t, filepath.Join(dir, "reply.png"), 3000, 600, color.Black)
	var images []core.ChatImage
	for range 2 {
		images = append(images, core.ChatImage{URL: "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngOf(t, 800, 800, color.Black))})
	}
	images[1].URL = "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngOf(t, 100, 50, color.White))
	at := time.Now().Add(-time.Hour)
	store := NewDemoStore()
	const id = "s-omp-hosts"
	store.chats[id] = []core.ChatItem{
		{ID: "u", Kind: core.ItemUser, Time: at, Text: `"` + sent + `" look at this`},
		{ID: "t", Kind: core.ItemTool, Time: at.Add(time.Second), Tool: &core.ToolCall{ID: "shot", Name: "Screenshot", Done: true, ResultImages: images}},
		{ID: "a", Kind: core.ItemAssistant, Time: at.Add(2 * time.Second), Text: "Drawn to `" + reply + "`, not " + filepath.Join(dir, "gone.png")},
	}
	a, sess = openTestSession(t, Options{Mode: theme.ModeLight, Backend: store, Height: 1400})
	click(t, sess, "Hosts list refactor")
	await(t, sess, "the pictures", func() bool {
		shown := a.pane(id).shown
		return len(shown) == 4 && !hasHit(sess, "Open gone.png") && !slices.ContainsFunc(shown, func(pic shownPicture) bool { return a.pictures[pic.key].bitmap == nil })
	})
	return a, sess, dir
}

// Markdown images and HTML <img> tags in a reply show as pictures, resolved
// against the session's directory; HTML inside a code fence stays code.
func TestMarkdownAndHTMLImagesShowInReply(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	mark := writePNG(t, filepath.Join(dir, "sub", "mark.png"), 120, 80, color.RGBA{R: 255, A: 255})
	htmlImg := writePNG(t, filepath.Join(dir, "sub", "html.png"), 120, 80, color.RGBA{G: 255, A: 255})
	inline := writePNG(t, filepath.Join(dir, "sub", "inline.png"), 120, 80, color.RGBA{B: 255, A: 255})
	code := writePNG(t, filepath.Join(dir, "sub", "code.png"), 120, 80, color.White)

	store := NewDemoStore()
	const id = "s-omp-hosts"
	for i := range store.sessions {
		if store.sessions[i].ID == id {
			store.sessions[i].Cwd = dir
		}
	}
	at := time.Now().Add(-time.Minute)
	store.chats[id] = []core.ChatItem{
		{ID: "u", Kind: core.ItemUser, Time: at, Text: "show the images"},
		{ID: "a", Kind: core.ItemAssistant, Time: at.Add(time.Second), Text: "Markdown:\n\n![Markdown image](sub/mark.png)\n\n" +
			"HTML:\n\n<img src=\"sub/html.png\" alt=\"HTML image\" width=\"60\">\n\n" +
			"Inline <img src=\"sub/inline.png\" alt=\"Inline image\"> here.\n\n" +
			"```html\n<img src=\"sub/code.png\" alt=\"Code image\">\n```"},
	}
	a, sess := openTestSession(t, Options{Mode: theme.ModeLight, Backend: store, Height: 1400})
	click(t, sess, "Hosts list refactor")
	await(t, sess, "the images of the reply", func() bool {
		for _, key := range []string{"md:" + mark, "md:" + htmlImg + "#w=60", "md:" + inline} {
			pic := a.pictures[key]
			if pic == nil || pic.bitmap == nil {
				return false
			}
		}
		return true
	})
	if pic := a.pictures["md:"+htmlImg+"#w=60"]; pic == nil || pic.bitmap.Width != 60 {
		t.Fatalf("HTML image width = %+v, want 60", pic)
	}
	settle(t, sess)
	if m := a.pane(id).markdown["a"]; m == nil || m.Height() < 80 {
		t.Fatalf("the reply did not lay out its images: %+v", m)
	}
	if pic := a.pictures["md:"+code]; pic != nil && pic.bitmap != nil {
		t.Fatal("an image inside a code fence must stay code")
	}
	for _, raw := range []string{`<img src="sub/html.png"`, `<img src="sub/inline.png"`, "![Markdown image]"} {
		if sess.HasText(raw) {
			t.Fatalf("raw %q shows in the chat", raw)
		}
	}
}

func pictureBounds(t *testing.T, sess *headless.Session, label string) []gfx.Rect {
	t.Helper()
	var out []gfx.Rect
	for _, hit := range sess.Snapshot().Hits {
		if !hit.Offscreen && hit.Label == label {
			out = append(out, hit.Bounds)
		}
	}
	return out
}

// The folded run has one line. Its pictures open independently of the summary.
func TestPicturesShowWithoutUnfolding(t *testing.T) {
	a, sess, _ := openPictures(t)
	tools := pictureBounds(t, sess, "Open Picture")
	head := pictureBounds(t, sess, "Screenshot")
	if len(head) != 1 || len(tools) != 2 {
		t.Fatalf("header = %v, pictures = %v", head, tools)
	}
	for _, thumb := range tools {
		if thumb.Width != 36 || thumb.Height != 22 || thumb.X < head[0].X+head[0].Width || thumb.Y < head[0].Y-1 || thumb.Y+thumb.Height > head[0].Y+head[0].Height+1 {
			t.Fatalf("picture %v should sit on the right of %v", thumb, head[0])
		}
	}
	reply := pictureBounds(t, sess, "Open reply.png")
	if len(reply) != 1 || reply[0].Width < 600 || reply[0].Width > 780 || reply[0].Height > 262 {
		t.Fatalf("picture of the reply = %v", reply)
	}
	if hasHit(sess, "Open gone.png") {
		t.Fatal("a file that is not there has a picture")
	}

	if err := sess.Click(tools[0].X+10, tools[0].Y+10); err != nil {
		t.Fatal(err)
	}
	settle(t, sess)
	if !a.Viewing() || !sess.HasText("2 / 4") || !hasHit(sess, "#2") {
		t.Fatalf("the first tool image must open among all four pictures: %q", sess.Texts())
	}
	click(t, sess, "#3")
	if !sess.HasText("3 / 4") {
		t.Fatal("the next unnamed picture was not selected")
	}
	if err := sess.Keys("escape"); err != nil {
		t.Fatal(err)
	}
	click(t, sess, "Screenshot")
	await(t, sess, "the two larger tool previews", func() bool {
		tools = pictureBounds(t, sess, "Open Picture")
		return len(tools) == 2 && tools[0].Width == 202 && tools[0].Height == 202 && tools[1].Width == 102 && tools[1].Height == 52
	})
}

// Six screenshots in two tools, followed by a picture in the final reply.
func openManyPictures(t testing.TB) (*App, *headless.Session) {
	t.Helper()
	a, backend, sess := openPaged(t, 0, 0)
	dir := t.TempDir()
	first, second := call("one", 1, "Screenshot", "", nil), call("two", 2, "Screenshot", "", nil)
	for i := 1; i <= 6; i++ {
		path := writePNG(t, filepath.Join(dir, strconv.Itoa(i)+".png"), 320, 180, color.RGBA{R: uint8(i * 30), A: 255})
		tool := first.Tool
		if i > 3 {
			tool = second.Tool
		}
		tool.ResultImages = append(tool.ResultImages, core.ChatImage{URL: path})
	}
	reply := writePNG(t, filepath.Join(dir, "result.png"), 320, 180, color.White)
	backend.items = []core.ChatItem{at("q", core.ItemUser, 0, "Compare these screens"), first, second, at("a", core.ItemAssistant, 4, "See "+reply)}
	if err := sess.WaitFor(func(app.Snapshot) bool {
		return len(a.pane("s1").shown) == 7 && hasHit(sess, "Open result.png")
	}, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	return a, sess
}

func TestSplitPicturesWithTheSameToolID(t *testing.T) {
	store := NewDemoStore()
	dir := t.TempDir()
	const left, right = "s-omp-hosts", "s-codex-settings"
	for i, id := range []string{left, right} {
		shot := call("same", 1, "Screenshot", "", nil)
		shot.Tool.ResultImages = []core.ChatImage{{URL: writePNG(t, filepath.Join(dir, id+".png"), 120+i*40, 80, color.White)}}
		store.chats[id] = []core.ChatItem{shot, at("a", core.ItemAssistant, 2, "Done")}
	}
	a, win := openTestSession(t, Options{Backend: store})
	click(t, win, "Hosts list refactor")
	dragConversation(t, win, "Settings store in Go", 1080, 390)
	dropConversation(t, win, 1080, 390)
	await(t, win, "both thumbnails", func() bool {
		for i, id := range []string{left, right} {
			pics := a.pane(id).shown
			if len(pics) != 1 || a.pictures[pics[0].key].w != float32(120+i*40) {
				return false
			}
		}
		return true
	})
	click(t, win, "Open "+left+".png")
	if !a.Viewing() || !win.HasText("1 / 1") || a.viewer.pictures[0].src != filepath.Join(dir, left+".png") {
		t.Fatal("the gallery must belong to the clicked conversation")
	}
	if err := win.Keys("escape"); err != nil {
		t.Fatal(err)
	}
	store.chats[left][0].Tool.ResultImages[0].URL = writePNG(t, filepath.Join(dir, "replacement.png"), 80, 80, color.White)
	settle(t, win)
	await(t, win, "the replacement image", func() bool {
		return hasHit(win, "Open replacement.png") && a.pictures[a.pane(left).shown[0].key].w == 80
	})
}

func TestFoldedPicturesOpenTheOverflowAndBrowseTheWholeChat(t *testing.T) {
	a, sess := openManyPictures(t)
	if !hasHit(sess, "Open 4.png") || hasHit(sess, "Open 5.png") || !hasHit(sess, "+2") {
		t.Fatalf("expected four thumbnails and +2, got %q", sess.Texts())
	}
	click(t, sess, "+2")
	if !a.Viewing() || !sess.HasText("5 / 7") || a.viewer.pictures[a.viewer.at].src != a.pane("s1").shown[4].src {
		t.Fatalf("overflow should open at the fifth picture: %q", sess.Texts())
	}
	click(t, sess, "result.png")
	if !sess.HasText("7 / 7") {
		t.Fatal("the picture after the folded group is missing")
	}
	if err := sess.Keys("right"); err != nil {
		t.Fatal(err)
	}
	if !sess.HasText("1 / 7") {
		t.Fatal("the last picture should wrap to the first")
	}
}

func BenchmarkFoldedPictures(b *testing.B) {
	_, sess := openManyPictures(b)
	b.ReportAllocs()
	for b.Loop() {
		if err := sess.Frame(); err != nil {
			b.Fatal(err)
		}
	}
}

func TestAPictureOpensLargeAmongTheOthers(t *testing.T) {
	a, sess, _ := openPictures(t)
	press := func(key string) {
		t.Helper()
		if err := sess.Keys(key); err != nil {
			t.Fatal(err)
		}
	}
	click(t, sess, "Open reply.png")
	if !a.Viewing() || !sess.HasText("4 / 4") || !sess.HasText("reply.png") {
		t.Fatalf("viewer = %+v", a.viewer)
	}
	press("right")
	if !sess.HasText("1 / 4") || !sess.HasText("sent.png") {
		t.Fatal("after the last picture comes the first")
	}
	press("left")
	click(t, sess, "Previous picture")
	if !sess.HasText("3 / 4") {
		t.Fatalf("at %d", a.viewer.at)
	}

	// Leave room to scroll up behind the viewer. A frame can request the
	// end of the chat before layout clamps it to the last visible message.
	if err := sess.Resize(1240, 600); err != nil {
		t.Fatal(err)
	}
	settle(t, sess)
	ps := a.pane("s-omp-hosts")
	wheel := gfx.ScrollEvent{X: 600, Y: 240, DeltaY: -30}
	before := ps.scroller.SettledOffset()
	if before <= 0 || !ps.scroller.Contains(wheel.X, wheel.Y) || !ps.scrollToEnd {
		t.Fatalf("expected the wheel over a scrollable chat at the end, offset %v", before)
	}
	if err := sess.Scroll(wheel); err != nil {
		t.Fatal(err)
	}
	settle(t, sess)
	if after := ps.scroller.SettledOffset(); a.viewer.scale <= 1 || after != before || !ps.scrollToEnd {
		t.Fatalf("scale = %v, offset %v → %v, following %v", a.viewer.scale, before, after, ps.scrollToEnd)
	}
	press("escape")
	if a.Viewing() || sess.HasText("3 / 4") {
		t.Fatal("Escape must close the picture")
	}
	// With the viewer gone the same wheel must reach the chat.
	if err := sess.Scroll(wheel); err != nil {
		t.Fatal(err)
	}
	settle(t, sess)
	if after := ps.scroller.SettledOffset(); after >= before || ps.scrollToEnd {
		t.Fatalf("after Escape the chat did not scroll up: offset %v → %v, following %v", before, after, ps.scrollToEnd)
	}
	if err := sess.Resize(1240, 1400); err != nil {
		t.Fatal(err)
	}
	settle(t, sess)
	click(t, sess, "Open sent.png")
	if err := sess.Click(300, 700); err != nil {
		t.Fatal(err)
	}
	if a.Viewing() {
		t.Fatal("a click beside the picture must close it")
	}
	for key := range a.pictures {
		if strings.HasPrefix(key, fullPicture) {
			t.Fatalf("%s is kept", key)
		}
	}
}

// An agent that draws a picture again under the same name shows the new one.
func TestAPictureDrawnAgainIsReadAgain(t *testing.T) {
	a, sess, dir := openPictures(t)
	key := a.pane("s-omp-hosts").pictureKey("a/path0")
	old := a.pictures[key].bitmap.ID
	writePNG(t, filepath.Join(dir, "reply.png"), 40, 20, color.White)
	a.pictures[key].checked = time.Time{} // the next look is due
	await(t, sess, "the new picture", func() bool { return a.pictures[key].bitmap.ID != old })
	if pic := a.pictures[key]; pic.w != 40 || pic.h != 20 {
		t.Fatalf("%v by %v", pic.w, pic.h)
	}
}

func TestBitmapOfKeepsTheMean(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 3, 2))
	for i, v := range []uint8{0, 90, 180, 0, 90, 180} {
		img.Set(i%3, i/3, color.RGBA{R: v, G: 10, B: 20, A: 255})
	}
	// Three pixels become two: the middle one is half in each.
	bm := bitmapOf(img, 2, 1)
	if want := []byte{20, 10, 30, 255, 20, 10, 150, 255}; !bytes.Equal(bm.Pix, want) {
		t.Fatalf("pixels = %v, want %v", bm.Pix, want)
	}
	if bm := bitmapOf(img, 3, 2); bm.Pix[4+2] != 90 || bm.Pix[12+8+2] != 180 {
		t.Fatalf("a copy = %v", bm.Pix)
	}
}
