package filesapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/api/devicesapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/devices/fake"
	"github.com/popcan-app/popcan/internal/fleet"
)

type env struct {
	*apitest.Env
	p *fake.Provider
}

func newEnv(t *testing.T, o Options) *env {
	t.Helper()
	e := apitest.New(t)
	p := fake.New(func() time.Time { return time.Unix(1_700_000_000, 0) })
	m := fleet.New(fleet.Options{Provider: p, Queries: e.Store.Q})
	t.Cleanup(func() {
		_ = m.Close()
		_ = p.Close()
	})
	devicesapi.Register(e.API, m, devicesapi.Options{})
	Register(e.API, m, o)
	e.Start()
	e.Owner()
	return &env{Env: e, p: p}
}

func (e *env) json(method, path, body string, want int, out any) {
	e.T.Helper()
	code, b := e.Do(method, path, body)
	if code != want {
		e.T.Fatalf("%s %s: %d %s", method, path, code, b)
	}
	if out != nil {
		if err := json.Unmarshal([]byte(b), out); err != nil {
			e.T.Fatalf("%s %s: %v", method, path, err)
		}
	}
}

func (e *env) device() (string, *deviceapitest.Server) {
	e.T.Helper()
	var d fleet.Device
	e.json(http.MethodPost, "/api/v1/devices", `{"name":"Pixel test","kind":"phone","start":true}`, http.StatusOK, &d)
	if d.State != devices.Running {
		e.T.Fatalf("not running: %+v", d)
	}
	return d.ID, e.p.Device(d.ID)
}

func (e *env) raw(method, path string, body io.Reader, size int64) (int, http.Header, []byte) {
	e.T.Helper()
	req, _ := http.NewRequestWithContext(e.T.Context(), method, e.Server.URL+path, body)
	req.Header.Set("Authorization", "Bearer "+e.Token)
	req.ContentLength = size
	res, err := e.Server.Client().Do(req)
	if err != nil {
		e.T.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, res.Header, b
}

func q(p string) string { return url.QueryEscape(p) }

func filesCalls(dev *deviceapitest.Server) int {
	n := 0
	for _, m := range dev.Calls() {
		if strings.HasPrefix(m, "files.") {
			n++
		}
	}
	return n
}

func TestControl(t *testing.T) {
	e := newEnv(t, Options{})
	id, dev := e.device()
	base := "/api/v1/devices/" + id + "/files"
	var l Listing
	e.json(http.MethodGet, base, "", http.StatusOK, &l)
	if l.Path != "/" || len(l.Entries) < 4 || l.Entries[0].Name != "Android" {
		t.Fatalf("%+v", l)
	}
	e.json(http.MethodGet, base+"?path=%2FAndroid", "", http.StatusOK, &l)
	if len(l.Entries) != 0 || l.Skipped != 2 {
		t.Fatalf("restricted folders shown: %+v", l)
	}
	var made struct {
		Path    string
		Created bool
	}
	e.json(http.MethodPost, base+"/folders", `{"path":"/Download/Trips/2026"}`, http.StatusOK, &made)
	if !made.Created || made.Path != "/Download/Trips/2026" {
		t.Fatalf("%+v", made)
	}
	var info Info
	e.json(http.MethodGet, base+"/stat?path="+q("/Download/notes.txt"), "", http.StatusOK, &info)
	if info.Type != "file" || info.Size == 0 {
		t.Fatalf("%+v", info)
	}
	var mv Moved
	e.json(http.MethodPost, base+"/rename", `{"path":"/Download/notes.txt","name":"todo.txt"}`, http.StatusOK, &mv)
	if mv.To != "/Download/todo.txt" {
		t.Fatalf("%+v", mv)
	}
	e.json(http.MethodPost, base+"/rename", `{"path":"/Download/todo.txt","name":"Trips"}`, http.StatusConflict, nil)
	e.json(http.MethodPost, base+"/rename", `{"path":"/Download/todo.txt","name":"../Documents/x"}`, http.StatusUnprocessableEntity, nil)
	e.json(http.MethodPost, base+"/move", `{"from":"/Download/todo.txt","to":"/Documents/todo.txt"}`, http.StatusOK, &mv)
	e.json(http.MethodGet, base+"/stat?path="+q("/Download/todo.txt"), "", http.StatusNotFound, nil)
	e.json(http.MethodDelete, base+"?path="+q("/Download"), "", http.StatusConflict, nil)
	e.json(http.MethodDelete, base+"?path="+q("/Download")+"&recursive=true", "", http.StatusOK, nil)
	e.json(http.MethodGet, base+"?path="+q("/Download"), "", http.StatusNotFound, nil)
	if _, ok := dev.FileData("/Documents/todo.txt"); !ok {
		t.Fatal("move lost the file")
	}
}

func TestPathTraversalNeverReachesTheDevice(t *testing.T) {
	e := newEnv(t, Options{})
	id, dev := e.device()
	base := "/api/v1/devices/" + id + "/files"
	before := filesCalls(dev)
	hostile := []string{"../etc", "/../etc/passwd", "/Download/../../system", "/Android/data/com.example/db", "/android/DATA", "/Android/obb", "/a//b", "/./a", "/a\\..\\b", "/a\x00b", "/a\r\nb", "/x\u202egnp.exe", "relative/path"}
	for _, p := range hostile {
		for _, path := range []string{
			base + "?path=" + q(p),
			base + "/stat?path=" + q(p),
			base + "/content?path=" + q(p),
		} {
			if code, _ := e.Do(http.MethodGet, path, ""); code < 400 || code >= 500 {
				t.Errorf("GET %q: %d", p, code)
			}
		}
		if code, _ := e.Do(http.MethodDelete, base+"?path="+q(p)+"&recursive=true", ""); code < 400 || code >= 500 {
			t.Errorf("DELETE %q: %d", p, code)
		}
		body, _ := json.Marshal(map[string]string{"from": "/Download/notes.txt", "to": p})
		if code, _ := e.Do(http.MethodPost, base+"/move", string(body)); code < 400 || code >= 500 {
			t.Errorf("move to %q: %d", p, code)
		}
		if code, _, _ := e.raw(http.MethodPut, base+"/content?path="+q(p), strings.NewReader("x"), 1); code < 400 || code >= 500 {
			t.Errorf("upload %q: %d", p, code)
		}
	}
	for _, path := range []string{base + "/stat?path=", base + "/content?path=", base + "/content"} {
		if code, _ := e.Do(http.MethodGet, path, ""); code < 400 || code >= 500 {
			t.Errorf("GET %s: %d", path, code)
		}
	}
	for _, p := range []string{"/", "/Android/data"} {
		if code, _ := e.Do(http.MethodDelete, base+"?path="+q(p)+"&recursive=true", ""); code != http.StatusUnprocessableEntity {
			t.Errorf("delete %q: %d", p, code)
		}
	}
	if got := filesCalls(dev) - before; got != 0 {
		t.Fatalf("%d hostile requests reached the device", got)
	}
}

func TestUploadAndDownload(t *testing.T) {
	e := newEnv(t, Options{MaxUpload: 1 << 10})
	id, dev := e.device()
	base := "/api/v1/devices/" + id + "/files/content?path="
	page := []byte("<html><script>alert(1)</script></html>")
	code, _, b := e.raw(http.MethodPut, base+q("/Download/page.html"), bytes.NewReader(page), int64(len(page)))
	if code != http.StatusOK {
		t.Fatalf("%d %s", code, b)
	}
	var up Uploaded
	if err := json.Unmarshal(b, &up); err != nil || up.Size != int64(len(page)) || len(up.SHA256) != 64 {
		t.Fatalf("%+v %v", up, err)
	}
	if d, _ := dev.FileData("/Download/page.html"); !bytes.Equal(d, page) {
		t.Fatalf("%q", d)
	}
	code, hdr, got := e.raw(http.MethodGet, base+q("/Download/page.html"), nil, 0)
	if code != http.StatusOK || !bytes.Equal(got, page) {
		t.Fatalf("%d %q", code, got)
	}
	if hdr.Get("Content-Type") != "application/octet-stream" || hdr.Get("X-Content-Type-Options") != "nosniff" ||
		!strings.HasPrefix(hdr.Get("Content-Disposition"), "attachment;") || !strings.Contains(hdr.Get("Content-Security-Policy"), "sandbox") {
		t.Fatalf("download served unsafely: %v", hdr)
	}
	code, _, got = e.raw(http.MethodGet, base+q("/Download/page.html")+"&size=6", nil, 0)
	if code != http.StatusOK || string(got) != "<html>" {
		t.Fatalf("%d %q", code, got)
	}
	if code, _, _ := e.raw(http.MethodPut, base+q("/Download/page.html"), bytes.NewReader(page), int64(len(page))); code != http.StatusConflict {
		t.Fatalf("overwrite without consent: %d", code)
	}
	if code, _, _ := e.raw(http.MethodPut, base+q("/Download/page.html")+"&overwrite=true", strings.NewReader("new"), 3); code != http.StatusOK {
		t.Fatalf("overwrite: %d", code)
	}
	if code, _, _ := e.raw(http.MethodPut, base+q("/Download")+"&overwrite=true", strings.NewReader("x"), 1); code != http.StatusConflict {
		t.Fatalf("file over a folder: %d", code)
	}
	if code, _, _ := e.raw(http.MethodGet, base+q("/missing.bin"), nil, 0); code != http.StatusNotFound {
		t.Fatalf("missing: %d", code)
	}
	if code, _, _ := e.raw(http.MethodPut, base+q("/empty.txt"), strings.NewReader(""), 0); code != http.StatusOK {
		t.Fatalf("empty file: %d", code)
	}
}

func TestOversizedUploads(t *testing.T) {
	e := newEnv(t, Options{MaxUpload: 16})
	id, dev := e.device()
	base := "/api/v1/devices/" + id + "/files/content?path="
	if code, _, _ := e.raw(http.MethodPut, base+q("/big.bin"), bytes.NewReader(make([]byte, 17)), 17); code != http.StatusRequestEntityTooLarge {
		t.Fatalf("over the cap: %d", code)
	}
	if code, _, _ := e.raw(http.MethodPut, base+q("/chunked.bin"), io.MultiReader(strings.NewReader("abc")), -1); code != http.StatusLengthRequired {
		t.Fatalf("no Content-Length: %d", code)
	}
	if code, _, _ := e.raw(http.MethodPut, base+q("/a.bin"), bytes.NewReader(make([]byte, 16)), 16); code != http.StatusOK {
		t.Fatalf("at the cap: %d", code)
	}
	for _, p := range []string{"/big.bin", "/chunked.bin"} {
		if _, ok := dev.FileData(p); ok {
			t.Fatalf("%s was stored", p)
		}
	}
}

func TestHostileNames(t *testing.T) {
	e := newEnv(t, Options{})
	id, dev := e.device()
	dev.Handle("files.list", func(*deviceapitest.Call) (any, error) {
		return map[string]any{"path": "/", "total": 4, "entries": []any{
			map[string]any{"name": "fine.txt", "type": "file", "size": 1},
			map[string]any{"name": "../../etc/passwd", "type": "file"},
			map[string]any{"name": "<img src=x onerror=alert(1)>", "type": "file"},
			map[string]any{"name": "report\u202efdp.exe", "type": "file"},
		}}, nil
	})
	var l Listing
	e.json(http.MethodGet, "/api/v1/devices/"+id+"/files", "", http.StatusOK, &l)
	names := []string{}
	for _, en := range l.Entries {
		names = append(names, en.Name)
	}
	if !slices.Equal(names, []string{"fine.txt", "<img src=x onerror=alert(1)>"}) || l.Skipped != 2 {
		t.Fatalf("%v %d", names, l.Skipped)
	}
	dev.PutFile("/q\"uote;.txt", []byte("x"))
	_, hdr, _ := e.raw(http.MethodGet, "/api/v1/devices/"+id+"/files/content?path="+q("/q\"uote;.txt"), nil, 0)
	cd := hdr.Get("Content-Disposition")
	if cd != `attachment; filename="q_uote_.txt"; filename*=UTF-8''q%22uote%3B.txt` {
		t.Fatalf("%q", cd)
	}
}

func TestAttachment(t *testing.T) {
	tests := map[string]string{
		"a.txt":         `attachment; filename="a.txt"; filename*=UTF-8''a.txt`,
		"отчёт.pdf":     `attachment; filename="pdf"; filename*=UTF-8''%D0%BE%D1%82%D1%87%D1%91%D1%82.pdf`,
		"..":            `attachment; filename="download"; filename*=UTF-8''..`,
		"a\r\nSet: x":   `attachment; filename="a__Set__x"; filename*=UTF-8''a%0D%0ASet%3A%20x`,
		"\"; evil=.htm": `attachment; filename="evil_.htm"; filename*=UTF-8''%22%3B%20evil%3D.htm`,
	}
	for in, want := range tests {
		if got := Attachment(in); got != want {
			t.Errorf("Attachment(%q) = %q", in, got)
		}
	}
	long := Attachment(strings.Repeat("é", 400))
	if len(long) > 2000 || strings.ContainsAny(long, "\r\n") {
		t.Fatal(len(long))
	}
}

func TestNumbered(t *testing.T) {
	tests := []struct {
		name string
		dir  bool
		want string
	}{
		{"photo.jpg", false, "photo (2).jpg"},
		{"archive.tar.gz", false, "archive.tar (2).gz"},
		{".bashrc", false, ".bashrc (2)"},
		{"trailing.", false, "trailing. (2)"},
		{"Photos.2026", true, "Photos.2026 (2)"},
	}
	for _, tt := range tests {
		if got := Numbered(tt.name, 2, tt.dir); got != tt.want {
			t.Errorf("Numbered(%q) = %q", tt.name, got)
		}
	}
	if got := Numbered(strings.Repeat("ж", 200)+".txt", 99, false); len(got) > 255 || !strings.HasSuffix(got, " (99).txt") {
		t.Fatal(len(got), got[len(got)-12:])
	}
}

func TestTransfer(t *testing.T) {
	e := newEnv(t, Options{})
	a, devA := e.device()
	b, devB := e.device()
	devA.PutFile("/Download/Trip/plan.txt", []byte("train at 8"))
	devA.PutFile("/Download/Trip/maps/city.png", []byte("png"))
	base := "/api/v1/devices/" + a + "/files/transfer"
	var r TransferResult
	e.json(http.MethodPost, base, `{"mode":"copy","paths":["/Download/Trip","/Download/notes.txt"],"toFolder":"/Documents"}`, http.StatusOK, &r)
	if len(r.Done) != 2 || len(r.Failed) != 0 || r.Bytes != 10+3+int64(len("Buy milk\nCall the clinic\n")) {
		t.Fatalf("%+v", r)
	}
	if d, _ := devA.FileData("/Documents/Trip/maps/city.png"); string(d) != "png" {
		t.Fatalf("%q", d)
	}
	e.json(http.MethodPost, base, `{"mode":"copy","paths":["/Download/notes.txt"],"toFolder":"/Documents"}`, http.StatusOK, &r)
	if len(r.Done) != 1 || r.Done[0].To != "/Documents/notes (2).txt" {
		t.Fatalf("keep both: %+v", r)
	}
	e.json(http.MethodPost, base, `{"mode":"copy","paths":["/Download/notes.txt"],"toFolder":"/Documents","policy":"skip"}`, http.StatusOK, &r)
	if len(r.Skipped) != 1 || len(r.Done) != 0 {
		t.Fatalf("skip: %+v", r)
	}
	e.json(http.MethodPost, base, `{"mode":"copy","paths":["/Download/Trip"],"toFolder":"/Download/Trip/maps"}`, http.StatusOK, &r)
	if len(r.Failed) != 1 || r.Failed[0].Code != "invalid" {
		t.Fatalf("into itself: %+v", r)
	}
	devA.PutFile("/Nest/in/Nest", []byte("kept"))
	e.json(http.MethodPost, base, `{"mode":"move","paths":["/Nest/in/Nest"],"toFolder":"/","policy":"replace"}`, http.StatusOK, &r)
	if d, _ := devA.FileData("/Nest/in/Nest"); len(r.Failed) != 1 || string(d) != "kept" {
		t.Fatalf("replacing a folder with something inside it: %+v %q", r, d)
	}
	e.json(http.MethodPost, base, `{"mode":"move","paths":["/Download/Trip","/nope","/../x"],"toDevice":"`+b+`","toFolder":"/Download"}`, http.StatusOK, &r)
	if len(r.Done) != 1 || len(r.Failed) != 2 || r.Failed[0].Code != "not_found" || r.Failed[1].Code != "invalid" {
		t.Fatalf("move across devices: %+v", r)
	}
	if d, _ := devB.FileData("/Download/Trip/plan.txt"); string(d) != "train at 8" {
		t.Fatalf("%q", d)
	}
	if _, ok := devA.FileData("/Download/Trip/plan.txt"); ok {
		t.Fatal("move kept the source")
	}
	devB.PutFile("/Download/notes.txt", []byte("old"))
	e.json(http.MethodPost, base, `{"mode":"copy","paths":["/Documents/notes.txt"],"toDevice":"`+b+`","toFolder":"/Download","policy":"replace"}`, http.StatusOK, &r)
	if d, _ := devB.FileData("/Download/notes.txt"); string(d) == "old" || len(r.Done) != 1 {
		t.Fatalf("replace: %+v %q", r, d)
	}
	e.json(http.MethodPost, base, `{"mode":"move","paths":["/Documents/notes (2).txt"],"toFolder":"/Download"}`, http.StatusOK, &r)
	if len(r.Done) != 1 {
		t.Fatalf("move on one device: %+v", r)
	}
	e.json(http.MethodPost, base, `{"mode":"copy","paths":["/Documents"],"toFolder":"/missing"}`, http.StatusNotFound, nil)
	e.json(http.MethodPost, base, `{"mode":"copy","paths":["/Documents"],"toFolder":"/Download","toDevice":"../x"}`, http.StatusUnprocessableEntity, nil)
}

func TestTransferLimits(t *testing.T) {
	e := newEnv(t, Options{MaxCopyItems: 3, MaxCopyBytes: 1 << 20})
	a, dev := e.device()
	for _, n := range []string{"a", "b", "c", "d"} {
		dev.PutFile("/Download/Many/"+n+".txt", []byte(n))
	}
	var r TransferResult
	e.json(http.MethodPost, "/api/v1/devices/"+a+"/files/transfer", `{"mode":"copy","paths":["/Download/Many"],"toFolder":"/Documents"}`, http.StatusOK, &r)
	if len(r.Failed) != 1 || r.Failed[0].Code != "limit" {
		t.Fatalf("%+v", r)
	}
	if _, ok := dev.FileData("/Download/Many/d.txt"); !ok {
		t.Fatal("failed copy touched the source")
	}
}

func TestScopes(t *testing.T) {
	e := newEnv(t, Options{})
	id, _ := e.device()
	_, tok, err := e.Auth.CreateAPIToken(context.Background(), "devices", []string{"devices.read", "devices.write"})
	if err != nil {
		t.Fatal(err)
	}
	e.Token = tok
	if code, _ := e.Do(http.MethodGet, "/api/v1/devices/"+id+"/files", ""); code != http.StatusForbidden {
		t.Fatalf("device scopes must not read files: %d", code)
	}
	if code, _, _ := e.raw(http.MethodPut, "/api/v1/devices/"+id+"/files/content?path=%2Fa", strings.NewReader("x"), 1); code != http.StatusForbidden {
		t.Fatalf("raw upload: %d", code)
	}
	_, tok, _ = e.Auth.CreateAPIToken(context.Background(), "reader", []string{ScopeRead})
	e.Token = tok
	if code, _ := e.Do(http.MethodGet, "/api/v1/devices/"+id+"/files", ""); code != http.StatusOK {
		t.Fatalf("read: %d", code)
	}
	if code, _ := e.Do(http.MethodPost, "/api/v1/devices/"+id+"/files/folders", `{"path":"/x"}`); code != http.StatusForbidden {
		t.Fatalf("write with read scope: %d", code)
	}
	e.Token = ""
	if code, _, _ := e.raw(http.MethodGet, "/api/v1/devices/"+id+"/files/content?path=%2Fa", nil, 0); code != http.StatusUnauthorized {
		t.Fatalf("anonymous download: %d", code)
	}
}

func TestStoppedDevice(t *testing.T) {
	e := newEnv(t, Options{})
	id, _ := e.device()
	e.json(http.MethodPost, "/api/v1/devices/"+id+"/stop", "", http.StatusOK, nil)
	e.json(http.MethodGet, "/api/v1/devices/"+id+"/files", "", http.StatusConflict, nil)
	e.json(http.MethodGet, "/api/v1/devices/nosuchdevice/files", "", http.StatusNotFound, nil)
}
