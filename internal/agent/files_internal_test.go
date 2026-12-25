package agent

import (
	"bytes"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/deviceapi"
)

func FuzzUploadedFile(f *testing.F) {
	f.Add("a.txt", []byte("text"))
	f.Add("../..", []byte("\x89PNG\r\n\x1a\n"))
	f.Add(strings.Repeat("\u0436", 300)+".pdf", []byte("%PDF-1.7\x00"))
	f.Add("a\u202egnp.exe", []byte("GIF89a"))
	f.Fuzz(func(t *testing.T, name string, data []byte) {
		if n := fileName(name); !deviceapi.ValidFileName(n) || len(n) > maxFileName {
			t.Fatalf("%q became %q", name, n)
		}
		if isText(data) && bytes.IndexByte(data, 0) >= 0 {
			t.Fatalf("%q is no text", data)
		}
		if pic, kind, ok := picture(data); ok && (len(pic) == 0 || !strings.HasPrefix(kind, "image/")) {
			t.Fatalf("%d bytes of %q", len(pic), kind)
		}
	})
}
