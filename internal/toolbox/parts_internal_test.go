package toolbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/chatref"
)

func partsOf(t *testing.T, text string, room int) []string {
	t.Helper()
	var out []string
	for rest := text; ; {
		var part string
		part, rest = cutPart(rest, room)
		if len(part) > room {
			t.Fatalf("a part has %d of %d bytes", len(part), room)
		}
		out = append(out, part)
		if rest == "" {
			return out
		}
		if len(out) > len(text)+2 {
			t.Fatal("it does not end")
		}
	}
}

// merged puts the parts of a JSON value together again.
func merged(a, b any) any {
	switch x := a.(type) {
	case []any:
		y, _ := b.([]any)
		return append(x, y...)
	case string:
		y, _ := b.(string)
		return x + y
	case map[string]any:
		y, _ := b.(map[string]any)
		for k, v := range y {
			if old, ok := x[k]; ok {
				v = merged(old, v)
			}
			x[k] = v
		}
		return x
	}
	return a
}

func TestPartsOfAnAnswerInJSON(t *testing.T) {
	t.Parallel()
	list := make([]string, 300)
	for i := range list {
		list[i] = "mail " + strconv.Itoa(i) + " «ёжик» \n\"x\""
	}
	raw, err := json.Marshal(map[string]any{"mails": list, "note": strings.Repeat("слово ", 2000), "z": 1})
	if err != nil {
		t.Fatal(err)
	}
	var all, want any
	parts := partsOf(t, string(raw), 2000)
	for i, p := range parts {
		var v any
		if err := json.Unmarshal([]byte(p), &v); err != nil {
			t.Fatalf("part %d is no JSON: %v %.200s", i, err, p)
		}
		if i == 0 {
			all = v
		} else {
			all = merged(all, v)
		}
	}
	if _ = json.Unmarshal(raw, &want); len(parts) < 5 || !reflect.DeepEqual(all, want) {
		t.Fatal("together the parts are something else", len(parts))
	}
}

func TestPartsKeepTheFrame(t *testing.T) {
	t.Parallel()
	for name, inner := range map[string]string{
		"lines": strings.Repeat("a line of the log </from-app> x\n", 200),
		"json":  `{"files":["` + strings.Repeat(`a","`, 3000) + `"]}`,
		"long":  strings.Repeat("слово ", 3000),
	} {
		parts := partsOf(t, `{"app":"x"}`+"\nIts file.\n"+framed(frameServerApp, inner)+"\nafter", 2000)
		for i, p := range parts {
			open, shut := strings.Count(p, "<"+frameServerApp+">"), strings.Count(p, "</"+frameServerApp+">")
			if open != shut || open != 1 && i > 0 && i < len(parts)-1 {
				t.Fatalf("%s: part %d opens %d and closes %d frames: %.300s", name, i, open, shut, p)
			}
			if name == "json" {
				for l := range strings.SplitSeq(p, "\n") {
					if strings.HasPrefix(l, "{") && !json.Valid([]byte(l)) {
						t.Fatalf("half JSON: %.200s", l)
					}
				}
			}
		}
	}
}

func FuzzCutPart(f *testing.F) {
	f.Add("a\nb\n<from-app>\nx\n</from-app>\n", 40)
	f.Add(`{"a":["b","ё\n"],"c":{"d":"eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"}}`, 20)
	f.Add("{\"status\":200}\n\n"+strings.Repeat("слово ", 100), 7)
	f.Fuzz(func(t *testing.T, s string, n int) {
		s = strings.ToValidUTF8(s, "?")
		if len(s) < 600 {
			s = strings.Repeat(s, 600/max(len(s), 1)+1)
		}
		s = s[:min(len(s), 32<<10)]
		s = strings.ToValidUTF8(s, "?")
		room := max(200, 200+max(n, -n)%2000)
		whole := isJSON(strings.TrimSpace(s))
		for _, p := range partsOf(t, s, room) {
			if !utf8.ValidString(p) {
				t.Fatalf("broken text: %q", p)
			}
			if whole && !json.Valid([]byte(p)) && len(s) > room {
				if _, _, ok := cutJSON(strings.TrimSpace(s), room-100); ok && isJSON(strings.TrimSpace(p)) {
					t.Fatalf("half JSON: %q", p)
				}
			}
		}
	})
}

var moreID = regexp.MustCompile(`with id (ans_\w+) and part (\d+)`)

func TestALongAnswerIsReadToItsEnd(t *testing.T) {
	t.Parallel()
	var lines strings.Builder
	for i := range 4000 {
		fmt.Fprintf(&lines, "line %d of it\n", i)
	}
	text := lines.String()
	box, err := Default(Deps{})
	if err != nil {
		t.Fatal(err)
	}
	box.tools = append(box.tools, Tool{Name: "long", Schema: obj(nil), Scope: "x.read", Call: func(context.Context, Caller, json.RawMessage) (Result, error) {
		return Result{Text: text}, nil
	}})
	open := true
	c := Caller{Kind: "agent", ID: "a", Room: 9000, Can: func(string) bool { return open }}
	ctx := chatref.With(t.Context(), chatref.Ref{Chat: "chat_1"})
	res, err := box.Call(ctx, c, "long", nil)
	var got strings.Builder
	first := ""
	for n := 1; ; n++ {
		if err != nil || len(res.Text) > 9000 {
			t.Fatal(err, len(res.Text))
		}
		i := strings.LastIndex(res.Text, "\n[part ")
		if i < 0 {
			t.Fatalf("no note: %.200s", res.Text)
		}
		got.WriteString(res.Text[:i] + "\n")
		m := moreID.FindStringSubmatch(res.Text[i:])
		if m == nil {
			break
		}
		first = `{"id":"` + m[1] + `","part":2}`
		if m[2] != strconv.Itoa(n+1) {
			t.Fatal(m)
		}
		res, err = box.Call(ctx, c, MoreTool, json.RawMessage(`{"id":"`+m[1]+`","part":`+m[2]+`}`))
	}
	if strings.TrimSpace(got.String()) != strings.TrimSpace(text) {
		t.Fatal("something is missing", got.Len(), len(text))
	}
	other := c
	other.ID = "b"
	if _, err := box.Call(ctx, other, MoreTool, json.RawMessage(first)); !errors.Is(err, ErrNoMore) {
		t.Fatal("somebody else reads it:", err)
	}
	if _, err := box.Call(chatref.With(ctx, chatref.Ref{Chat: "chat_2"}), c, MoreTool, json.RawMessage(first)); !errors.Is(err, ErrNoMore) {
		t.Fatal("another chat reads it:", err)
	}
	open = false
	if _, err := box.Call(ctx, c, MoreTool, json.RawMessage(first)); !errors.Is(err, ErrDenied) {
		t.Fatal("it is read without the right to it:", err)
	}
	open = true
	box.held.now = func() time.Time { return time.Now().Add(holdFor + time.Second) }
	if _, err := box.Call(ctx, c, MoreTool, json.RawMessage(first)); !errors.Is(err, ErrNoMore) {
		t.Fatal("it is kept for ever:", err)
	}
	closed := c
	closed.List = "svc"
	if _, ok := closed.offered(box.moreTool()); ok {
		t.Fatal("a program with a closed list has the tool")
	}
}

func TestAnswersKeptAreBounded(t *testing.T) {
	t.Parallel()
	a := &answers{}
	for i := range 100 {
		a.keep("a"+strconv.Itoa(i%10), "x", strings.Repeat("x", maxHeld), 1)
	}
	all, own := 0, 0
	for _, h := range a.list {
		all += len(h.text)
		if h.by == "a1" {
			own++
		}
	}
	if all > maxHeldAll || own > maxHeldBy {
		t.Fatal(all, own)
	}
}

func TestRoomOfACaller(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		c    Caller
		want int
	}{
		{Caller{Kind: "agent"}, MaxTextBytes},
		{Caller{Kind: "agent", Room: 8800}, 8800},
		{Caller{Kind: "token"}, RoomOutside},
		{Caller{Kind: "owner"}, RoomOutside},
		{Caller{Kind: "agent", Room: 1}, minRoom},
		{Caller{Kind: "agent", Room: 1 << 30}, MaxTextBytes},
	} {
		if got := tc.c.room(); got != tc.want {
			t.Errorf("%+v has room for %d", tc.c, got)
		}
	}
}
