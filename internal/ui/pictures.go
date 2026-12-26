package ui

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"time"

	tea "charm.land/bubbletea/v2"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"tuigram/internal/chat"
)

const (
	maxFetches = 6
	// maxPixels bounds the memory for decoding, 4 bytes for each. Pictures come
	// from anyone, and maxFetches of them are decoded at once.
	maxPixels = 16_000_000
	// A picture which couldn't be loaded is tried again a few times, as the
	// servers of files are sometimes slow to answer.
	retryAfter = 8 * time.Second
	maxTries   = 3

	avatarCols, avatarRows = 4, 2
)

// shape is the size of a terminal cell in pixels.
type shape struct{ w, h int }

// fit returns the cells a picture takes without exceeding the given box.
func (s shape) fit(w, h, maxCols, maxRows int) (cols, rows int) {
	if w <= 0 || h <= 0 || maxCols < 1 || maxRows < 1 {
		return 0, 0
	}
	// Size in pixels when the box is filled in one direction.
	scale := min(float64(maxCols*s.w)/float64(w), float64(maxRows*s.h)/float64(h))
	cols = int(math.Round(float64(w) * scale / float64(s.w)))
	rows = int(math.Round(float64(h) * scale / float64(s.h)))
	return min(max(1, cols), maxCols), min(max(1, rows), maxRows)
}

// picture is one which is on the screen. Others are only in the memory cache, or
// on disk.
type picture struct {
	img    image.Image // nil while loading or after an error
	failed bool
	tries  int
	at     time.Time // of the last try
}

// placement is a picture which belongs on the screen now.
type placement struct {
	key        string
	load       func(context.Context) ([]byte, error)
	round      bool
	x, y, w, h int
	clip       image.Rectangle
	motion     *chat.Message // set if there is a clip to play
	// film is set where a round video plays.
	film bool
}

type pictureMsg struct {
	key string
	img image.Image
	err error
}

// fetch starts loading pictures which are on screen, a few at a time. It runs
// after every update, so those scrolled away in the meantime are skipped.
func (m *Model) fetch() tea.Cmd {
	if m.width < minWidth || m.height < minHeight {
		return nil
	}
	m.tick++
	var cmds []tea.Cmd
	visible := map[string]bool{}
	for _, p := range m.placements() {
		visible[p.key] = true
		img, ok := m.memory.Get(p.key) // also to count as used
		tries := 0
		if old := m.pictures[p.key]; old != nil && old.failed && old.tries < maxTries && time.Since(old.at) >= retryAfter {
			tries = old.tries
			delete(m.pictures, p.key)
		}
		if m.pictures[p.key] != nil {
			continue
		}
		if ok {
			m.pictures[p.key] = &picture{img: img}
			continue
		}
		if m.fetching >= maxFetches {
			continue
		}
		m.fetching++
		m.pictures[p.key] = &picture{tries: tries + 1, at: time.Now()}
		w, h := p.w*m.cell.w, p.h*m.cell.h
		cmds = append(cmds, func() tea.Msg {
			ctx, cancel := context.WithTimeout(m.ctx, requestTimeout)
			defer cancel()
			raw, err := p.load(ctx)
			if err != nil {
				return pictureMsg{key: p.key, err: err}
			}
			img, err := decode(raw, w, h, p.round)
			return pictureMsg{p.key, img, err}
		})
	}
	for key, p := range m.pictures {
		if (p.img != nil || p.failed) && !visible[key] {
			delete(m.pictures, key) // a failed one gets new tries when it's back
		}
	}
	return tea.Batch(cmds...)
}

func (m *Model) gotPicture(msg pictureMsg) tea.Cmd {
	m.fetching--
	if msg.err == nil {
		b := msg.img.Bounds()
		m.memory.Put(msg.key, msg.img, int64(b.Dx()*b.Dy()*4))
	}
	p := m.pictures[msg.key]
	if p == nil {
		return nil
	}
	p.img, p.failed, p.at = msg.img, msg.err != nil, time.Now()
	if p.failed && p.tries < maxTries {
		return tea.Tick(retryAfter, func(time.Time) tea.Msg { return retryMsg{} })
	}
	return nil
}

// retryMsg comes when failed pictures may be tried again. Any message makes
// fetch look at them.
type retryMsg struct{}

func (m *Model) has(key string) bool {
	p := m.pictures[key]
	return p != nil && p.img != nil
}

// images is the part of the view made of pictures.
func (m *Model) images() []tea.Image {
	var out []tea.Image
	now := time.Now()
	if s := m.spectrum(); s != nil && m.sharp && m.ringing() == nil { // a call would be under it
		out = s.images(m.cell)
	}
	film, playing := m.movieImage()
	for _, p := range m.placements() {
		if playing && p.key == m.largeKey() {
			out = append(out, film)
			continue
		}
		if mv := m.play; p.film && mv != nil && mv.movie.img != nil && m.inPlace() {
			clip := p.clip
			out = append(out, tea.Image{Image: mv.movie.img, Key: fmt.Sprintf("round:%s#%d", p.key, mv.movie.shown),
				X: p.x, Y: p.y, Width: p.w, Height: p.h, Clip: &clip})
			continue
		}
		if p.motion != nil {
			if c := m.clips[p.clipKey()]; c != nil && c.frames != nil {
				n, _ := c.frame(now, m.viewer != nil)
				if img := c.frames.Frame(n); img != nil {
					out = append(out, tea.Image{Image: img, Key: fmt.Sprintf("%s#%d", p.clipKey(), n),
						X: p.x, Y: p.y, Width: p.w, Height: p.h, Clip: &p.clip})
					continue
				}
			}
		}
		if have := m.pictures[p.key]; have != nil && have.img != nil {
			clip := p.clip
			out = append(out, tea.Image{Image: have.img, Key: p.key, X: p.x, Y: p.y, Width: p.w, Height: p.h, Clip: &clip})
		}
	}
	return out
}

func avatarKey(id, photo int64) string { return fmt.Sprintf("avatar:%d:%d", id, photo) }

// placements lists all pictures on the screen, loaded or not.
func (m *Model) placements() []placement {
	out := m.placedBelow()
	if m.ringing() == nil {
		return out
	}
	for i := range out {
		out[i].clip.Min.Y = max(out[i].clip.Min.Y, callHeight)
	}
	if p, ok := m.callPlacement(); ok {
		out = append(out, p)
	}
	return out
}

// placedBelow are those which aren't about a call.
func (m *Model) placedBelow() []placement {
	var out []placement
	side := m.sidebarWidth()
	if side > 0 && m.sharp {
		l := m.listed()
		for i := m.listTop; i < len(l) && i < m.listTop+m.listRows(); i++ {
			c := l[i]
			if c.PhotoID == 0 {
				continue
			}
			id, photo := c.ID, c.PhotoID
			out = append(out, placement{
				key:  avatarKey(id, c.PhotoID),
				load: func(ctx context.Context) ([]byte, error) { return m.backend.Avatar(ctx, id, photo, false) },
				x:    1, y: m.listTopRow() + (i-m.listTop)*chatRowHeight, w: avatarCols, h: avatarRows,
				clip: image.Rect(0, m.listTopRow(), side, m.bodyHeight()),
			})
		}
	}
	if !m.paneVisible() || m.help || m.prompt != nil {
		return out
	}
	if m.menu != nil {
		return append(out, m.whoPlacements()...)
	}

	inner := m.inner()
	if m.viewer != nil {
		msg := *m.viewer
		cols, rows := m.cell.fit(msg.File.W, msg.File.H, inner.Dx(), inner.Dy())
		if m.inViewer() {
			cols, rows = m.movieBox(m.play.movie)
		}
		big := placement{
			key:  m.largeKey(),
			load: func(ctx context.Context) ([]byte, error) { return m.backend.Image(ctx, msg, true) },
			x:    inner.Min.X + (inner.Dx()-cols)/2, y: inner.Min.Y + (inner.Dy()-rows)/2, w: cols, h: rows,
			clip: inner,
		}
		if msg.File.Motion != "" {
			big.motion = &msg
		}
		return append(out, big)
	}
	if m.keyShown != nil {
		return out
	}
	if m.packs != nil {
		if m.packs.open != nil {
			return append(out, m.packGrid().placements(m)...)
		}
		return out
	}
	if m.shared != nil {
		return append(out, m.sharedPlacements()...)
	}
	if p := m.profile; p != nil {
		if p.data.PhotoID != 0 {
			id, photo := p.id, p.data.PhotoID
			cols, rows := m.profileSize()
			if p.photo > 0 && p.photo < len(p.photos) {
				msg := p.photos[p.photo]
				// Not all photos are square.
				w, h := m.cell.fit(msg.File.W, msg.File.H, cols, rows)
				return append(out, placement{
					key:  fmt.Sprintf("small:%s:%dx%d", msg.File.Key, w, h),
					load: func(ctx context.Context) ([]byte, error) { return m.backend.Image(ctx, msg, false) },
					x:    side + 3 + (cols-w)/2, y: 2 + (rows-h)/2, w: w, h: h, clip: inner,
				})
			}
			out = append(out, placement{
				key:  fmt.Sprintf("profile:%d:%d:%dx%d", id, p.data.PhotoID, cols, rows),
				load: func(ctx context.Context) ([]byte, error) { return m.backend.Avatar(ctx, id, photo, true) },
				x:    side + 3, y: 2, w: cols, h: rows, clip: inner,
			})
		}
		return out
	}

	c := &m.conv
	if c.chat == nil || m.members != nil || m.finder != nil {
		return out
	}
	blank := max(0, c.height-len(c.lines))
	clip := image.Rect(side+2, 1+c.barRows(), side+2+c.width, 1+c.height)
	for _, f := range c.faces {
		y := f.line - c.offset
		if y < c.barRows() || y >= c.height {
			continue
		}
		who, photo := f.who, f.photo
		out = append(out, placement{key: fmt.Sprintf("face:%d:%d", who, photo),
			load: func(ctx context.Context) ([]byte, error) { return m.backend.Avatar(ctx, who, photo, false) },
			x:    side + 4, y: 1 + blank + y, w: 2, h: 1, clip: clip})
	}
	for _, p := range c.pics {
		y := p.line - c.offset
		if y+p.rows <= c.barRows() || y >= c.height {
			continue
		}
		i, ok := c.find(p.id)
		if !ok {
			continue
		}
		msg := c.msgs[i]
		if p.web {
			if msg.Web == nil || !msg.Web.Photo.HasPicture() {
				continue
			}
			msg.File = msg.Web.Photo
			out = append(out, placement{
				key:  fmt.Sprintf("web:%s:%dx%d", msg.File.Key, p.cols, p.rows),
				load: func(ctx context.Context) ([]byte, error) { return m.backend.Image(ctx, msg, false) },
				x:    side + 2 + p.col, y: 1 + blank + y, w: p.cols, h: p.rows, clip: clip,
			})
			continue
		}
		var motion *chat.Message
		if msg.File.Motion != "" {
			motion = &msg
		}
		load := func(ctx context.Context) ([]byte, error) { return m.backend.Image(ctx, msg, false) }
		if isRound(msg.File) {
			w, h := p.cols*m.cell.w, p.rows*m.cell.h
			load = func(ctx context.Context) ([]byte, error) { return m.firstFrame(ctx, msg, w, h) }
		}
		out = append(out, placement{
			motion: motion, film: c.playsHere(&msg),
			key: fmt.Sprintf("small:%s:%dx%d:%t", msg.File.Key, p.cols, p.rows, msg.File.Round), round: msg.File.Round,
			load: load,
			x:    side + 2 + p.col, y: 1 + blank + y, w: p.cols, h: p.rows, clip: clip,
		})
	}
	return append(out, m.pickerPlacements()...)
}

// inner is the area inside the border of the pane.
func (m *Model) inner() image.Rectangle {
	return image.Rect(m.sidebarWidth()+1, 1, m.width-1, m.bodyHeight()-1)
}

func (m *Model) largeKey() string {
	if m.viewer == nil {
		return ""
	}
	f, r := m.viewer.File, m.inner()
	return fmt.Sprintf("large:%s:%dx%d", f.Key, r.Dx(), r.Dy())
}

// decode reads a picture and scales it down to at most w by h pixels, so that
// little memory is used and little is sent to the terminal.
func decode(raw []byte, w, h int, round bool) (image.Image, error) {
	conf, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	if conf.Width <= 0 || conf.Height <= 0 || conf.Width > maxPixels/conf.Height {
		return nil, errors.New(tr("the picture is too big"))
	}
	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	b := src.Bounds()
	scale := min(1, float64(w)/float64(b.Dx()), float64(h)/float64(b.Dy()))
	out := image.NewRGBA(image.Rect(0, 0, max(1, int(float64(b.Dx())*scale)), max(1, int(float64(b.Dy())*scale))))
	draw.CatmullRom.Scale(out, out.Bounds(), src, b, draw.Src, nil)
	if round {
		cutCircle(out)
	}
	return out, nil
}

// cutCircle makes everything outside of the inscribed circle transparent.
func cutCircle(img *image.RGBA) {
	b := img.Bounds()
	r := float64(min(b.Dx(), b.Dy())) / 2
	cx, cy := float64(b.Dx())/2, float64(b.Dy())/2
	for y := range b.Dy() {
		for x := range b.Dx() {
			inside := min(1, max(0, r-math.Hypot(float64(x)+0.5-cx, float64(y)+0.5-cy)+0.5))
			if inside < 1 {
				c := img.RGBAAt(x, y)
				f := func(v uint8) uint8 { return uint8(float64(v) * inside) }
				img.SetRGBA(x, y, color.RGBA{f(c.R), f(c.G), f(c.B), f(c.A)})
			}
		}
	}
}
