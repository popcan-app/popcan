package agent

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/store"
)

func FuzzUploadedFile(f *testing.F) {
	f.Add("a.txt", []byte("text"))
	f.Add("../..", []byte("\x89PNG\r\n\x1a\n"))
	f.Add(strings.Repeat("\u0436", 300)+".pdf", []byte("%PDF-1.7\x00"))
	f.Add("a\u202egnp.exe", []byte("GIF89a"))
	f.Add("\u061c", []byte("0"))
	f.Add("a\u200e\u200fb.txt", []byte("0"))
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

func TestAModelThatTakesNoPicturesGetsNoneFromToolsEither(t *testing.T) {
	history := []Message{
		{Role: "user", Content: []Block{{Type: BlockText, Text: "Look"}, {Type: BlockImage, Data: []byte("a")}}},
		{Role: "user", Content: []Block{{Type: BlockToolResult, ToolUseID: "1", Content: []Block{{Type: BlockText, Text: "frame"}, {Type: BlockImage, Data: []byte("b")}}}}},
	}
	if !withoutPictures(history) || history[0].Content[1].Type != BlockText || history[1].Content[0].Content[1].Type != BlockText {
		t.Fatalf("%+v", history)
	}
	if withoutPictures(history) {
		t.Fatal("the same request would go out again")
	}
}

func TestAnUploadNobodySentIsForgottenAfterADay(t *testing.T) {
	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	synctest.Test(t, func(t *testing.T) {
		svc := New(Deps{Q: st.Q, Now: time.Now})
		if _, err := svc.Upload(t.Context(), "owner", "a.txt", []byte("x")); err != nil {
			t.Fatal(err)
		}
		svc.Start(t.Context())
		for _, want := range []int64{1, 0} {
			time.Sleep(13 * time.Hour)
			if n, err := st.Q.AgentFilesSize(t.Context()); err != nil || n != want {
				t.Fatalf("%d bytes, want %d: %v", n, want, err)
			}
		}
		if err := svc.Close(); err != nil {
			t.Fatal(err)
		}
	})
}
