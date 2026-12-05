package deviceapi_test

import (
	"bufio"
	"bytes"
	"io"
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
	f.Fuzz(func(t *testing.T, data []byte) {
		_, _ = deviceapi.DecodeNotification(data)
		_, _ = deviceapi.DecodePackageOutcome(data)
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
