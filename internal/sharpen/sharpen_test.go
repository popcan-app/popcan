package sharpen_test

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"math"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	xdraw "golang.org/x/image/draw"

	"github.com/popcan-app/popcan/internal/assets"
	"github.com/popcan-app/popcan/internal/sharpen"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
)

const pkg = "com.example.shop"

func photo(w, h int, seed float64) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			fx, fy := float64(x)/float64(w), float64(y)/float64(h)
			r := 128 + 100*math.Sin(fx*7*seed+fy*3)
			g := 128 + 90*math.Cos(fy*9+seed*fx*2)
			b := 128 + 80*math.Sin((fx+fy)*5*seed)
			if math.Hypot(fx-0.2-0.1*math.Mod(seed, 3), fy-0.6) < 0.15 {
				r, g, b = 240, 40, 40
			}
			img.SetRGBA(x, y, color.RGBA{uint8(r), uint8(g), uint8(b), 255})
		}
	}
	return img
}

func encode(t testing.TB, img image.Image, format string) []byte {
	var b bytes.Buffer
	var err error
	if format == "png" {
		err = png.Encode(&b, img)
	} else {
		err = jpeg.Encode(&b, img, &jpeg.Options{Quality: 90})
	}
	if err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func scaled(src image.Image, r image.Rectangle, w, h int) *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	xdraw.BiLinear.Scale(dst, dst.Bounds(), src, r, xdraw.Src, nil)
	return dst
}

type file struct {
	sharpen.Entry
	make func() []byte
}

type fakeDevice struct {
	mu     sync.Mutex
	top    string
	user   int
	files  []file
	reads  atomic.Int64
	lists  atomic.Int64
	probed atomic.Int64
	fail   error
	max    int
	gone   map[string]bool
}

func (d *fakeDevice) TopApp(context.Context, int) (string, int, error) {
	return d.top, d.user, nil
}

func (d *fakeDevice) Images(_ context.Context, p string, _ int, since int64, limit int) (sharpen.Listing, error) {
	d.lists.Add(1)
	if d.fail != nil {
		return sharpen.Listing{}, d.fail
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	var out sharpen.Listing
	for _, f := range d.files {
		e := f.Entry
		if e.Mtime >= since {
			e.Probed = true
			d.probed.Add(1)
		} else {
			e.Format, e.Width, e.Height, e.Offset = "", 0, 0, 0
		}
		out.Entries = append(out.Entries, e)
	}
	slices.SortFunc(out.Entries, func(a, b sharpen.Entry) int { return cmp.Compare(b.Mtime, a.Mtime) })
	if d.max > 0 {
		limit = min(limit, d.max)
	}
	if len(out.Entries) > limit {
		out.Entries, out.Truncated = out.Entries[:limit], true
	}
	return out, nil
}

func (d *fakeDevice) Image(_ context.Context, _ string, _ int, path string, offset int64) ([]byte, error) {
	d.reads.Add(1)
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, f := range d.files {
		if f.Path == path && !d.gone[path] {
			return f.make()[offset:], nil
		}
	}
	return nil, sharpen.ErrGone
}

func (d *fakeDevice) add(path string, mtime int64, data []byte, offset int) {
	cfg, format, _ := image.DecodeConfig(bytes.NewReader(data))
	full := append(bytes.Repeat([]byte{'h'}, offset), data...)
	d.files = append(d.files, file{Path: path, Size: int64(len(full)), Mtime: mtime, Format: format, Width: cfg.Width, Height: cfg.Height, Offset: int64(offset), make: func() []byte { return full }})
}

type env struct {
	svc    *sharpen.Service
	assets *assets.Service
	dev    *fakeDevice
	q      *db.Queries
	st     *store.Store
	now    time.Time
	stop   func()
}

func setup(t testing.TB, dev *fakeDevice, allowed bool) *env {
	return setupRows(t, dev, allowed, 0)
}

func setupRows(t testing.TB, dev *fakeDevice, allowed bool, maxRows int64) *env {
	ctx := context.Background()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	e := &env{dev: dev, q: st.Q, st: st, now: time.UnixMilli(1_800_000_000_000)}
	clock := func() time.Time { return e.now }
	a, err := assets.New(filepath.Join(t.TempDir(), "assets"), st.Q, clock)
	if err != nil {
		t.Fatal(err)
	}
	e.assets = a
	e.svc = sharpen.New(sharpen.Options{
		Device: dev, Assets: a, Q: st.Q, Now: clock, Wait: 5 * time.Minute, JobTime: 5 * time.Minute,
		Allowed: func(context.Context, string, int) bool { return allowed },
		Pause:   func(context.Context, time.Duration) {},
		MaxRows: maxRows,
	})
	rctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { e.svc.Run(rctx); close(done) }()
	e.stop = func() { cancel(); <-done; _ = st.Close() }
	if tt, ok := t.(interface{ Cleanup(func()) }); ok {
		tt.Cleanup(e.stop)
	}
	return e
}

func (e *env) save(t testing.TB, crop image.Image) assets.Asset {
	a, err := e.assets.Save(context.Background(), "agent:builtin", encode(t, crop, "png"))
	if err != nil {
		t.Fatal(err)
	}
	b := crop.Bounds()
	return e.svc.Request(context.Background(), sharpen.Job{Asset: a.ID, Owner: "agent:builtin", Width: b.Dx(), Height: b.Dy()}, a)
}

func withBadge(img *image.RGBA) *image.RGBA {
	b := img.Bounds()
	draw.Draw(img, image.Rect(b.Max.X-b.Dx()/5, 0, b.Max.X, b.Dy()/8), image.NewUniform(color.RGBA{255, 200, 0, 255}), image.Point{}, draw.Src)
	return img
}

func TestUpgradesACropFromTheAppCache(t *testing.T) {
	orig := photo(480, 360, 1.3)
	dev := &fakeDevice{top: pkg}
	dev.add("data/cache/image_manager_disk_cache/a.0", 1_799_999_000_000, encode(t, orig, "jpeg"), 0)
	dev.add("data/app_webview/Default/HTTP Cache/Cache_Data/b_0", 1_799_999_100_000, encode(t, photo(320, 240, 2.7), "jpeg"), 77)
	dev.add("data/cache/image_manager_disk_cache/small.0", 1_799_999_200_000, encode(t, scaled(orig, orig.Bounds(), 240, 180), "png"), 0)
	e := setup(t, dev, true)

	a := e.save(t, withBadge(scaled(orig, orig.Bounds(), 240, 180)))
	if a.Upgrade != assets.UpgradeDone || a.Width != 480 || a.Height != 360 || a.UpgradedFrom == nil || *a.UpgradedFrom != (assets.Size{Width: 240, Height: 180}) {
		t.Fatalf("asset %+v", a)
	}
	_, raw, err := e.assets.Read(context.Background(), a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if cfg, format, err := image.DecodeConfig(bytes.NewReader(raw)); err != nil || format != "jpeg" || cfg.Width != 480 {
		t.Fatalf("stored %s %+v %v", format, cfg, err)
	}

	reads := dev.reads.Load()
	e.now = e.now.Add(time.Hour)
	b := e.save(t, scaled(orig, image.Rect(60, 0, 420, 360), 180, 180))
	if b.Upgrade != assets.UpgradeDone || b.Width < 350 || b.Width > 370 || b.Height != 360 {
		t.Fatalf("centre crop %+v", b)
	}
	if got := dev.reads.Load() - reads; got > sharpen.Verified {
		t.Fatalf("the second look read %d files, the index should have spared them", got)
	}
	if dev.probed.Load() != 4 {
		t.Fatalf("files probed %d times, want all on the first listing and then only the newest minute's", dev.probed.Load())
	}
}

func cutout(w, h int, seed float64) *image.NRGBA {
	src := photo(w, h, seed)
	img := image.NewNRGBA(src.Bounds())
	for y := range h {
		for x := range w {
			if math.Abs(float64(x)/float64(w)-0.5) < 0.2 && math.Abs(float64(y)/float64(h)-0.5) < 0.35 {
				c := src.RGBAAt(x, y)
				img.SetNRGBA(x, y, color.NRGBA{c.R, c.G, c.B, 255})
			}
		}
	}
	return img
}

func offerCard(pic image.Image) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, 352, 278))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	xdraw.BiLinear.Scale(img, image.Rect(5, 18, 346, 210), pic, pic.Bounds(), xdraw.Over, nil)
	for y := range 278 {
		for x := range 352 {
			dx, dy := float64(x-105), float64(y-264)
			if math.Hypot(dx, dy) < 82*(1+0.07*math.Sin(10*math.Atan2(dy, dx))) {
				img.SetRGBA(x, y, color.RGBA{185, 0, 0, 255})
				if dy > -36 && dy < -6 && math.Abs(dx) < 60 && int(dx+82)/14%2 == 0 {
					img.SetRGBA(x, y, color.RGBA{255, 255, 255, 255})
				}
			}
		}
	}
	return img
}

func TestUpgradesAnOfferUnderAPriceBadge(t *testing.T) {
	orig := cutout(1280, 720, 1.3)
	dev := &fakeDevice{top: pkg}
	dev.add("data/cache/image_manager_disk_cache/offer.0", 1_799_999_000_000, encode(t, orig, "png"), 0)
	dev.add("data/cache/image_manager_disk_cache/other.0", 1_799_999_100_000, encode(t, cutout(1280, 720, 2.9), "png"), 0)
	e := setup(t, dev, true)
	if a := e.save(t, offerCard(orig)); a.Upgrade != assets.UpgradeDone || a.Width != 1280 || a.Height != 720 {
		t.Fatalf("%+v", a)
	}
	if a := e.save(t, offerCard(cutout(1280, 720, 4.1))); a.Upgrade != assets.UpgradeKept {
		t.Fatalf("another offer was upgraded: %+v", a)
	}
}

func TestKeepsTheCropWithoutAMatch(t *testing.T) {
	dev := &fakeDevice{top: pkg}
	dev.add("data/cache/a.0", 1_799_999_000_000, encode(t, photo(480, 360, 2.9), "jpeg"), 0)
	e := setup(t, dev, true)
	a := e.save(t, scaled(photo(480, 360, 1.3), image.Rect(0, 0, 480, 360), 240, 180))
	if a.Upgrade != assets.UpgradeKept || a.Width != 240 || a.UpgradedFrom != nil {
		t.Fatalf("%+v", a)
	}
}

func TestLooksAgainAfterAMatcherUpgrade(t *testing.T) {
	orig := photo(480, 360, 1.3)
	crop := scaled(orig, orig.Bounds(), 240, 180)
	dev := &fakeDevice{top: pkg}
	dev.add("data/cache/a.0", 1_799_999_000_000, encode(t, photo(480, 360, 2.9), "jpeg"), 0)
	e := setup(t, dev, true)
	if a := e.save(t, crop); a.Upgrade != assets.UpgradeKept {
		t.Fatalf("%+v", a)
	}
	dev.add("data/cache/b.0", 1_799_999_001_000, encode(t, orig, "jpeg"), 0)
	e.now = e.now.Add(time.Hour)
	if a := e.save(t, crop); a.Upgrade != assets.UpgradeKept || dev.lists.Load() != 1 {
		t.Fatalf("a crop kept by this matcher was looked at again: %+v, %d listings", a, dev.lists.Load())
	}
	if _, err := e.st.DB.Exec("UPDATE assets SET upgrade_matcher = 0"); err != nil {
		t.Fatal(err)
	}
	if a := e.save(t, crop); a.Upgrade != assets.UpgradeDone || a.Width != 480 {
		t.Fatalf("a crop kept by an older matcher was not looked at again: %+v", a)
	}
}

func TestOnlyWhereAllowed(t *testing.T) {
	orig := photo(480, 360, 1.3)
	dev := &fakeDevice{top: pkg}
	dev.add("data/cache/a.0", 1_799_999_000_000, encode(t, orig, "jpeg"), 0)
	e := setup(t, dev, false)
	a := e.save(t, scaled(orig, orig.Bounds(), 240, 180))
	if a.Upgrade != "" || dev.lists.Load() != 0 {
		t.Fatalf("%+v, %d listings", a, dev.lists.Load())
	}
	dev.top = ""
	e2 := setup(t, dev, true)
	if a := e2.save(t, scaled(orig, orig.Bounds(), 120, 90)); a.Upgrade != "" {
		t.Fatalf("no top app: %+v", a)
	}
}

func TestDeviceWithoutTheMethod(t *testing.T) {
	dev := &fakeDevice{top: pkg, fail: sharpen.ErrUnsupported}
	e := setup(t, dev, true)
	a := e.save(t, scaled(photo(480, 360, 1.3), image.Rect(0, 0, 480, 360), 240, 180))
	if a.Upgrade != assets.UpgradeKept {
		t.Fatalf("%+v", a)
	}
}

func (e *env) paths(t *testing.T) []string {
	rows, err := e.q.ListAppImages(context.Background(), db.ListAppImagesParams{Package: pkg, UserID: int64(e.dev.user)})
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, r := range rows {
		out = append(out, r.Path)
	}
	return out
}

func TestDeviceClockBehindTheServer(t *testing.T) {
	dev := &fakeDevice{top: pkg}
	behind := int64(1_800_000_000_000 - 24*3600*1000)
	dev.add("data/cache/a.0", behind, encode(t, photo(480, 360, 2.9), "jpeg"), 0)
	e := setup(t, dev, true)
	if a := e.save(t, scaled(photo(480, 360, 4.1), image.Rect(0, 0, 480, 360), 240, 180)); a.Upgrade != assets.UpgradeKept {
		t.Fatalf("%+v", a)
	}
	orig := photo(480, 360, 1.3)
	dev.add("data/cache/b.0", behind+10_000, encode(t, orig, "jpeg"), 0)
	e.now = e.now.Add(time.Hour)
	if a := e.save(t, scaled(orig, orig.Bounds(), 240, 180)); a.Upgrade != assets.UpgradeDone {
		t.Fatalf("a picture cached after the last look was missed: %+v", a)
	}
}

func TestTruncatedListingDropsGoneFiles(t *testing.T) {
	dev := &fakeDevice{top: pkg, max: 2}
	for i, seed := range []float64{2.1, 3.3, 4.7} {
		dev.add(fmt.Sprintf("data/cache/%d.0", i), 1_799_999_000_000+int64(i)*1000, encode(t, photo(160, 120, seed), "jpeg"), 0)
	}
	e := setup(t, dev, true)
	e.save(t, scaled(photo(480, 360, 9.9), image.Rect(0, 0, 480, 360), 120, 90))
	if got := e.paths(t); !slices.Equal(got, []string{"data/cache/2.0", "data/cache/1.0"}) {
		t.Fatalf("first index %v", got)
	}
	dev.files = slices.DeleteFunc(dev.files, func(f file) bool { return f.Path == "data/cache/2.0" })
	dev.add("data/cache/3.0", 1_799_999_005_000, encode(t, photo(160, 120, 5.3), "jpeg"), 0)
	e.now = e.now.Add(time.Hour)
	e.save(t, scaled(photo(480, 360, 8.8), image.Rect(0, 0, 480, 360), 120, 90))
	if got := e.paths(t); !slices.Equal(got, []string{"data/cache/3.0", "data/cache/1.0"}) {
		t.Fatalf("index after a truncated listing %v", got)
	}
}

func TestTrimsTheOnlyApp(t *testing.T) {
	dev := &fakeDevice{top: pkg}
	for i, seed := range []float64{2.1, 3.3, 4.7, 5.9} {
		dev.add(fmt.Sprintf("data/cache/%d.0", i), 1_799_999_000_000+int64(i)*1000, encode(t, photo(160, 120, seed), "jpeg"), 0)
	}
	e := setupRows(t, dev, true, 2)
	e.save(t, scaled(photo(480, 360, 9.9), image.Rect(0, 0, 480, 360), 120, 90))
	if got := e.paths(t); !slices.Equal(got, []string{"data/cache/3.0", "data/cache/2.0"}) {
		t.Fatalf("index %v", got)
	}
}

func TestDropsAFileThatIsGone(t *testing.T) {
	orig := photo(480, 360, 1.3)
	dev := &fakeDevice{top: pkg, gone: map[string]bool{}}
	dev.add("data/cache/a.0", 1_799_999_000_000, encode(t, orig, "jpeg"), 0)
	e := setup(t, dev, true)
	if a := e.save(t, scaled(orig, orig.Bounds(), 240, 180)); a.Upgrade != assets.UpgradeDone {
		t.Fatalf("%+v", a)
	}
	dev.gone["data/cache/a.0"] = true
	e.now = e.now.Add(time.Hour)
	if a := e.save(t, scaled(orig, image.Rect(0, 0, 360, 360), 180, 180)); a.Upgrade != assets.UpgradeKept {
		t.Fatalf("%+v", a)
	}
	if got := e.paths(t); len(got) != 0 {
		t.Fatalf("a file the device no longer has stays indexed: %v", got)
	}
}

func TestSkipsCopiesLargerThanAnAsset(t *testing.T) {
	orig := photo(960, 720, 1.3)
	dev := &fakeDevice{top: pkg}
	dev.add("data/cache/huge.0", 1_799_999_000_000, encode(t, scaled(orig, orig.Bounds(), 4400, 3300), "jpeg"), 0)
	dev.add("data/cache/fits.0", 1_799_999_001_000, encode(t, orig, "jpeg"), 0)
	e := setup(t, dev, true)
	if a := e.save(t, scaled(orig, orig.Bounds(), 240, 180)); a.Upgrade != assets.UpgradeDone || a.Width != 960 {
		t.Fatalf("%+v", a)
	}
}

func TestOnlyTheOwnersAsset(t *testing.T) {
	orig := photo(480, 360, 1.3)
	dev := &fakeDevice{top: pkg}
	dev.add("data/cache/a.0", 1_799_999_000_000, encode(t, orig, "jpeg"), 0)
	e := setup(t, dev, true)
	a, err := e.assets.Save(context.Background(), "user:other", encode(t, scaled(orig, orig.Bounds(), 240, 180), "png"))
	if err != nil {
		t.Fatal(err)
	}
	if got := e.svc.Request(context.Background(), sharpen.Job{Asset: a.ID, Owner: "agent:builtin", Width: 240, Height: 180}, a); got.Upgrade != "" || dev.lists.Load() != 0 {
		t.Fatalf("another owner's asset was looked at: %+v", got)
	}
}

func TestProfileIndexIsolationAndClear(t *testing.T) {
	orig0 := photo(480, 360, 1.3)
	orig10 := photo(480, 360, 2.5)
	dev := &fakeDevice{top: pkg, user: 0}
	dev.add("data/cache/p0.0", 1_799_999_000_000, encode(t, orig0, "jpeg"), 0)
	e := setup(t, dev, true)
	if a := e.save(t, scaled(orig0, orig0.Bounds(), 240, 180)); a.Upgrade != assets.UpgradeDone {
		t.Fatalf("user 0: %+v", a)
	}
	dev.user = 10
	dev.files = nil
	dev.add("data/cache/p10.0", 1_799_999_001_000, encode(t, orig10, "jpeg"), 0)
	if a := e.save(t, scaled(orig10, orig10.Bounds(), 240, 180)); a.Upgrade != assets.UpgradeDone {
		t.Fatalf("user 10: %+v", a)
	}
	if got := e.paths(t); !slices.Equal(got, []string{"data/cache/p10.0"}) {
		t.Fatalf("user 10 paths %v", got)
	}
	dev.user = 0
	if got := e.paths(t); !slices.Equal(got, []string{"data/cache/p0.0"}) {
		t.Fatalf("user 0 paths %v", got)
	}
	if err := e.svc.Clear(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n, err := e.q.CountAppImages(context.Background()); err != nil || n != 0 {
		t.Fatalf("after clear: n=%d err=%v", n, err)
	}
}

func pattern(w, h, seed int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			v := (x*(seed%7+1) + y*(seed%5+2) + (x*y)/(seed%11+3)) & 0xff
			img.SetRGBA(x, y, color.RGBA{uint8(v), uint8(255 - v), uint8(v ^ seed), 255})
		}
	}
	return img
}

func bigCache(t testing.TB, n int) *fakeDevice {
	dev := &fakeDevice{top: pkg}
	for i := range n {
		w, h := 120+(i*37)%180, 90+(i*53)%140
		data := sync.OnceValue(func() []byte { return encode(t, pattern(w, h, i), "jpeg") })
		dev.files = append(dev.files, file{
			Path: fmt.Sprintf("data/cache/image_manager_disk_cache/%04d.0", i), Size: int64(w * h / 4), Mtime: 1_799_000_000_000 + int64(i)*1000, Format: "jpeg", Width: w, Height: h,
			make: data,
		})
	}
	return dev
}

// TestBoundedOnALargeCache: a cache of 2000 pictures, none of them the crop's. One look
// reads and decodes at most HashPerJob pictures and BytesPerJob bytes, and the heap
// stays within a few decoded pictures; later looks continue where it stopped.
func TestBoundedOnALargeCache(t *testing.T) {
	if testing.Short() {
		t.Skip("decodes hundreds of pictures")
	}
	dev := bigCache(t, 2000)
	e := setup(t, dev, true)
	crop := scaled(photo(480, 360, 11.3), image.Rect(0, 0, 480, 360), 100, 75)

	var peak atomic.Uint64
	stop := make(chan struct{})
	sampled := make(chan struct{})
	runtime.GC()
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	base := ms.HeapAlloc
	go func() {
		defer close(sampled)
		var m runtime.MemStats
		for {
			select {
			case <-stop:
				return
			case <-time.After(2 * time.Millisecond):
				runtime.ReadMemStats(&m)
				if m.HeapAlloc > peak.Load() {
					peak.Store(m.HeapAlloc)
				}
			}
		}
	}()
	a := e.save(t, crop)
	close(stop)
	<-sampled
	st := e.svc.Stats()
	if a.Upgrade != assets.UpgradeKept {
		t.Fatalf("%+v", a)
	}
	if st.Listed != 2000 || st.Hashed > sharpen.HashPerJob || st.Read > sharpen.BytesPerJob+sharpen.MaxFileBytes || dev.reads.Load() > sharpen.HashPerJob+sharpen.Verified || st.Verified > sharpen.VerifyPerJob {
		t.Fatalf("one look did too much: %+v, %d reads", st, dev.reads.Load())
	}
	if grown := int64(peak.Load()) - int64(base); grown > 96<<20 {
		t.Fatalf("heap grew by %d MiB", grown>>20)
	}
	t.Logf("first look: %+v, heap +%d MiB", st, (int64(peak.Load())-int64(base))>>20)

	e.now = e.now.Add(time.Minute)
	e.save(t, scaled(photo(480, 360, 13.1), image.Rect(0, 0, 480, 360), 100, 75))
	next := e.svc.Stats()
	if next.Hashed != 2*st.Hashed || next.Listed != 4000 || dev.probed.Load() > 2000+2*60 {
		t.Fatalf("the second look did not continue where the first stopped: %+v, %d probed", next, dev.probed.Load())
	}
}

// BenchmarkWarmLook2000 is one look against an indexed cache of 2000 pictures: a listing,
// the index's distances and at most Verified reads.
func BenchmarkWarmLook2000(b *testing.B) {
	dev := bigCache(b, 2000)
	e := setup(b, dev, true)
	defer e.stop()
	for i := range 2000/sharpen.HashPerJob + 1 {
		e.now = e.now.Add(time.Minute)
		e.save(b, scaled(photo(480, 360, 11.3+float64(i)), image.Rect(0, 0, 480, 360), 100, 75))
	}
	if e.svc.Stats().Hashed != 2000 {
		b.Fatalf("hashed %d of 2000", e.svc.Stats().Hashed)
	}
	crops := make([]image.Image, 64)
	for i := range crops {
		crops[i] = scaled(photo(480, 360, 20+float64(i)), image.Rect(0, 0, 480, 360), 100, 75)
	}
	reads := dev.reads.Load()
	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		e.now = e.now.Add(time.Minute)
		e.save(b, crops[i%len(crops)])
	}
	b.ReportMetric(float64(dev.reads.Load()-reads)/float64(b.N), "reads/op")
}

// BenchmarkColdLook2000 is the first look at a cache of 2000 pictures: the listing, then
// HashPerJob pictures read, decoded and hashed.
func BenchmarkColdLook2000(b *testing.B) {
	for range b.N {
		b.StopTimer()
		dev := bigCache(b, 2000)
		e := setup(b, dev, true)
		crop := scaled(photo(480, 360, 11.3), image.Rect(0, 0, 480, 360), 100, 75)
		b.StartTimer()
		e.save(b, crop)
		b.StopTimer()
		e.stop()
	}
}
