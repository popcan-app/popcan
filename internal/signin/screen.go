package signin

import (
	"context"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"net/url"
	"slices"

	"github.com/popcan-app/popcan/internal/agenttools/images"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/traffic"
	"github.com/popcan-app/popcan/internal/traffic/sketch"
)

// ErrUnsafe: a secret may show and could not be blacked out.
var ErrUnsafe = errors.New("signin: the picture may show a secret")

// Tree hides secrets in a screen: fields that hold one and everything inside a password field.
func (m *Mask) Tree(t deviceapi.Tree) deviceapi.Tree {
	if !m.Active() {
		return t
	}
	out := deviceapi.Tree{Windows: make([]deviceapi.Window, len(t.Windows)), Truncated: t.Truncated}
	for i, w := range t.Windows {
		w.Title = m.field(w.Title)
		w.Nodes = m.Nodes(w.Nodes, w.Package)
		out.Windows[i] = w
	}
	return out
}

// Nodes does the same for elements found alone; pkg is the app of those that do not name theirs, empty when it is not known.
func (m *Mask) Nodes(in []deviceapi.Node, pkg string) []deviceapi.Node {
	if !m.Active() || in == nil {
		return in
	}
	out := make([]deviceapi.Node, len(in))
	for i, n := range in {
		if m.holdsTyped(n, pkg) {
			if n.Name == n.Text {
				n.Name = Hidden
			}
			n.Text = Hidden
		}
		n.Name, n.Text, n.Desc, n.Hint, n.ID = m.field(n.Name), m.field(n.Text), m.field(n.Desc), m.field(n.Hint), m.field(n.ID)
		n.Children = m.Nodes(n.Children, pkg)
		out[i] = n
	}
	return out
}

func (m *Mask) field(s string) string {
	if m.Exactly(s) {
		return Hidden
	}
	return m.Text(s)
}

func (m *Mask) boxes(nodes []deviceapi.Node, pkg string, out []image.Rectangle) []image.Rectangle {
	for _, n := range nodes {
		if n.Password || m.holdsTyped(n, pkg) || m.Holds(n.Text) || m.Holds(n.Desc) || m.Holds(n.Name) || m.Holds(n.Hint) {
			out = append(out, box(n.Bounds))
		}
		out = m.boxes(n.Children, pkg, out)
	}
	return out
}

func box(b []int) image.Rectangle {
	if len(b) != 4 {
		return image.Rectangle{}
	}
	return image.Rect(b[0], b[1], b[2], b[3])
}

// Shot is a screenshot with every secret blacked out, or ErrUnsafe.
func (m *Mask) Shot(ctx context.Context, c *deviceapi.Client, display, maxSide int) (deviceapi.Frame, error) {
	if !m.Active() {
		return c.Screenshot(ctx, display, maxSide)
	}
	ds, err := c.Displays(ctx)
	i := slices.IndexFunc(ds, func(d deviceapi.Display) bool { return d.ID == display })
	if err != nil || i < 0 {
		return deviceapi.Frame{}, ErrUnsafe
	}
	before, err := c.Tree(ctx, &display, false)
	if err != nil {
		return deviceapi.Frame{}, ErrUnsafe
	}
	f, err := c.Screenshot(ctx, display, maxSide)
	if err != nil {
		return deviceapi.Frame{}, err
	}
	after, err := c.Tree(ctx, &display, false)
	if err != nil {
		return deviceapi.Frame{}, ErrUnsafe
	}
	ok := false
	if f.PNG, ok = m.Picture(f.PNG, ds[i].Width, ds[i].Height, before, after); !ok {
		return deviceapi.Frame{}, ErrUnsafe
	}
	return f, nil
}

// Picture blacks out password fields and every place a secret shows. The trees are the screen right before and
// right after the picture was taken, in display pixels w by h; ok is false when the picture cannot be made safe.
func (m *Mask) Picture(png []byte, w, h int, trees ...deviceapi.Tree) (out []byte, ok bool) {
	var boxes []image.Rectangle
	for _, t := range trees {
		if t.Truncated {
			return nil, false
		}
		for _, win := range t.Windows {
			if m.Holds(win.Title) {
				boxes = append(boxes, box(win.Bounds))
			}
			boxes = m.boxes(win.Nodes, win.Package, boxes)
		}
	}
	if len(boxes) == 0 {
		return png, true
	}
	pic, _, err := images.Decode(png)
	if err != nil || w <= 0 || h <= 0 {
		return nil, false
	}
	b := pic.Bounds()
	if b.Dx() > b.Dy() != (w > h) {
		w, h = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), pic, b.Min, draw.Src)
	for _, r := range boxes {
		if r.Empty() {
			return nil, false
		}
		at := image.Rect(r.Min.X*b.Dx()/w-1, r.Min.Y*b.Dy()/h-1, r.Max.X*b.Dx()/w+2, r.Max.Y*b.Dy()/h+2)
		draw.Draw(dst, at, image.NewUniform(color.Black), image.Point{}, draw.Src)
	}
	if out, err = images.Encode(dst, "png", 0); err != nil {
		return nil, false
	}
	return out, true
}

// Flow hides secrets in a captured request and its response; a body that held one is kept decoded.
func (m *Mask) Flow(f traffic.Flow) traffic.Flow {
	if !m.Active() {
		return f
	}
	f.URL, f.Error = m.Text(f.URL), m.Text(f.Error)
	if u, err := url.QueryUnescape(f.URL); err == nil && m.Text(u) != u {
		f.URL = m.Text(u)
	}
	f.ReqHead, f.ReqBody = m.part(f, false)
	f.RespHead, f.RespBody = m.part(f, true)
	return f
}

func (m *Mask) part(f traffic.Flow, resp bool) (map[string]string, []byte) {
	head, body := f.ReqHead, f.ReqBody
	if resp {
		head, body = f.RespHead, f.RespBody
	}
	out := make(map[string]string, len(head))
	for k, v := range head {
		out[k] = m.Text(v)
	}
	d := sketch.Decoded(f, resp).Body
	clean := m.Bytes(d)
	if string(clean) == string(d) {
		return out, body
	}
	for k := range out {
		if k == "content-encoding" || k == "Content-Encoding" {
			delete(out, k)
		}
	}
	return out, clean
}
