package deviceapi_test

import (
	"bufio"
	"bytes"
	"io"
	"testing"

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
