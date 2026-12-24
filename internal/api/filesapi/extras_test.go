package filesapi

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/appinstall"
	"github.com/popcan-app/popcan/internal/fleet"
)

func pngOf(w, h int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for x := range w {
		img.Set(x, x%h, color.RGBA{R: 200, A: 255})
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

func bombPNG() []byte {
	var b bytes.Buffer
	b.WriteString("\x89PNG\r\n\x1a\n")
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:], 200_000)
	binary.BigEndian.PutUint32(ihdr[4:], 200_000)
	ihdr[8], ihdr[9] = 8, 6
	_ = binary.Write(&b, binary.BigEndian, uint32(len(ihdr)))
	chunk := append([]byte("IHDR"), ihdr...)
	b.Write(chunk)
	_ = binary.Write(&b, binary.BigEndian, crc32.ChecksumIEEE(chunk))
	return b.Bytes()
}

func TestCachedListingWhileStopped(t *testing.T) {
	e := newEnv(t, Options{})
	e.device()
	base := "/api/v1/files"
	var live Listing
	e.json(http.MethodGet, base+"?path="+q("/Download"), "", http.StatusOK, &live)
	e.json(http.MethodPost, "/api/v1/device/stop", "", http.StatusOK, nil)
	var l Listing
	e.json(http.MethodGet, base+"?path="+q("/Download"), "", http.StatusOK, &l)
	if !l.Cached || l.CachedAt == 0 || len(l.Entries) != len(live.Entries) {
		t.Fatalf("cached %+v", l)
	}
	e.json(http.MethodGet, base+"?path="+q("/Pictures"), "", http.StatusConflict, nil)
	e.json(http.MethodPost, base+"/folders", `{"path":"/Download/x"}`, http.StatusConflict, nil)
}

func TestListingCacheIsBounded(t *testing.T) {
	c := newListingCache(2, func() time.Time { return time.UnixMilli(5) })
	for i, p := range []string{"/a", "/b", "/c"} {
		c.put(listingKey{path: p}, Listing{Path: p, Total: i})
	}
	if c.order.Len() != 2 {
		t.Fatalf("%d cached", c.order.Len())
	}
	if _, ok := c.get(listingKey{path: "/a"}, fleet.ErrNotRunning); ok {
		t.Fatal("oldest listing kept")
	}
	if _, ok := c.get(listingKey{path: "/c"}, io.EOF); ok {
		t.Fatal("cache answered for an error that is not a stopped device")
	}
}

func TestThumbnail(t *testing.T) {
	e := newEnv(t, Options{})
	_, dev := e.device()
	dev.PutFile("/wide.png", pngOf(600, 300))
	dev.PutFile("/notes.txt", []byte("<svg onload=alert(1)>"))
	dev.PutFile("/bomb.png", bombPNG())
	base := "/api/v1/files/thumbnail?path="
	code, hdr, b := e.raw(http.MethodGet, base+q("/wide.png")+"&side=128", nil, 0)
	if code != http.StatusOK || hdr.Get("Content-Type") != "image/jpeg" || hdr.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("%d %v", code, hdr)
	}
	img, err := jpeg.Decode(bytes.NewReader(b))
	if err != nil || img.Bounds().Dx() != 128 || img.Bounds().Dy() != 64 {
		t.Fatalf("thumb %v %v", img.Bounds(), err)
	}
	for _, p := range []string{"/notes.txt", "/bomb.png"} {
		if code, _, _ := e.raw(http.MethodGet, base+q(p), nil, 0); code != http.StatusUnprocessableEntity {
			t.Fatalf("%s: %d", p, code)
		}
	}
	if code, _, _ := e.raw(http.MethodGet, base+q("/wide.png")+"&side=4096", nil, 0); code != http.StatusUnprocessableEntity {
		t.Fatalf("huge side: %d", code)
	}
	if code, _, _ := e.raw(http.MethodGet, base+q("/missing.png"), nil, 0); code != http.StatusNotFound {
		t.Fatalf("missing: %d", code)
	}
}

func TestArchive(t *testing.T) {
	e := newEnv(t, Options{})
	_, dev := e.device()
	dev.PutFile("/Trip/day1/a.txt", []byte("alpha"))
	dev.PutFile("/Trip/b.txt", []byte("beta"))
	dev.PutFile("/c.txt", []byte("gamma"))
	code, hdr, b := e.raw(http.MethodGet, "/api/v1/files/archive?path="+q("/Trip")+"&path="+q("/c.txt")+"&name=Holiday", nil, 0)
	if code != http.StatusOK || hdr.Get("Content-Type") != "application/zip" || !strings.Contains(hdr.Get("Content-Disposition"), "Holiday.zip") {
		t.Fatalf("%d %v", code, hdr)
	}
	zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	var names []string
	for _, f := range zr.File {
		names = append(names, f.Name)
		rc, _ := f.Open()
		data, _ := io.ReadAll(rc)
		_ = rc.Close()
		got[f.Name] = string(data)
	}
	want := []string{"Trip/", "Trip/b.txt", "Trip/day1/", "Trip/day1/a.txt", "c.txt"}
	if !slices.Equal(names, want) || got["Trip/day1/a.txt"] != "alpha" || got["c.txt"] != "gamma" {
		t.Fatalf("%v %v", names, got)
	}
	for _, bad := range []string{"/../c.txt", "/missing", "/"} {
		if code, _, _ := e.raw(http.MethodGet, "/api/v1/files/archive?path="+q(bad), nil, 0); code < 400 {
			t.Fatalf("%s: %d", bad, code)
		}
	}
	e2 := newEnv(t, Options{MaxCopyItems: 2})
	_, dev2 := e2.device()
	dev2.PutFile("/x/1.txt", []byte("1"))
	dev2.PutFile("/x/2.txt", []byte("2"))
	code, _, b = e2.raw(http.MethodGet, "/api/v1/files/archive?path="+q("/x"), nil, 0)
	if _, err := zip.NewReader(bytes.NewReader(b), int64(len(b))); code == http.StatusOK && err == nil {
		t.Fatal("an archive over the item limit looked complete")
	}
}

func TestInstallFromFiles(t *testing.T) {
	var got []byte
	var name string
	failing := false
	e := newEnv(t, Options{Inspect: func(_ context.Context, n string, size int64, body io.Reader) (appinstall.AppFile, error) {
		if failing {
			return appinstall.AppFile{}, appinstall.ErrBusy
		}
		b, err := io.ReadAll(body)
		if err != nil || int64(len(b)) != size {
			t.Errorf("%d of %d bytes: %v", len(b), size, err)
		}
		got, name = b, n
		return appinstall.AppFile{ID: "file_a", Name: n, Size: size, Verdict: appinstall.Fresh, Installable: true}, nil
	}})
	_, dev := e.device()
	apk := bytes.Repeat([]byte{1}, 2048)
	dev.PutFile("/Download/Tool.apk", apk)
	var f appinstall.AppFile
	e.json(http.MethodPost, "/api/v1/files/install", `{"path":"/Download/Tool.apk"}`, http.StatusOK, &f)
	if f.ID != "file_a" || name != "Tool.apk" || !bytes.Equal(got, apk) {
		t.Fatalf("%+v %q %d", f, name, len(got))
	}
	e.json(http.MethodPost, "/api/v1/files/install", `{"path":"/Download"}`, http.StatusUnprocessableEntity, nil)
	e.json(http.MethodPost, "/api/v1/files/install", `{"path":"/../Tool.apk"}`, http.StatusUnprocessableEntity, nil)
	failing = true
	e.json(http.MethodPost, "/api/v1/files/install", `{"path":"/Download/Tool.apk"}`, http.StatusServiceUnavailable, nil)
}
