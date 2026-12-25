package widgetimage

import (
	"bytes"
	"context"
	"crypto/sha256"
	enc "encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"maps"
	"math"
	"math/rand/v2"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/image/draw"

	"github.com/popcan-app/popcan/internal/widgetdef"
)

var update = flag.Bool("update", false, "write testdata/widgets.json; run make gen after it")

var at = time.UnixMilli(1_766_212_800_000)

const pictureID = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

var extra = map[string]string{
	"photo": `{"title":"Trip","face":{"palette":"sea","title":"Lake house","detail":"In 9 days","picture":{"kind":"photo","src":"asset:` + pictureID + `","alt":"A lake"},"rows":[{"title":"Train","value":"9:40"}],"buttons":[{"label":"Open","action":"trip#open"}]},"blocks":[]}`,
	"own":   `{"title":"Brand","face":{"color":"#0a7f8c","big":"42","title":"Orders","rows":[{"title":"Съешь ещё этих булок","detail":"今日の予定","initials":"AB","progress":0.4}]},"blocks":[{"type":"scroll","items":[{"id":"a","title":"One"},{"id":"b","title":"Two"},{"id":"c","title":"Three"},{"id":"d","title":"Four"},{"id":"e","title":"Five"},{"id":"f","title":"Six"},{"id":"g","title":"Seven"}]}]}`,
	"code":  `{"title":"Card","face":{"layout":"code","title":"Shop","code":{"format":"qr","value":"https://example.com/card","label":"Card"}},"blocks":[]}`,
	"classic": `{"title":"Server","blocks":[{"type":"stat","value":"12","unit":"GB","caption":"free"},{"type":"progress","value":30,"label":"Disk"},
		{"type":"list","items":[{"id":"a","title":"Backup","value":"ok"}]},{"type":"chart","kind":"line","label":"Load","values":[1,4,2,8]},{"type":"button","label":"Clean","action":"srv#clean"}]}`,
	"classicCode": `{"title":"Pass","blocks":[{"type":"code","format":"code128","value":"POPCAN1","label":"Pass"}]}`,
	"empty":       `{"title":"Nothing","blocks":[{"type":"divider"}]}`,
}

// patience replaces the limits of time, which a busy machine under the race detector passes with an honest widget.
const patience = 5 * time.Minute

func patient(photos Pictures) *Renderer {
	r := New(photos)
	r.whole, r.layout = patience, patience
	return r
}

func drawn(t testing.TB) map[string]json.RawMessage {
	t.Helper()
	raw, err := os.ReadFile("../widgetdef/testdata/faces.json")
	if err != nil {
		t.Fatal(err)
	}
	var all map[string]json.RawMessage
	if err := json.Unmarshal(raw, &all); err != nil {
		t.Fatal(err)
	}
	for name, w := range extra {
		all[name] = json.RawMessage(w)
	}
	out := map[string]json.RawMessage{}
	for name, raw := range all {
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatal(name, err)
		}
		m["version"], m["id"] = 1, name
		if m["blocks"] == nil {
			m["blocks"] = []any{}
		}
		js, _ := json.Marshal(m)
		w, err := widgetdef.Parse(js)
		if err != nil {
			t.Fatal(name, err)
		}
		v, err := widgetdef.Render(w)
		if err != nil {
			t.Fatal(name, err)
		}
		if out[name], err = json.Marshal(v); err != nil {
			t.Fatal(name, err)
		}
	}
	return out
}

func TestTheServerLaysOutAsTheKitDoes(t *testing.T) {
	all := drawn(t)
	names := slices.Sorted(maps.Keys(all))
	var file bytes.Buffer
	file.WriteString("{\n")
	for i, n := range names {
		fmt.Fprintf(&file, "%q: %s", n, all[n])
		if i < len(names)-1 {
			file.WriteByte(',')
		}
		file.WriteByte('\n')
	}
	file.WriteString("}\n")
	if *update {
		if err := os.WriteFile("testdata/widgets.json", file.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	have, err := os.ReadFile("testdata/widgets.json")
	if err != nil || !bytes.Equal(have, file.Bytes()) {
		t.Fatalf("testdata/widgets.json is old: go test ./internal/widgetimage -update, then make gen (%v)", err)
	}
	raw, err := os.ReadFile("testdata/scenes.json")
	if err != nil {
		t.Fatal(err)
	}
	var vectors [][5]string
	if err := json.Unmarshal(raw, &vectors); err != nil || len(vectors) != len(all)*12 {
		t.Fatalf("%d vectors for %d widgets: %v", len(vectors), len(all), err)
	}
	frames := map[string][][5]string{}
	for _, v := range vectors {
		frames[v[1]+" "+v[2]] = append(frames[v[1]+" "+v[2]], v)
	}
	for frame, vectors := range frames {
		t.Run(frame, func(t *testing.T) {
			t.Parallel()
			for _, v := range vectors {
				got, err := layoutJSON(Request{Widget: all[v[0]], Platform: v[1], Size: v[2], Theme: v[3], Scale: 1, Now: at}, patience)
				if err != nil {
					t.Fatalf("%v: %v", v, err)
				}
				if sum := sha256.Sum256([]byte(got)); enc.EncodeToString(sum[:8]) != v[4] {
					t.Errorf("%v: the server's engine lays it out in another way than the kit", v[:4])
				}
			}
		})
	}
}

func TestAFailedLayoutLeavesNothingToTheNext(t *testing.T) {
	all := drawn(t)
	word := Request{Widget: all["word"], Platform: "ios", Size: "l", Theme: "light", Scale: 1, Now: at}
	want, err := layoutJSON(word, patience)
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{`{"__proto__":{"title":"x"},"constructor":{"prototype":{"w":1}}}`, `{"blocks":1}`, string(all["washer"])} {
		_, _ = layoutJSON(Request{Widget: []byte(w), Platform: "ios", Size: "l", Theme: "light", Scale: 1, Now: at}, patience)
		if got, err := layoutJSON(word, patience); err != nil || got != want {
			t.Fatalf("after %.40s it is laid out in another way: %v", w, err)
		}
	}
}

func picturesOf(t testing.TB, c color.Color) Pictures {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 64, 48))
	for y := range 48 {
		for x := range 64 {
			img.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return func(_ context.Context, src string) ([]byte, error) {
		if src != "/media/"+pictureID && src != "/media/"+pictureID+"/blur" {
			return nil, errors.New("no such picture")
		}
		return b.Bytes(), nil
	}
}

func decode(t testing.TB, data []byte) image.Image {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return img
}

func rgb(img image.Image, x, y int) string {
	c := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
	return fmt.Sprintf("#%02x%02x%02x/%d", c.R, c.G, c.B, c.A)
}

func TestEverySampleIsDrawnInItsOwnFrame(t *testing.T) {
	all := drawn(t)
	frames := map[string]image.Point{"android s": {172, 234}, "android m": {360, 234}, "android l": {360, 359}, "ios s": {158, 158}, "ios m": {338, 158}, "ios l": {338, 354}}
	for frame, want := range frames {
		t.Run(frame, func(t *testing.T) {
			t.Parallel()
			r := patient(picturesOf(t, color.White))
			platform, size, _ := strings.Cut(frame, " ")
			for name, w := range all {
				data, err := r.PNG(t.Context(), Request{Widget: w, Platform: platform, Size: size, Theme: "light", Scale: 1, Now: at})
				if err != nil && !errors.Is(err, ErrPartial) {
					t.Fatalf("%s: %v", name, err)
				}
				if got := decode(t, data).Bounds().Size(); got != want {
					t.Errorf("%s: %v", name, got)
				}
			}
		})
	}
}

func TestColoursAndCorners(t *testing.T) {
	r := patient(picturesOf(t, color.NRGBA{R: 200, G: 100, B: 50, A: 255}))
	all := drawn(t)
	get := func(name, platform, theme string, scale int) image.Image {
		data, err := r.PNG(t.Context(), Request{Widget: all[name], Platform: platform, Size: "l", Theme: theme, Scale: scale, Now: at})
		if err != nil {
			t.Fatal(err)
		}
		return decode(t, data)
	}
	word := get("word", "android", "light", 2)
	if got := word.Bounds().Size(); got != (image.Point{720, 718}) {
		t.Fatalf("scale 2 is %v", got)
	}
	if got := rgb(word, 360, 500); got != "#d6c6fb/255" {
		t.Errorf("lavender is %s", got)
	}
	if got := rgb(word, 0, 0); !strings.HasSuffix(got, "/0") {
		t.Errorf("an Android card's corner is %s", got)
	}
	if got := rgb(get("word", "ios", "light", 1), 0, 0); got != "#d6c6fb/255" {
		t.Errorf("iOS rounds the corners itself, the picture has %s", got)
	}
	if day, night := rgb(get("word", "ios", "light", 1), 200, 250), rgb(get("word", "ios", "dark", 1), 200, 250); day == night {
		t.Error("the dark theme looks like the light one")
	}
	photo, dark := rgb(get("photo", "ios", "light", 1), 170, 100), rgb(get("photo", "ios", "dark", 1), 170, 100)
	if photo != "#c86432/255" || dark != "#a45229/255" {
		t.Errorf("a photo is %s by day and %s at night", photo, dark)
	}
}

func TestALargePhotoTakesLittleMoreThanItself(t *testing.T) {
	const side, shown, most = 4096, 2048, 24 << 20
	var photo bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.NoCompression}).Encode(&photo, image.NewNRGBA(image.Rect(0, 0, shown, shown))); err != nil {
		t.Fatal(err)
	}
	data := photo.Bytes()
	box := image.Rect(0, 0, 720, 720)
	c := &canvas{ctx: t.Context(), img: image.NewRGBA(box), k: 2, photos: func(context.Context, string) ([]byte, error) { return data, nil }}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	c.photo(picture{Src: "a", FX: 50, FY: 50, W: 360, H: 360}, c.round(0, 0, 360, 360, 0), box, 0)
	runtime.ReadMemStats(&after)
	if got := after.TotalAlloc - before.TotalAlloc; got < 4*shown*shown || got > most {
		t.Errorf("one photo allocates %d KiB", got>>10)
	}
	for _, c := range []struct {
		image.Config
		fits bool
	}{
		{image.Config{ColorModel: color.NRGBAModel, Width: side, Height: side}, true},
		{image.Config{ColorModel: color.YCbCrModel, Width: side, Height: side}, true},
		{image.Config{ColorModel: color.NRGBA64Model, Width: side, Height: side}, false},
		{image.Config{ColorModel: color.RGBA64Model, Width: side, Height: side / 2}, true},
		{image.Config{ColorModel: color.NRGBAModel, Width: side, Height: side + 1}, false},
		{image.Config{ColorModel: color.GrayModel, Width: math.MaxInt, Height: math.MaxInt}, false},
		{image.Config{ColorModel: color.GrayModel}, false},
	} {
		if fits := weight(c.Config) <= maxPhoto; fits != c.fits {
			t.Errorf("%d by %d fits: %t", c.Width, c.Height, fits)
		}
	}
}

func TestAPhotoIsResampledAsTheLibraryDoes(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 211, 157))
	rnd := rand.New(rand.NewPCG(1, 2))
	for y := range 157 {
		for x := range 211 {
			src.SetNRGBA(x, y, color.NRGBA{R: uint8(x), G: uint8(y), B: uint8(rnd.IntN(256)), A: uint8(155 + rnd.IntN(101))})
		}
	}
	for _, size := range []image.Point{{50, 40}, {211, 157}, {600, 450}, {7, 90}} {
		whole := image.Rectangle{Max: size}
		want := image.NewRGBA(whole)
		draw.CatmullRom.Scale(want, whole, src, src.Rect, draw.Src, nil)
		cut := image.Rect(size.X/4, size.Y/4, size.X, size.Y*3/4)
		got := resample(t.Context(), src, cut, 0, 0, float64(size.X)/211, float64(size.Y)/157)
		if got.Rect != cut {
			t.Fatalf("%v", got.Rect)
		}
		for y := cut.Min.Y; y < cut.Max.Y; y++ {
			for x := cut.Min.X; x < cut.Max.X; x++ {
				a, b := got.RGBAAt(x, y), want.RGBAAt(x, y)
				for _, d := range []int{int(a.R) - int(b.R), int(a.G) - int(b.G), int(a.B) - int(b.B), int(a.A) - int(b.A)} {
					if d < -2 || d > 2 {
						t.Fatalf("%v at %d,%d: %v, the library has %v", size, x, y, a, b)
					}
				}
			}
		}
	}
	if edge := resample(t.Context(), src, image.Rect(0, 0, 40, 40), 0.4, 0.4, 0.18, 0.18); edge.RGBAAt(0, 0).A == 0 || edge.RGBAAt(39, 0).A != 0 {
		t.Error("the edge of a photo between two pixels is lost")
	}
	gap := resample(t.Context(), src, image.Rect(-10, 0, 300, 10), 0, 0, 1, 1)
	if gap.RGBAAt(-5, 5).A != 0 || gap.RGBAAt(250, 5).A != 0 || gap.RGBAAt(100, 5).A == 0 {
		t.Error("a photo is drawn outside itself")
	}
}

func TestACodeIsDrawnInWholePixels(t *testing.T) {
	r := patient(nil)
	data, err := r.PNG(t.Context(), Request{Widget: drawn(t)["code"], Platform: "ios", Size: "s", Theme: "dark", Scale: 3, Now: at})
	if err != nil {
		t.Fatal(err)
	}
	img := decode(t, data)
	for y := range img.Bounds().Dy() {
		for x := range img.Bounds().Dx() {
			if c := rgb(img, x, y); c != "#ffffff/255" && c != "#000000/255" {
				t.Fatalf("%d,%d is %s", x, y, c)
			}
		}
	}
}

func TestTheTagNamesThePicture(t *testing.T) {
	all := drawn(t)
	base := Request{Widget: all["word"], Platform: "android", Size: "l", Theme: "light", Scale: 2, Now: at}
	later := base
	later.Now = at.Add(time.Hour)
	if base.Tag() != later.Tag() {
		t.Error("the clock changed a widget without a timer")
	}
	for name, change := range map[string]func(*Request){
		"widget": func(r *Request) { r.Widget = all["moon"] }, "platform": func(r *Request) { r.Platform = "ios" },
		"size": func(r *Request) { r.Size = "m" }, "theme": func(r *Request) { r.Theme = "dark" }, "scale": func(r *Request) { r.Scale = 3 },
	} {
		other := base
		change(&other)
		if other.Tag() == base.Tag() {
			t.Errorf("another %s has the same tag", name)
		}
	}
	timer := base
	timer.Widget = all["washer"]
	next := timer
	next.Now = at.Add(time.Minute)
	if timer.Tag() == next.Tag() {
		t.Error("a timer stands still")
	}
}

func TestPicturesAreKeptWithinBounds(t *testing.T) {
	r := patient(nil)
	req := Request{Widget: drawn(t)["word"], Platform: "ios", Size: "s", Theme: "light", Scale: 1, Now: at}
	first, err := r.PNG(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	again, err := r.PNG(t.Context(), req)
	if err != nil || &first[0] != &again[0] {
		t.Fatalf("drawn twice: %v", err)
	}
	for i := range 3 * maxKeptCount {
		r.keep(strconv.Itoa(i), make([]byte, maxKept/40))
	}
	if r.bytes > maxKept || r.order.Len() > maxKeptCount || len(r.byTag) != r.order.Len() {
		t.Fatalf("%d bytes in %d pictures", r.bytes, r.order.Len())
	}
}

func TestAPictureWithoutAPhotoIsDrawnAgain(t *testing.T) {
	good := picturesOf(t, color.White)
	fails := true
	r := patient(func(ctx context.Context, src string) ([]byte, error) {
		if fails {
			return nil, errors.New("the disk is busy")
		}
		return good(ctx, src)
	})
	req := Request{Widget: drawn(t)["photo"], Platform: "ios", Size: "l", Theme: "light", Scale: 1, Now: at}
	without, err := r.PNG(t.Context(), req)
	if !errors.Is(err, ErrPartial) {
		t.Fatal(err)
	}
	decode(t, without)
	fails = false
	with, err := r.PNG(t.Context(), req)
	if err != nil || rgb(decode(t, with), 170, 100) != "#ffffff/255" {
		t.Fatalf("the photo stays away: %v", err)
	}
}

func TestTheQueueIsBounded(t *testing.T) {
	r := patient(nil)
	r.turn <- struct{}{}
	req := Request{Widget: drawn(t)["word"], Platform: "ios", Size: "s", Theme: "light", Scale: 1, Now: at}
	ctx, cancel := context.WithCancel(t.Context())
	errs := make(chan error, 3*maxWaiting)
	for range 3 * maxWaiting {
		go func() {
			_, err := r.PNG(ctx, req)
			errs <- err
		}()
	}
	for range 2 * maxWaiting {
		if err := <-errs; !errors.Is(err, ErrBusy) {
			t.Fatal(err)
		}
	}
	cancel()
	for range maxWaiting {
		if err := <-errs; !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	}
}

func TestHostileInputIsRefusedNotFatal(t *testing.T) {
	r := patient(func(context.Context, string) ([]byte, error) { return []byte("not a picture"), nil })
	good := Request{Platform: "ios", Size: "s", Theme: "light", Scale: 1, Now: at}
	for _, w := range []string{``, `{`, `null`, `[]`, `{"blocks":1}`, `{"title":"a"}`} {
		req := good
		req.Widget = []byte(w)
		if _, err := r.PNG(t.Context(), req); !errors.Is(err, ErrInvalid) {
			t.Errorf("%q: %v", w, err)
		}
	}
	for _, change := range []func(*Request){
		func(r *Request) { r.Scale = MaxScale + 1 }, func(r *Request) { r.Scale = 0 }, func(r *Request) { r.Size = "w" },
		func(r *Request) { r.Platform = "web" }, func(r *Request) { r.Theme = "" },
	} {
		req := good
		req.Widget = []byte(`{"version":1,"id":"a","title":"a","blocks":[]}`)
		change(&req)
		if _, err := r.PNG(t.Context(), req); !errors.Is(err, ErrInvalid) {
			t.Errorf("%+v: %v", req, err)
		}
	}
	long := strings.Repeat("слово 今日 👩‍👩‍👧 ", 30)
	js, _ := json.Marshal(map[string]any{"version": 1, "id": "a", "title": long, "face": map[string]any{"title": long, "detail": long}, "blocks": []any{}})
	req := good
	req.Widget = js
	if _, err := r.PNG(t.Context(), req); err != nil {
		t.Error(err)
	}
}

func TestALayoutThatTakesTooLongIsStopped(t *testing.T) {
	if r := New(nil); r.whole != maxTime || r.layout != maxLayout {
		t.Fatalf("a renderer waits %v and %v", r.whole, r.layout)
	}
	word := Request{Widget: drawn(t)["word"], Platform: "ios", Size: "l", Theme: "light", Scale: 1, Now: at}
	want, err := layoutJSON(word, patience)
	if err != nil {
		t.Fatal(err)
	}
	stopped := false
	for range 1000 {
		if _, err = layoutJSON(word, 0); err != nil {
			stopped = true
			break
		}
	}
	if !stopped || !errors.Is(err, ErrInvalid) {
		t.Fatalf("no limit stops a layout: %v", err)
	}
	if got, err := layoutJSON(word, patience); err != nil || got != want {
		t.Fatalf("a stopped layout spoils the next: %v", err)
	}
}

func TestTextIsWrappedAndCut(t *testing.T) {
	f := newFonts()
	s := style{size: 15, track: -0.1, weight: 400}
	for _, value := range []string{
		"Съешь ещё этих мягких французских булок, да выпей чаю", "今日の予定は会議が三つあります。午後は買い物", "오늘 회의가 세 개 있습니다",
		"Donaudampfschifffahrtsgesellschaftskapitän", "👩‍👩‍👧👩‍👩‍👧👩‍👩‍👧👩‍👩‍👧👩‍👩‍👧👩‍👩‍👧👩‍👩‍👧👩‍👩‍👧",
	} {
		lines := f.layout(value, s, 100, 2)
		if len(lines) != 2 {
			t.Errorf("%q takes %d lines", value, len(lines))
		}
		for _, l := range lines {
			if l.w > 101 {
				t.Errorf("%q is %.1f wide", value, l.w)
			}
			for _, g := range l.glyphs {
				if g.id == 0 {
					t.Errorf("%q has a character no font has", value)
				}
			}
		}
	}
	if got := f.layout(" \u202e\n ", s, 100, 1); got != nil {
		t.Errorf("nothing to see is %d lines", len(got))
	}
}

func FuzzPNG(f *testing.F) {
	all := drawn(f)
	for _, name := range []string{"word", "ride", "photo", "own", "classic", "washer"} {
		f.Add([]byte(all[name]))
	}
	photos := picturesOf(f, color.White)
	f.Fuzz(func(t *testing.T, w []byte) {
		if len(w) > 16<<10 {
			return
		}
		r := patient(photos)
		data, err := r.PNG(t.Context(), Request{Widget: w, Platform: "android", Size: "m", Theme: "dark", Scale: 1, Now: at})
		if err == nil {
			decode(t, data)
		}
	})
}

func FuzzTrace(f *testing.F) {
	for _, d := range []string{"M0 0L10 10H4V2Z", "m1 1c2 2 3 3 4 4s5 5 6 6q1 1 2 2t3 3a4 5 30 1 0 9 9z", "M0 0A0 0 0 0 0 0 0"} {
		f.Add(d)
	}
	f.Fuzz(func(t *testing.T, d string) {
		img := image.NewRGBA(image.Rect(0, 0, 64, 64))
		c := &canvas{ctx: t.Context(), img: img, k: 1}
		lines := trace(d, matrix{a: 0.25, d: 0.25})
		c.paint(polygons(lines), img.Rect, color.NRGBA{A: 255}, 1, true, false)
		c.paint(stroked(dashed(lines, []float64{1, 7}), 3), img.Rect, color.NRGBA{A: 255}, 1, false, false)
	})
}

func BenchmarkPNG(b *testing.B) {
	all := drawn(b)
	photos := picturesOf(b, color.White)
	for _, scale := range []int{1, 3} {
		b.Run(fmt.Sprint("x", scale), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if _, err := patient(photos).PNG(b.Context(), Request{Widget: all["ride"], Platform: "android", Size: "l", Theme: "light", Scale: scale, Now: at}); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
