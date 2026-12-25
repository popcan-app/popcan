package widgetimage

import (
	"bytes"
	"container/list"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/binary"
	enc "encoding/hex"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"sync"
	"time"

	"github.com/dop251/goja"
)

const (
	MaxScale = 4

	look         = 1
	maxTime      = 10 * time.Second
	maxLayout    = 2 * time.Second
	maxStack     = 1024
	maxWaiting   = 8
	maxKept      = 8 << 20
	maxKeptCount = 64
	maxSide      = 400
)

var (
	ErrInvalid = errors.New("widgetimage: the widget cannot be drawn")
	ErrBusy    = errors.New("widgetimage: too many pictures are being drawn")
	// ErrPartial comes with a picture that lacks a photo which could not be read: Tag does not name it.
	ErrPartial = errors.New("widgetimage: a photo could not be read")
)

//go:embed scene.gen.js
var sceneJS string

var program = sync.OnceValues(func() (*goja.Program, error) { return goja.Compile("scene.gen.js", sceneJS, true) })

var build = sync.OnceValue(func() [sha256.Size]byte { return sha256.Sum256([]byte(sceneJS)) })

// Request is a widget in the form the panel draws and how to draw it.
type Request struct {
	Widget   json.RawMessage
	Platform string
	Size     string
	Theme    string
	Scale    int
	Now      time.Time
}

func (r Request) valid() bool {
	return (r.Platform == "android" || r.Platform == "ios") && (r.Size == "s" || r.Size == "m" || r.Size == "l") &&
		(r.Theme == "light" || r.Theme == "dark") && r.Scale >= 1 && r.Scale <= MaxScale && len(r.Widget) > 0
}

// now is the minute drawn, and zero for a widget that shows no time of its own.
func (r Request) now() int64 {
	if !bytes.Contains(r.Widget, []byte(`"type":"timer"`)) {
		return 0
	}
	return r.Now.Truncate(time.Minute).UnixMilli()
}

// Tag names the picture of a request without drawing it: equal tags are equal pictures.
func (r Request) Tag() string {
	h := sha256.New()
	b := build()
	h.Write(b[:])
	h.Write([]byte{look, byte(r.Scale)})
	h.Write([]byte(r.Platform + "\x00" + r.Size + "\x00" + r.Theme + "\x00"))
	_ = binary.Write(h, binary.BigEndian, r.now())
	h.Write(r.Widget)
	return enc.EncodeToString(h.Sum(nil)[:12])
}

type kept struct {
	tag string
	png []byte
}

// Renderer draws one picture at a time and keeps the last ones.
type Renderer struct {
	photos Pictures
	whole  time.Duration
	layout time.Duration
	turn   chan struct{}

	mu      sync.Mutex
	waiting int
	order   *list.List
	byTag   map[string]*list.Element
	bytes   int
}

func New(photos Pictures) *Renderer {
	return &Renderer{photos: photos, whole: maxTime, layout: maxLayout, turn: make(chan struct{}, 1), order: list.New(), byTag: map[string]*list.Element{}}
}

func (r *Renderer) find(tag string) ([]byte, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	e, ok := r.byTag[tag]
	if !ok {
		return nil, false
	}
	r.order.MoveToFront(e)
	return e.Value.(kept).png, true
}

func (r *Renderer) keep(tag string, data []byte) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.byTag[tag] != nil || len(data) > maxKept/2 {
		return
	}
	r.byTag[tag] = r.order.PushFront(kept{tag, data})
	r.bytes += len(data)
	for r.bytes > maxKept || r.order.Len() > maxKeptCount {
		last := r.order.Back()
		old := r.order.Remove(last).(kept)
		delete(r.byTag, old.tag)
		r.bytes -= len(old.png)
	}
}

func (r *Renderer) enter(ctx context.Context) error {
	r.mu.Lock()
	if r.waiting >= maxWaiting {
		r.mu.Unlock()
		return ErrBusy
	}
	r.waiting++
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		r.waiting--
		r.mu.Unlock()
	}()
	select {
	case r.turn <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// PNG is the picture of a widget: from the kept ones, or drawn in its turn. With ErrPartial there is a picture too.
func (r *Renderer) PNG(ctx context.Context, req Request) ([]byte, error) {
	if !req.valid() {
		return nil, ErrInvalid
	}
	tag := req.Tag()
	if data, ok := r.find(tag); ok {
		return data, nil
	}
	ctx, cancel := context.WithTimeout(ctx, r.whole)
	defer cancel()
	if err := r.enter(ctx); err != nil {
		return nil, err
	}
	defer func() { <-r.turn }()
	if data, ok := r.find(tag); ok {
		return data, nil
	}
	data, err := r.draw(ctx, req)
	if err != nil {
		return data, err
	}
	r.keep(tag, data)
	return data, nil
}

func (r *Renderer) draw(ctx context.Context, req Request) (data []byte, err error) {
	defer func() {
		if recover() != nil {
			data, err = nil, ErrInvalid
		}
	}()
	s, err := layout(req, r.layout)
	if err != nil {
		return nil, err
	}
	k := float64(req.Scale)
	c := &canvas{ctx: ctx, img: image.NewRGBA(image.Rect(0, 0, int(s.W*k), int(s.H*k))), k: k, fonts: newFonts(), photos: r.photos}
	c.paint(c.round(0, 0, s.W, s.H, 0), c.img.Rect, hex(s.Fill), 1, false, false)
	c.nodes(s.Nodes, 0, 0, c.img.Rect, 0)
	if req.Platform == "android" {
		c.corners(s.W, s.H)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var out bytes.Buffer
	if err := png.Encode(&out, c.img); err != nil {
		return nil, err
	}
	if c.partial {
		return out.Bytes(), ErrPartial
	}
	return out.Bytes(), nil
}

// layout asks the kit's own code, bundled from the vendored label, where everything goes.
func layout(req Request, limit time.Duration) (scene, error) {
	raw, err := layoutJSON(req, limit)
	if err != nil {
		return scene{}, err
	}
	var s scene
	if json.Unmarshal([]byte(raw), &s) != nil || s.W < 1 || s.H < 1 || s.W > maxSide || s.H > maxSide {
		return scene{}, ErrInvalid
	}
	return s, nil
}

type engine struct {
	vm      *goja.Runtime
	sceneOf goja.Callable
}

// engines keeps those whose last layout went well: loading the kit takes most of the time. A Renderer needs one.
var engines = make(chan *engine, 8)

func load() (*engine, error) {
	select {
	case e := <-engines:
		return e, nil
	default:
	}
	p, err := program()
	if err != nil {
		return nil, errors.New("widgetimage: the kit's layout does not load")
	}
	vm := goja.New()
	vm.SetMaxCallStackSize(maxStack)
	if _, err := vm.RunProgram(p); err != nil {
		return nil, errors.New("widgetimage: the kit's layout does not run")
	}
	made, ok := goja.AssertFunction(vm.Get("sceneOf"))
	if !ok {
		return nil, errors.New("widgetimage: the kit's layout has no sceneOf")
	}
	return &engine{vm, made}, nil
}

func layoutJSON(req Request, limit time.Duration) (string, error) {
	e, err := load()
	if err != nil {
		return "", err
	}
	stop := time.AfterFunc(limit, func() { e.vm.Interrupt("time") })
	defer stop.Stop()
	v, err := e.sceneOf(goja.Undefined(), e.vm.ToValue(string(req.Widget)), e.vm.ToValue(req.Platform), e.vm.ToValue(req.Size), e.vm.ToValue(req.Theme), e.vm.ToValue(req.now()))
	if err != nil {
		return "", ErrInvalid
	}
	out := v.String()
	if stop.Stop() {
		select {
		case engines <- e:
		default:
		}
	}
	return out, nil
}
