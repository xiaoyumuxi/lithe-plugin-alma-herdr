package ui

import (
	"bytes"
	"errors"
	"image/png"
	"maps"
	"math"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"alma-herdr/i18n"
	"alma-herdr/theme"
)

// shownPicture is a picture of the chat: the name it is kept under, and where it
// is, a path or a data URL.
type shownPicture struct{ key, src string }

// viewer shows a picture of a chat over the whole window.
type viewer struct {
	ps       *paneState
	pictures []shownPicture // of the chat, in its order
	at       int
	scale    float32 // 1 fits the window
	x, y     float32 // how far the middle of the picture is from that of the stage
	stage    gfx.Rect
	w, h     float32 // of the picture at scale 1
	copiedAt time.Time
}

const (
	viewerHeader    = 49
	viewerHint      = 32
	viewerSelectors = 36
	viewerPad       = 13
	viewerSides     = 60 // either side of the picture, for the arrows
	viewerPixels    = 4096
)

// A thumbnail can be clicked before the remaining messages have been drawn.
// Take the gallery after this paint, when shown includes the rest of the chat.
func (a *App) openViewer(ps *paneState, key string) {
	ui.After(func() {
		v := &viewer{ps: ps, scale: 1, at: -1}
		positions := make(map[string]int, len(ps.shown))
		for _, pic := range ps.shown {
			at, seen := positions[pic.src]
			if !seen {
				at = len(v.pictures)
				positions[pic.src] = at
				v.pictures = append(v.pictures, pic)
			}
			if pic.key == key {
				v.at = at
			}
		}
		if v.at >= 0 {
			a.viewer = v
		}
	})
}

func (a *App) closeViewer() {
	if a.viewer == nil {
		return
	}
	a.viewer.ps.focus = true // typing goes on where it was
	a.viewer = nil
	a.keepFull("")
	a.wake()
}

// keepFull drops the pictures read at their own size, but for the one at key:
// each takes many times the room of a small one.
func (a *App) keepFull(key string) {
	maps.DeleteFunc(a.pictures, func(k string, _ *picture) bool { return strings.HasPrefix(k, fullPicture) && k != key })
}

const fullPicture = "full:"

// Viewing says that a picture covers the window, which then has the wheel to
// itself.
func (a *App) Viewing() bool { return a.viewer != nil }

// turn shows the picture by places further on; after the last comes the first.
func (v *viewer) turn(by int) {
	n := len(v.pictures)
	v.at = ((v.at+by)%n + n) % n
	v.scale, v.x, v.y = 1, 0, 0
}

// zoom makes the picture k times as large around the point at.
func (v *viewer) zoom(k float32, at gfx.Point) {
	scale := min(max(v.scale*k, .5), 8)
	k = scale / v.scale
	x, y := at.X-v.stage.X-v.stage.Width/2, at.Y-v.stage.Y-v.stage.Height/2
	v.scale = scale
	v.move(x*(1-k)+v.x*k, y*(1-k)+v.y*k)
}

// move puts the picture where asked, but not further than its edges.
func (v *viewer) move(x, y float32) {
	roomX, roomY := max(0, (v.w*v.scale-v.stage.Width)/2+viewerPad), max(0, (v.h*v.scale-v.stage.Height)/2+viewerPad)
	if v.w*v.scale <= v.stage.Width {
		roomX = 0
	}
	if v.h*v.scale <= v.stage.Height {
		roomY = 0
	}
	v.x, v.y = min(max(x, -roomX), roomX), min(max(y, -roomY), roomY)
}

// scroll takes the wheel: a mouse zooms, and so does a touchpad with Command or
// Control; without them it moves a picture that is larger than the window.
func (v *viewer) scroll(ev gfx.ScrollEvent) {
	at := gfx.Point{X: ev.X, Y: ev.Y}
	switch {
	case ev.Modifiers&(gfx.ModifierMeta|gfx.ModifierControl) != 0 && ev.Precise:
		v.zoom(float32(math.Exp(float64(-ev.DeltaY)/200)), at)
	case ev.Precise:
		v.move(v.x-ev.DeltaX, v.y-ev.DeltaY)
	case ev.DeltaY > 0:
		v.zoom(.9, at)
	case ev.DeltaY < 0:
		v.zoom(1.1, at)
	}
}

func (a *App) viewerKey(ev gfx.KeyEvent) gfx.EventResult {
	if ev.Modifiers == 0 || ev.Modifiers == gfx.ModifierMeta || ev.Modifiers == gfx.ModifierControl || ev.Modifiers == gfx.ModifierShift {
		v := a.viewer
		center := gfx.Point{X: v.stage.X + v.stage.Width/2, Y: v.stage.Y + v.stage.Height/2}
		switch ev.Text {
		case "+", "=":
			v.zoom(1.25, center)
		case "-":
			v.zoom(.8, center)
		case "0":
			v.scale, v.x, v.y = 1, 0, 0
		default:
			return a.viewerNavigation(ev)
		}
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	return gfx.EventResult{}
}

func (a *App) viewerNavigation(ev gfx.KeyEvent) gfx.EventResult {
	if ev.Modifiers != 0 {
		return gfx.EventResult{}
	}
	switch ev.Key {
	case gfx.KeyEscape:
		a.closeViewer()
	case gfx.KeyLeft:
		a.viewer.turn(-1)
	case gfx.KeyRight:
		a.viewer.turn(1)
	default:
		return gfx.EventResult{}
	}
	return gfx.EventResult{Handled: true, Repaint: true}
}

// renderViewer draws the picture that is open over the window.
func (a *App) renderViewer(p theme.Palette) {
	v := a.viewer
	if v == nil {
		return
	}
	bounds := ui.PageBounds()
	if a.opts.Window != nil {
		bounds = a.opts.Window()
	}
	shown := v.pictures[v.at]
	thumb := a.pictures[shown.key]
	a.keepFull(fullPicture + shown.key)
	pic := a.picture(fullPicture+shown.key, shown.src, viewerPixels, viewerPixels, false)
	if pic.bitmap == nil && thumb != nil && thumb.bitmap != nil {
		pic = thumb // until it is read
	}
	footer := float32(viewerHint)
	if len(v.pictures) > 1 {
		footer += viewerSelectors
	}
	v.stage = gfx.Rect{X: bounds.X, Y: bounds.Y + viewerHeader, Width: bounds.Width, Height: max(0, bounds.Height-viewerHeader-footer)}
	black, white := gfx.Color{Alpha: 1}, gfx.Color{Red: 1, Green: 1, Blue: 1, Alpha: 1}
	name := pictureName(shown.src)
	ui.Key("viewer")
	ui.Overlay(ui.OverlaySpec{Band: ui.LayerDrag, Bounds: bounds}).Children(func() {
		ui.Key("backdrop")
		back := ui.Column().Fill().Background(theme.Dark().Canvas).HitWith(ui.ID(), "", gfx.HitOptions{Presentational: true})
		if back.Clicked() {
			a.closeViewer()
		}
		back.Children(func() {
			ui.Row().FillWidth().Height(viewerHeader).Shrink(0).PadX(16).Gap(10).Items(ui.Center).Background(black.WithAlpha(.24)).Children(func() {
				if !strings.HasPrefix(shown.src, "data:") {
					ui.Text(name).FontSize(theme.FontBody).Weight(gfx.WeightMedium).Color(white.WithAlpha(.92)).Ellipsis().Shrink(1).MinWidth(0)
				}
				ui.Text(strconv.Itoa(v.at+1) + " / " + strconv.Itoa(len(v.pictures))).FontSize(theme.FontMeta).Color(white.WithAlpha(.6)).Shrink(0)
				ui.Spacer()
				ui.Row().Gap(6.5).Shrink(0).Children(func() {
					icon := iconCopy
					if left := copiedFor - time.Since(v.copiedAt); left > 0 {
						icon = iconCheck
						ui.Canvas().RequestFrameIn(left)
					}
					if viewerButton("copy", i18n.T("chat.imageMenu.copyImage", "Copy Image"), icon, 29.25, 13).Clicked() {
						a.copyPicture(v, shown.src)
					}
					if viewerButton("save", i18n.T("chat.imageMenu.saveImage", "Save Image"), iconDownload, 29.25, 13).Clicked() {
						a.savePicture(shown.src)
					}
					if viewerButton("close", i18n.T("common.closeEsc", "Close (Esc)"), iconX, 29.25, 13).AutoFocus().Clicked() {
						a.closeViewer()
					}
				})
			})
			ui.Container().FillWidth().Grow(1).MinHeight(0).Clip().Children(func() {
				if pic.bitmap != nil {
					fit := min(1, (v.stage.Width-2*viewerPad-2*viewerSides)/pic.w, (v.stage.Height-2*viewerPad)/pic.h)
					v.w, v.h = max(1, pic.w*fit), max(1, pic.h*fit)
					w, h := v.w*v.scale, v.h*v.scale
					ui.Key("picture")
					img := ui.Container().Absolute().Left(v.stage.Width/2+v.x-w/2).Top(v.stage.Height/2+v.y-h/2).Size(w, h).
						HitWith(ui.ID(), name, gfx.HitOptions{Role: gfx.RoleGroup})
					img.Children(func() {
						bitmap := ui.Image(*pic.bitmap).Size(w, h)
						if v.scale == 1 {
							bitmap.Radius(10)
						}
					})
					if img.DoubleClicked() {
						k := 1 / v.scale
						if v.scale <= 1 {
							k = 2 / v.scale
						}
						v.zoom(k, gfx.Point{X: v.stage.X + v.stage.Width/2, Y: v.stage.Y + v.stage.Height/2})
						ui.Canvas().RequestFrame()
					}
				} else if pic.missing() {
					ui.Column().Fill().Center().Children(func() {
						ui.Wrap(i18n.T("lithe.picture.unavailable", "Cannot open image. Check the file and try again.")).FontSize(theme.FontBody).Color(white.WithAlpha(.7))
					})
				} else {
					ui.Column().Fill().Center().Children(func() { ui.Spinner().Size(26, 26) })
				}
				if len(v.pictures) > 1 {
					top := max(0, v.stage.Height/2-18)
					if viewerButton("previous", i18n.T("lithe.picture.previous", "Previous picture"), iconChevronLeft, 36, 18).Absolute().Left(viewerPad).Top(top).Clicked() {
						v.turn(-1)
					}
					if viewerButton("next", i18n.T("lithe.picture.next", "Next picture"), iconChevronRight, 36, 18).Absolute().Right(viewerPad).Top(top).Clicked() {
						v.turn(1)
					}
				}
				a.renderNotice(p, 0)
			})
			v.renderFooter(white, footer)
		})
	})
}

// renderFooter keeps a bounded row of neighbours around the current image.
// Arrow navigation brings the next names into view even in a narrow window.
func (v *viewer) renderFooter(white gfx.Color, height float32) {
	ui.Column().FillWidth().Height(height).Items(ui.Center).Shrink(0).Gap(6).PadTop(4).Children(func() {
		hint := i18n.T("lightbox.hintSingle", "Scroll to zoom · Esc to close")
		if n := len(v.pictures); n > 1 {
			hint = i18n.T("lightbox.hintMulti", "← → to browse · Scroll to zoom · Esc to close")
			room := max(50, v.stage.Width-48)
			count := min(n, max(1, int(room/102)))
			start := min(max(0, v.at-count/2), n-count)
			maxWidth := min(170, room/float32(count)-2)
			ui.Row().Gap(2).Radius(16).PadSides(3, 4, 3, 4).Items(ui.Center).Background(white.WithAlpha(.07)).Border(1, white.WithAlpha(.11)).Children(func() {
				for i := start; i < start+count; i++ {
					src := v.pictures[i].src
					name := "#" + strconv.Itoa(i+1)
					if !strings.HasPrefix(src, "data:") {
						name = pictureName(src)
					}
					ui.KeyInt(i)
					pill := ui.ButtonBase(name).Height(22).PadX(10).Radius(11).MaxWidth(maxWidth).Center().Shrink(0)
					ink := white.WithAlpha(.65)
					if i == v.at {
						pill.Background(white.WithAlpha(.18))
						ink = white
					} else {
						pill.Hover(ui.Look{}.Background(white.WithAlpha(.09)))
					}
					pill.Children(func() { ui.Text(name).FontSize(theme.FontMeta).Ellipsis().MinWidth(0).Shrink(1).Color(ink) })
					if pill.Clicked() && i != v.at {
						v.turn(i - v.at)
					}
				}
			})
		}
		ui.Text(hint).FontSize(11).Color(white.WithAlpha(.55)).MaxWidthPercent(96).Ellipsis()
	})
}

// viewerButton is a button on the dark around the picture.
func viewerButton(key, label string, icon gfx.Icon, size, iconSize float32) ui.Box {
	white := gfx.Color{Red: 1, Green: 1, Blue: 1, Alpha: 1}
	ui.Key(key)
	b := ui.ButtonBase(label).Tooltip(label).Size(size, size).Radius(theme.RadiusRow).Center().Shrink(0).
		Hover(ui.Look{}.Background(white.WithAlpha(.1)))
	if key == "previous" || key == "next" {
		b.Radius(size/2).Background(white.WithAlpha(.08)).Border(1, white.WithAlpha(.14)).Hover(ui.Look{}.Background(white.WithAlpha(.18)).Border(white.WithAlpha(.28)))
	}
	return b.Children(func() {
		ui.Icon(icon).Size(iconSize, iconSize).Color(white.WithAlpha(.7)).StateFrom(b).Hover(ui.Look{}.Color(white))
	})
}

var errNotPicture = errors.New("the picture can no longer be read")

// copyPicture puts the picture at src on the clipboard; a check says for a moment
// that it is there.
func (a *App) copyPicture(v *viewer, src string) {
	go func() {
		data := pictureData(src)
		if !bytes.HasPrefix(data, []byte("\x89PNG")) {
			img := decodePicture(data)
			if img == nil {
				a.later(func() { a.report(errNotPicture) })
				return
			}
			var out bytes.Buffer
			if err := png.Encode(&out, img); err != nil {
				a.later(func() { a.report(err) })
				return
			}
			data = out.Bytes()
		}
		a.later(func() {
			if a.report(app.SetClipboardImage(data)) {
				v.copiedAt = time.Now()
			}
		})
	}()
}

// savePicture writes the picture at src where the user says.
func (a *App) savePicture(src string) {
	name, title := pictureName(src), i18n.T("chat.imageMenu.saveImage", "Save Image")
	go func() {
		data := pictureData(src)
		if len(data) == 0 {
			a.later(func() { a.report(errNotPicture) })
			return
		}
		if strings.HasPrefix(src, "data:") {
			_, kind, _ := strings.Cut(http.DetectContentType(data), "/")
			name = "image-" + strconv.FormatInt(time.Now().UnixMilli(), 10) + "." + kind
		}
		path, err := app.SaveFile(app.SaveFileOptions{Title: title, SuggestedName: name})
		if err == nil && path != "" {
			err = os.WriteFile(path, data, 0o644)
		}
		if err != nil && !errors.Is(err, app.ErrCanceled) {
			a.later(func() { a.report(err) })
		}
	}()
}
