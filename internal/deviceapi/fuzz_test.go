package deviceapi_test

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
)

func FuzzDecode(f *testing.F) {
	for _, s := range []string{
		hello, `{"id":7,"ok":true,"result":{}}`, `{"id":8,"ok":false,"error":{"code":"no_editor","message":"x"}}`,
		`{"event":"notification.posted","data":{"key":"k"}}`, `{"id":1.5,"ok":true}`, `{"id":-1,"ok":true}`, `null`, `{"ok":false,"id":1,"error":{"code":"BAD CODE"}}`,
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, line []byte) {
		m, err := deviceapi.Decode(line)
		if err != nil {
			return
		}
		if m.Reply == (m.Event != "") {
			t.Fatal("message is both or neither")
		}
		if m.Reply && !m.OK && m.Err == nil {
			t.Fatal("failed reply without error")
		}
		if m.Err != nil && len(m.Err.Message) > 256 {
			t.Fatal("message cap")
		}
	})
}

func FuzzClient(f *testing.F) {
	f.Add([]byte(hello + `{"id":1,"ok":true,"result":{"displays":[{"id":0,"width":1,"height":1}]}}` + "\n"))
	f.Add([]byte(hello + `{"event":"x","data":1}` + "\n" + `{"id":1,"ok":true,"result":null}` + "\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		c, err := deviceapi.New(t.Context(), rwc{bytes.NewReader(data)}, deviceapi.Options{MaxLine: 4096})
		if err != nil {
			return
		}
		_, _ = c.Displays(t.Context())
		_ = c.Close()
	})
}

type rwc struct{ io.Reader }

func (rwc) Write(p []byte) (int, error) { return len(p), nil }
func (rwc) Close() error                { return nil }

func FuzzDecodeUploadReply(f *testing.F) {
	f.Add([]byte(`{"ok":true,"id":"a","size":1,"sha256":"00"}`))
	f.Add([]byte(`{"ok":false,"error":{"code":"busy"}}`))
	f.Fuzz(func(t *testing.T, line []byte) {
		r, err := deviceapi.DecodeUploadReply(line)
		if err == nil && (len(r.ID) > 64 || len(r.SHA256) > 128) {
			t.Fatal("caps")
		}
	})
}

func FuzzDecodeNotification(f *testing.F) {
	f.Add([]byte(`{"key":"0|a|1|null|1","package":"a","title":"t","actions":[{"index":0,"title":"x"}]}`))
	f.Add([]byte(`{"key":"k","messages":[{"time":1,"sender":"Ada","text":"Lunch?"},{"text":"Sure"}],"conversationTitle":"Lunch"}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		if n, err := deviceapi.DecodeNotification(data); err == nil && (len(n.Messages) > deviceapi.MaxNotificationMessages || len(n.Actions) > deviceapi.MaxNotificationActions) {
			t.Fatal("caps")
		}
		_, _ = deviceapi.DecodePackageOutcome(data)
	})
}

func FuzzDecodeNotificationRemoved(f *testing.F) {
	f.Add([]byte(`{"key":"0|app.example|1|null|10123","reason":2}`))
	f.Add([]byte(`{"key":""}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		if k, err := deviceapi.DecodeNotificationRemoved(data); err == nil && (k == "" || len(k) > 1024) {
			t.Fatalf("accepted key %q", k)
		}
	})
}

func FuzzToJPEG(f *testing.F) {
	f.Add(deviceapitest.Frame(4, 4, 1))
	f.Add([]byte("\x89PNG\r\n\x1a\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		_, _ = deviceapi.ToJPEG(data, 50)
		_, _ = deviceapi.PNGSize(data)
	})
}

func FuzzSplitter(f *testing.F) {
	f.Add(annexb(true, nSPS, nPPS, nIDR, nP, nPNext, nSEI, nP), uint8(7))
	f.Add(append(bytes.Repeat([]byte{0, 0}, 40), 1, 0x65, 0x80), uint8(1))
	f.Add([]byte{0, 0, 1, 0x41, 0x80, 0, 0, 0, 1, 0x41}, uint8(3))
	f.Add(append(annexb(false, nSPS, nPPS), append([]byte{0, 0, 1, 0x65, 0x80}, bytes.Repeat([]byte{7}, 1500)...)...), uint8(200))
	f.Fuzz(func(t *testing.T, data []byte, step uint8) {
		const maxUnit = 512
		whole := split(maxUnit, [][]byte{data}, true)
		var chunks [][]byte
		n := int(step) + 1
		for i := 0; i < len(data); i += n {
			chunks = append(chunks, data[i:min(i+n, len(data))])
		}
		parts := split(maxUnit, chunks, true)
		if len(whole) != len(parts) {
			t.Fatalf("chunking changed the units: %d vs %d", len(whole), len(parts))
		}
		for i, u := range whole {
			if !bytes.Equal(u.Data, parts[i].Data) || u.Keyframe != parts[i].Keyframe {
				t.Fatalf("unit %d differs", i)
			}
			if len(u.Data) > maxUnit || !bytes.HasPrefix(u.Data, []byte{0, 0, 0, 1}) {
				t.Fatalf("unit %d: %d bytes", i, len(u.Data))
			}
			if u.SPS != nil && u.SPS[0]&0x1f != 7 {
				t.Fatal("sps")
			}
		}
	})
}

func FuzzDecodeScreenHeader(f *testing.F) {
	f.Add([]byte(`{"ok":true,"width":1280,"height":576,"codec":"h264","format":"annexb","display":0}`))
	f.Add([]byte(`{"ok":false,"error":{"code":"busy","message":"x"}}`))
	f.Fuzz(func(t *testing.T, line []byte) {
		h, err := deviceapi.DecodeScreenHeader(line)
		if err == nil && (h.Width < 1 || h.Height < 1 || h.Width > 16384 || h.Height > 16384 || h.Codec != "h264") {
			t.Fatalf("%+v", h)
		}
		if e, ok := errors.AsType[*deviceapi.Error](err); ok && len(e.Message) > 256 {
			t.Fatal("message cap")
		}
	})
}

func FuzzScreenStream(f *testing.F) {
	f.Add([]byte(`{"ok":true,"width":8,"height":8,"codec":"h264","format":"annexb","display":0}` + "\n" + string(annexb(true, nSPS, nPPS, nIDR, nP))))
	framed := `{"ok":true,"width":8,"height":8,"codec":"h264","format":"annexb","framing":"length","display":0}` + "\n"
	f.Add([]byte(framed + string(piece(annexb(true, nSPS, nPPS))) + string(piece(annexb(true, nIDR))) + string(piece(annexb(true, nP)))))
	f.Add([]byte(framed + "\x00\x00\x00\x00\xff\xff\xff\xff\x00\x00\x01\x41"))
	f.Fuzz(func(t *testing.T, data []byte) {
		s, err := deviceapi.OpenScreen(t.Context(), rwc{bytes.NewReader(data)}, deviceapi.ScreenRequest{}, deviceapi.ScreenOptions{MaxAccessUnit: 1024})
		if err != nil {
			return
		}
		defer s.Close()
		for {
			u, err := s.Next(t.Context())
			if err != nil {
				return
			}
			if len(u.Data) > 1024 {
				t.Fatal("cap")
			}
		}
	})
}

func FuzzUploadReplyStream(f *testing.F) {
	f.Add([]byte(`{"ok":true}` + "\n" + `{"ok":true,"id":"a","size":3,"sha256":"00"}` + "\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		conn := struct {
			io.Reader
			io.Writer
		}{bufio.NewReader(bytes.NewReader(data)), io.Discard}
		_, _ = deviceapi.Upload(t.Context(), conn, deviceapi.UploadHeader{ID: "a", Size: 3}, bytes.NewReader([]byte("abc")))
	})
}

func FuzzDecodeWeb(f *testing.F) {
	f.Add([]byte(`{"pages":[{"page":"chrome_devtools_remote/AB","kind":"chromium","title":"t","url":"https://a.example.com/","display":0}],"unreachable":["x"]}`))
	f.Add([]byte(`{"page":"p/1","format":"markdown","content":"# t","links":[{"url":"u","text":"t"}],"images":[{"alt":"a"}]}`))
	f.Add([]byte(`{"forms":[{"fields":[{"tag":"input","options":[{"value":"v","text":"t"}]}]}]}`))
	f.Add([]byte(`{"entries":[{"time":1,"level":"I","tag":"t","message":"m","buffer":"main"}]}`))
	f.Add([]byte(`{"status":200,"url":"https://a.example.com/","headers":{"content-type":"text/plain"},"body":"aGVsbG8=","truncated":false}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		if p, err := deviceapi.DecodeWebPages(data); err == nil {
			for _, x := range p.Pages {
				if !deviceapi.ValidPageID(x.Page) || len(x.Title) > 4096 || len(x.URL) > 8192 {
					t.Fatal("page caps")
				}
			}
			if len(p.Pages) > 256 || len(p.Unreachable) > 64 {
				t.Fatal("list caps")
			}
		}
		if s, err := deviceapi.DecodeWebSnapshot(data, 1024); err == nil {
			if len(s.Content) > 1024 || len(s.Links) > 2000 || len(s.Images) > 2000 || !utf8.ValidString(s.Content) {
				t.Fatal("snapshot caps")
			}
		}
		if fs, err := deviceapi.DecodeWebForms(data); err == nil && len(fs.Forms) > 200 {
			t.Fatal("form caps")
		}
		if w, err := deviceapi.DecodeWebFetch(data, 4); err == nil && (len(w.Body) > 4 || len(w.Headers) > 64) {
			t.Fatal("fetch caps")
		}
		if l, err := deviceapi.DecodeLogs(data, 100); err == nil {
			if len(l.Entries) > 100 {
				t.Fatal("log caps")
			}
			for _, e := range l.Entries {
				if len(e.Message) > 4096 || len(e.Tag) > 128 || len(e.Level) != 1 {
					t.Fatal("entry caps")
				}
			}
		}
	})
}

func FuzzDecodeFileList(f *testing.F) {
	f.Add([]byte(`{"path":"/","entries":[{"name":"a","type":"dir","size":0,"mtime":1}],"total":1}`), "/")
	f.Add([]byte(`{"entries":[{"name":"data","type":"dir"}]}`), "/Android")
	f.Add([]byte(`{"entries":[{"name":"../x"},1,null]}`), "/a")
	f.Fuzz(func(t *testing.T, data []byte, dir string) {
		l, err := deviceapi.DecodeFileList(data, dir)
		if err != nil {
			return
		}
		if len(l.Entries) > deviceapi.MaxFileEntries || l.Total < len(l.Entries) {
			t.Fatal("caps")
		}
		for _, e := range l.Entries {
			if !deviceapi.ValidFileName(e.Name) || e.Size < 0 || e.Mtime < 0 {
				t.Fatalf("unsafe entry %+v", e)
			}
			switch e.Type {
			case "file", "dir", "link", "other":
			default:
				t.Fatal("type")
			}
		}
		_, _ = deviceapi.DecodeFileInfo(data, "/a")
	})
}

func FuzzDecodeFileReply(f *testing.F) {
	f.Add([]byte(`{"ok":true,"size":3,"total":3,"offset":0}`))
	f.Add([]byte(`{"ok":true,"path":"/a","size":3,"total":3,"sha256":"00"}`))
	f.Add([]byte(`{"ok":false,"error":{"code":"storage"}}`))
	f.Fuzz(func(t *testing.T, line []byte) {
		r, err := deviceapi.DecodeFileReply(line)
		if err == nil && (r.Size < 0 || r.Total < 0 || r.Offset < 0 || len(r.SHA256) > 128) {
			t.Fatal("caps")
		}
	})
}

func FuzzCleanPath(f *testing.F) {
	for _, s := range []string{"/", "/Download/a.txt", "/../x", "/Android/data", "/a//b", "/a\u202e"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, p string) {
		c, err := deviceapi.CleanPath(p)
		if err != nil {
			return
		}
		if c != "/" && (strings.Contains(c, "//") || strings.HasSuffix(c, "/")) {
			t.Fatalf("unclean %q", c)
		}
		for seg := range strings.SplitSeq(strings.TrimPrefix(c, "/"), "/") {
			if seg == ".." || seg == "." {
				t.Fatalf("dot segment in %q", c)
			}
		}
		if c2, err := deviceapi.CleanPath(c); err != nil || c2 != c {
			t.Fatal("not idempotent")
		}
	})
}

func FuzzReadFileStream(f *testing.F) {
	f.Add([]byte(`{"ok":true,"size":3,"total":3,"offset":0}` + "\nabc"))
	f.Fuzz(func(t *testing.T, data []byte) {
		conn := struct {
			io.Reader
			io.Writer
		}{bytes.NewReader(data), io.Discard}
		_, r, err := deviceapi.ReadFile(t.Context(), conn, deviceapi.FileRead{Path: "/a", Size: 64})
		if err == nil {
			n, _ := io.Copy(io.Discard, r)
			if n > 64 {
				t.Fatal("read past size")
			}
		}
	})
}

func FuzzDecodeAppDatabases(f *testing.F) {
	f.Add([]byte(`{"package":"com.example.notes","databases":[{"path":"data/databases/notes.db","size":4096,"mtime":1,"wal":true}]}`))
	f.Add([]byte(`{"package":"com.example.notes","databases":[{"path":"data/../x","size":-1},{"path":"/etc/x"}]}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		dbs, err := deviceapi.DecodeAppDatabases(data, "com.example.notes")
		if err != nil {
			return
		}
		if len(dbs) > deviceapi.MaxAppDatabases {
			t.Fatal("cap")
		}
		for _, d := range dbs {
			if !deviceapi.ValidAppDataPath(d.Path) || d.Size < 0 || d.Mtime < 0 {
				t.Fatalf("%+v", d)
			}
		}
	})
}

func FuzzReadAppDataFile(f *testing.F) {
	f.Add([]byte(`{"ok":true,"size":4,"total":4,"offset":0}` + "\nbody"))
	f.Add([]byte(`{"ok":false,"error":{"code":"not_found","message":"x"}}` + "\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		conn := struct {
			io.Reader
			io.Writer
		}{bytes.NewReader(data), io.Discard}
		info, r, err := deviceapi.ReadAppDataFile(t.Context(), conn, deviceapi.AppDataRead{Package: "com.example.notes", Path: "data/databases/notes.db", Size: 64})
		if err != nil {
			if e, ok := errors.AsType[*deviceapi.Error](err); ok && (e.Message != "" || e.Code == "") {
				t.Fatalf("%+v", e)
			}
			return
		}
		n, _ := io.Copy(io.Discard, r)
		if n > 64 || info.Size > 64 {
			t.Fatal("read past size")
		}
	})
}

func FuzzDecodeAppQuery(f *testing.F) {
	f.Add([]byte(`{"columns":["id","title"],"rows":[[1,"a"],[2,null]],"truncated":true,"immutable":true}`))
	f.Add([]byte(`{"columns":["a"],"rows":[[[1,2],{"x":1},"` + strings.Repeat("é", 40000) + `"]]}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		res, err := deviceapi.DecodeAppQuery(data, 5)
		if err != nil {
			return
		}
		if len(res.Rows) > 5 || len(res.Columns) > deviceapi.MaxQueryColumns {
			t.Fatal("cap")
		}
		for _, r := range res.Rows {
			if len(r) != len(res.Columns) {
				t.Fatal("width")
			}
			for _, v := range r {
				if s, ok := v.(string); ok && (len(s) > deviceapi.MaxQueryCell || !utf8.ValidString(s)) {
					t.Fatal("cell")
				}
			}
		}
	})
}

func FuzzDecodePackageInfo(f *testing.F) {
	f.Add([]byte(`{"format":"xapk","package":"com.example.game","label":"Game","versionName":"2.1","versionCode":2100,"minSdk":26,"abis":["arm64-v8a"],"permissions":["android.permission.INTERNET"],"installed":{"versionCode":1,"signatureMatch":false},"signers":["` + strings.Repeat("ab", 32) + `"],"problems":[{"code":"signature","message":"x"}]}`))
	f.Add([]byte(`{"package":"com.example.game","permissions":["a b","<x>"],"versionCode":-1,"problems":[{"code":"../x"}]}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		in, err := deviceapi.DecodePackageInfo(data)
		if err != nil {
			return
		}
		if !deviceapi.ValidPackage(in.Package) || in.VersionCode < 0 || in.Bytes < 0 || in.MinSDK < 0 || len(in.Permissions) > 1000 || len(in.ABIs) > 16 || len(in.Signers) > 8 || len(in.Problems) > 16 || utf8.RuneCountInString(in.Label) > 200 {
			t.Fatalf("%+v", in)
		}
		for _, p := range in.Permissions {
			if strings.ContainsAny(p, "<> \n") {
				t.Fatal(p)
			}
		}
	})
}

func FuzzDecodeBridge(f *testing.F) {
	for _, s := range []string{
		`{"display":0,"seq":1,"windows":[{"windowId":1,"display":0}],"nodes":[{"nodeId":"w1:1","windowId":1,"childIds":["w1:2"]}]}`,
		`{"display":0,"seq":2,"added":[],"changed":[],"removed":["w1:1"]}`,
		`{"display":0,"kind":"toast","politeness":"polite","text":"x"}`,
		`{"mode":"apps","packages":["a.b"],"excludePackages":[]}`,
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		if s, err := deviceapi.DecodeUISnapshot(b); err == nil {
			for _, n := range s.Nodes {
				if !deviceapi.ValidNodeID(n.NodeID) || len(n.Name) > 4096 || (n.Password && n.Text != "") {
					t.Fatalf("snapshot node %+v", n)
				}
			}
		}
		if d, err := deviceapi.DecodeUIDelta(b); err == nil && len(d.Added)+len(d.Changed) > 2*deviceapi.MaxBridgeNodes {
			t.Fatal("delta cap")
		}
		if a, err := deviceapi.DecodeUIAnnounce(b); err == nil && len(a.Text) > 4096 {
			t.Fatal("announce text")
		}
		_, _ = deviceapi.DecodeUIFocus(b)
		_, _ = deviceapi.DecodeUIPaneTitle(b)
		if s, err := deviceapi.DecodeA11yState(b); err == nil && len(s.ExcludePackages) > deviceapi.MaxA11yPackages {
			t.Fatal("package cap")
		}
	})
}

func FuzzDecodeSavedFiles(f *testing.F) {
	f.Add([]byte(`{"files":[{"id":1,"user":10,"package":"app.example","kind":"print","path":"/Download/a.pdf","type":"application/pdf","size":5,"time":1}],"last":2,"more":true}`))
	f.Add([]byte(`{"files":[{"id":3,"kind":"saved","path":"/../x"},{"id":-1},7],"last":2}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		l, err := deviceapi.DecodeSavedFiles(data, deviceapi.MaxFilesSaved)
		if err != nil {
			return
		}
		for i, x := range l.Files {
			if _, err := deviceapi.CleanPath(x.Path); err != nil || x.ID <= 0 || x.ID > l.Last || i > 0 && l.Files[i-1].ID > x.ID || x.Size < 0 {
				t.Fatalf("%+v", x)
			}
		}
	})
}
