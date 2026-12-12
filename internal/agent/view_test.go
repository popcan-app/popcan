package agent

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/textcap"
)

func TestToolOutput(t *testing.T) {
	long := strings.Repeat("é", maxOutputBytes)
	cases := []struct {
		name   string
		in     Block
		want   string
		cut    bool
		images int
	}{
		{"empty", Block{Type: BlockToolResult}, "", false, 0},
		{"text", Block{Content: []Block{{Type: BlockText, Text: `{"ok":true}`}}}, `{"ok":true}`, false, 0},
		{"joined", Block{Content: []Block{{Type: BlockText, Text: "a"}, {Type: BlockText, Text: "b"}}}, "a\nb", false, 0},
		{"images", Block{Content: []Block{{Type: BlockImage, MIME: "image/png", Data: []byte{1}}, {Type: BlockText, Text: "shot"}, {Type: BlockImage}}}, "shot", false, 2},
		{"controls", Block{Content: []Block{{Type: BlockText, Text: "a\x00b\u202ec\x1b[31m"}}}, "abc[31m", false, 0},
		{"html stays text", Block{Content: []Block{{Type: BlockText, Text: "<img src=x onerror=alert(1)>"}}}, "<img src=x onerror=alert(1)>", false, 0},
		{"exact cap", Block{Content: []Block{{Type: BlockText, Text: strings.Repeat("a", maxOutputBytes)}}}, strings.Repeat("a", maxOutputBytes), false, 0},
		{"cut ascii", Block{Content: []Block{{Type: BlockText, Text: strings.Repeat("a", maxOutputBytes+50)}}}, strings.Repeat("a", maxOutputBytes), true, 0},
		{"leading newlines past the cap", Block{Content: []Block{{Type: BlockText, Text: "\n\n" + strings.Repeat("a", maxOutputBytes) + "TAIL"}}}, strings.Repeat("a", maxOutputBytes), true, 0},
		{"trailing spaces at the cap", Block{Content: []Block{{Type: BlockText, Text: strings.Repeat("a", maxOutputBytes-2) + "   TAIL"}}}, strings.Repeat("a", maxOutputBytes-2) + "  ", true, 0},
		{"trailing spaces only", Block{Content: []Block{{Type: BlockText, Text: strings.Repeat("a", maxOutputBytes) + "    "}}}, strings.Repeat("a", maxOutputBytes), false, 0},
		{"dropped controls do not hide a cut", Block{Content: []Block{{Type: BlockText, Text: strings.Repeat("\x00", 100) + strings.Repeat("a", maxOutputBytes) + "TAIL"}}}, strings.Repeat("a", maxOutputBytes), true, 0},
		{"cut multibyte", Block{Content: []Block{{Type: BlockText, Text: long}}}, strings.Repeat("é", maxOutputBytes/2), true, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, cut, images := toolOutput(tc.in)
			if got != tc.want || cut != tc.cut || images != tc.images {
				t.Fatalf("got %d bytes cut=%v images=%d", len(got), cut, images)
			}
			if len(got) > maxOutputBytes || !utf8.ValidString(got) {
				t.Fatal("output over the cap or not UTF-8")
			}
		})
	}
}

func TestCallTarget(t *testing.T) {
	cases := []struct {
		in      string
		device  string
		display int
		ok      bool
	}{
		{`{"device":"pixel-1"}`, "pixel-1", 0, true},
		{`{"device":"d1","display":3}`, "d1", 3, true},
		{`{"device":"srv.d1","display":2.5}`, "srv.d1", 0, true},
		{`{"device":"d1","display":-1}`, "d1", 0, true},
		{`{"device":"d1","display":65}`, "d1", 0, true},
		{`{"device":"d1","display":"2"}`, "d1", 0, true},
		{`{"device":""}`, "", 0, false},
		{`{"device":"../etc"}`, "", 0, false},
		{`{"device":"a b"}`, "", 0, false},
		{`{"device":"` + strings.Repeat("a", 65) + `"}`, "", 0, false},
		{`{"device":7}`, "", 0, false},
		{`{"url":"https://example.com"}`, "", 0, false},
		{`[]`, "", 0, false},
		{``, "", 0, false},
	}
	for _, tc := range cases {
		dev, disp, ok := callTarget(json.RawMessage(tc.in))
		if dev != tc.device || disp != tc.display || ok != tc.ok {
			t.Fatalf("%s: got %q %d %v", tc.in, dev, disp, ok)
		}
	}
}

func FuzzCallTarget(f *testing.F) {
	f.Add(`{"device":"pixel-1","display":1}`)
	f.Add(`{"device":"x","display":1e308}`)
	f.Add(`{"device":null}`)
	f.Fuzz(func(t *testing.T, in string) {
		dev, disp, ok := callTarget(json.RawMessage(in))
		if ok != (dev != "") || (ok && !deviceRef(dev)) || disp < 0 || disp > 64 {
			t.Fatalf("%q %d %v", dev, disp, ok)
		}
	})
}

func FuzzToolOutput(f *testing.F) {
	f.Add("hello", 1)
	f.Add(strings.Repeat("\u202e", 5000), 0)
	f.Fuzz(func(t *testing.T, text string, images int) {
		b := Block{Content: []Block{{Type: BlockText, Text: text}}}
		for range min(max(images, 0), 4) {
			b.Content = append(b.Content, Block{Type: BlockImage})
		}
		out, cut, _ := toolOutput(b)
		if len(out) > maxOutputBytes || !utf8.ValidString(out) {
			t.Fatal("output over the cap or not UTF-8")
		}
		if full := textcap.Clean(text, utf8.RuneCountInString(text)); !cut && out != full {
			t.Fatal("output lost its end without a cut")
		}
	})
}
