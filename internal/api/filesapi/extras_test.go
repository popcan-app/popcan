package filesapi

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/devicesapi"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/sharedfiles"
)

func sharedEnv(t *testing.T) *env {
	t.Helper()
	s := sharedfiles.New(sharedfiles.Options{Dir: filepath.Join(t.TempDir(), "shared")})
	t.Cleanup(func() { _ = s.Close() })
	return newEnv(t, Options{Shared: s})
}

func (e *env) put(vol, p string, body []byte) {
	e.T.Helper()
	if code, _, b := e.raw(http.MethodPut, "/api/v1/devices/"+vol+"/files/content?path="+q(p), bytes.NewReader(body), int64(len(body))); code != http.StatusOK {
		e.T.Fatalf("put %s: %d %s", p, code, b)
	}
}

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

func TestSharedVolume(t *testing.T) {
	e := sharedEnv(t)
	id, dev := e.device()
	base := "/api/v1/devices/shared/files"
	e.put("shared", "/Documents/plan.txt", []byte("plan"))
	e.put("shared", "/hello.txt", []byte("hi"))
	var l Listing
	e.json(http.MethodGet, base, "", http.StatusOK, &l)
	if len(l.Entries) != 2 || l.Entries[0].Name != "Documents" || l.Entries[1].Name != "hello.txt" || l.Cached {
		t.Fatalf("%+v", l)
	}
	code, _, b := e.raw(http.MethodGet, base+"/content?path="+q("/Documents/plan.txt"), nil, 0)
	if code != http.StatusOK || string(b) != "plan" {
		t.Fatalf("download %d %q", code, b)
	}
	if code, _, _ := e.raw(http.MethodPut, base+"/content?path="+q("/hello.txt"), strings.NewReader("x"), 1); code != http.StatusConflict {
		t.Fatalf("overwrite without consent: %d", code)
	}
	e.json(http.MethodPost, base+"/rename", `{"path":"/hello.txt","name":"hi.txt"}`, http.StatusOK, nil)
	e.json(http.MethodPost, base+"/folders", `{"path":"/Scans"}`, http.StatusOK, nil)
	var r TransferResult
	e.json(http.MethodPost, base+"/transfer", `{"mode":"copy","paths":["/Documents","/hi.txt"],"toDevice":"`+id+`","toFolder":"/Download"}`, http.StatusOK, &r)
	if len(r.Done) != 2 || len(r.Failed) != 0 {
		t.Fatalf("to device %+v", r)
	}
	if got, ok := dev.FileData("/Download/Documents/plan.txt"); !ok || string(got) != "plan" {
		t.Fatal("folder did not reach the device")
	}
	e.json(http.MethodPost, "/api/v1/devices/"+id+"/files/transfer", `{"mode":"move","paths":["/Download/hi.txt"],"toDevice":"shared","toFolder":"/Scans"}`, http.StatusOK, &r)
	if len(r.Done) != 1 {
		t.Fatalf("to shared %+v", r)
	}
	if _, ok := dev.FileData("/Download/hi.txt"); ok {
		t.Fatal("move left the source")
	}
	e.json(http.MethodGet, base+"/stat?path="+q("/Scans/hi.txt"), "", http.StatusOK, nil)
	var u Usage
	e.json(http.MethodGet, base+"/usage", "", http.StatusOK, &u)
	if !u.Known || u.Used != 8 || u.Total < u.Used {
		t.Fatalf("usage %+v", u)
	}
	e.json(http.MethodDelete, base+"?path="+q("/Scans")+"&recursive=true", "", http.StatusOK, nil)
	e.json(http.MethodGet, base+"?path="+q("/../etc"), "", http.StatusUnprocessableEntity, nil)
	e.json(http.MethodGet, base+"/content?path="+q("/Android/data/x"), "", http.StatusUnprocessableEntity, nil)
}

func TestNoSharedVolume(t *testing.T) {
	e := newEnv(t, Options{})
	e.json(http.MethodGet, "/api/v1/devices/shared/files", "", http.StatusNotFound, nil)
}

func TestCachedListingWhileStopped(t *testing.T) {
	e := newEnv(t, Options{})
	id, _ := e.device()
	base := "/api/v1/devices/" + id + "/files"
	var live Listing
	e.json(http.MethodGet, base+"?path="+q("/Download"), "", http.StatusOK, &live)
	e.json(http.MethodPost, "/api/v1/devices/"+id+"/stop", "", http.StatusOK, nil)
	var l Listing
	e.json(http.MethodGet, base+"?path="+q("/Download"), "", http.StatusOK, &l)
	if !l.Cached || l.CachedAt == 0 || len(l.Entries) != len(live.Entries) {
		t.Fatalf("cached %+v", l)
	}
	e.json(http.MethodGet, base+"?path="+q("/Pictures"), "", http.StatusConflict, nil)
	e.json(http.MethodPost, base+"/folders", `{"path":"/Download/x"}`, http.StatusConflict, nil)
	e.json(http.MethodDelete, "/api/v1/devices/"+id, "", http.StatusNoContent, nil)
	e.json(http.MethodGet, base+"?path="+q("/Download"), "", http.StatusNotFound, nil)
}

func TestListingCacheIsBounded(t *testing.T) {
	c := newListingCache(2, func() time.Time { return time.UnixMilli(5) })
	for i, p := range []string{"/a", "/b", "/c"} {
		c.put(listingKey{device: "dx", path: p}, Listing{Path: p, Total: i})
	}
	if c.order.Len() != 2 {
		t.Fatalf("%d cached", c.order.Len())
	}
	if _, ok := c.get(listingKey{device: "dx", path: "/a"}, fleet.ErrNotRunning); ok {
		t.Fatal("oldest listing kept")
	}
	if _, ok := c.get(listingKey{device: "dx", path: "/c"}, io.EOF); ok {
		t.Fatal("cache answered for an error that is not a stopped device")
	}
}

func TestThumbnail(t *testing.T) {
	e := sharedEnv(t)
	e.put("shared", "/wide.png", pngOf(600, 300))
	e.put("shared", "/notes.txt", []byte("<svg onload=alert(1)>"))
	e.put("shared", "/bomb.png", bombPNG())
	base := "/api/v1/devices/shared/files/thumbnail?path="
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
	e := sharedEnv(t)
	e.put("shared", "/Trip/day1/a.txt", []byte("alpha"))
	e.put("shared", "/Trip/b.txt", []byte("beta"))
	e.put("shared", "/c.txt", []byte("gamma"))
	code, hdr, b := e.raw(http.MethodGet, "/api/v1/devices/shared/files/archive?path="+q("/Trip")+"&path="+q("/c.txt")+"&name=Holiday", nil, 0)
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
		if code, _, _ := e.raw(http.MethodGet, "/api/v1/devices/shared/files/archive?path="+q(bad), nil, 0); code < 400 {
			t.Fatalf("%s: %d", bad, code)
		}
	}
	small := sharedfiles.New(sharedfiles.Options{Dir: filepath.Join(t.TempDir(), "s")})
	defer small.Close()
	e2 := newEnv(t, Options{Shared: small, MaxCopyItems: 2})
	e2.put("shared", "/x/1.txt", []byte("1"))
	e2.put("shared", "/x/2.txt", []byte("2"))
	code, _, b = e2.raw(http.MethodGet, "/api/v1/devices/shared/files/archive?path="+q("/x"), nil, 0)
	if _, err := zip.NewReader(bytes.NewReader(b), int64(len(b))); code == http.StatusOK && err == nil {
		t.Fatal("an archive over the item limit looked complete")
	}
}

func TestInstallFromFiles(t *testing.T) {
	e := sharedEnv(t)
	id, dev := e.device()
	dev.PutFile("/Download/Tool.apk", bytes.Repeat([]byte{1}, 2048))
	e.put("shared", "/apps/Tool.apk", bytes.Repeat([]byte{2}, 1024))
	var up InstallUpload
	e.json(http.MethodPost, "/api/v1/devices/"+id+"/files/install", `{"path":"/Download/Tool.apk"}`, http.StatusOK, &up)
	if up.Device != id || up.Size != 2048 || !strings.HasPrefix(up.Upload, "files-") {
		t.Fatalf("%+v", up)
	}
	var r devicesapi.InstallResult
	e.json(http.MethodPost, "/api/v1/devices/"+id+"/packages", `{"uploads":["`+up.Upload+`"]}`, http.StatusOK, &r)
	if !r.Installed || r.Package == "" {
		t.Fatalf("%+v", r)
	}
	e.json(http.MethodPost, "/api/v1/devices/shared/files/install", `{"path":"/apps/Tool.apk","toDevice":"`+id+`"}`, http.StatusOK, &up)
	if up.Device != id || up.Size != 1024 {
		t.Fatalf("from shared %+v", up)
	}
	e.json(http.MethodPost, "/api/v1/devices/shared/files/install", `{"path":"/apps/Tool.apk"}`, http.StatusUnprocessableEntity, nil)
	e.json(http.MethodPost, "/api/v1/devices/shared/files/install", `{"path":"/apps","toDevice":"`+id+`"}`, http.StatusUnprocessableEntity, nil)
	e.json(http.MethodPost, "/api/v1/devices/"+id+"/files/install", `{"path":"/../Tool.apk"}`, http.StatusUnprocessableEntity, nil)
}
