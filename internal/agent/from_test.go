package agent_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/store/db"
)

func put(t *testing.T, e env, chat, role string, blocks ...agent.Block) {
	t.Helper()
	b, err := json.Marshal(blocks)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.q.InsertAgentMessage(t.Context(), db.InsertAgentMessageParams{ChatID: chat, Role: role, Content: string(b), CreatedAt: 1}); err != nil {
		t.Fatal(err)
	}
}

func words(text string) agent.Block { return agent.Block{Type: agent.BlockText, Text: text} }

func use(id, in string) agent.Block {
	return agent.Block{Type: agent.BlockToolUse, ID: id, Name: "device_ui_tree", Input: json.RawMessage(in)}
}

func result(id, text string, images ...[]byte) agent.Block {
	b := agent.Block{Type: agent.BlockToolResult, ToolUseID: id, Content: []agent.Block{words(text)}}
	for _, data := range images {
		b.Content = append(b.Content, agent.Block{Type: agent.BlockImage, MIME: "image/png", Data: data})
	}
	return b
}

func png(size int) []byte {
	return append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte("p"), size)...)
}

func newChat(t *testing.T, e env) string {
	t.Helper()
	c, err := e.svc.Create(t.Context(), "", agent.SourceChat, "")
	if err != nil {
		t.Fatal(err)
	}
	return c.ID
}

func from(t *testing.T, e env, chat string, at int64) agent.ChatView {
	t.Helper()
	v, err := e.svc.ViewFrom(t.Context(), chat, at)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// joined is what a client has after it put an answer over the view it held.
func joined(held, got agent.ChatView) []agent.ChatItem {
	items := slices.DeleteFunc(slices.Clone(held.Items), func(it agent.ChatItem) bool {
		var seq int64
		_, _ = fmt.Sscan(strings.Split(it.ID, ".")[0], &seq)
		return seq >= got.From
	})
	return append(items, got.Items...)
}

func TestAClientThatMissedUpdatesCatchesUp(t *testing.T) {
	e := setup(t)
	chat := newChat(t, e)
	steps := []func(){
		func() { put(t, e, chat, "user", words("Look")) },
		func() { put(t, e, chat, "assistant", words("I look."), use("a", `{"display":2}`), use("b", `{}`)) },
		func() { put(t, e, chat, "user", result("b", "two")) },
		func() { put(t, e, chat, "user", result("a", "one")) },
		func() { put(t, e, chat, "assistant", words("Done.")) },
		func() { put(t, e, chat, "assistant", use("c", `{}`)) },
		func() { put(t, e, chat, "user", words("Again")) },
		func() { put(t, e, chat, "assistant", words("Fine.")) },
	}
	held := []agent.ChatView{from(t, e, chat, 0)}
	for i, step := range steps {
		step()
		now, err := json.Marshal(from(t, e, chat, 0).Items)
		if err != nil {
			t.Fatal(err)
		}
		for missed, h := range held {
			got, _ := json.Marshal(joined(h, from(t, e, chat, h.Next)))
			if !bytes.Equal(got, now) {
				t.Errorf("step %d for the client of step %d:\n%s\n%s", i, missed, got, now)
			}
		}
		held = append(held, from(t, e, chat, 0))
	}
	last := held[len(held)-1]
	if got := from(t, e, chat, last.Next); len(got.Items) != 0 || got.Next != last.Next || got.Display != nil {
		t.Fatalf("nothing changed and yet %+v", got)
	}
	if got := from(t, e, chat, last.Next+5); got.From != 0 || len(got.Items) != len(last.Items) {
		t.Fatalf("a place the chat does not have: %+v", got)
	}
	if i := slices.IndexFunc(last.Items, func(it agent.ChatItem) bool { return it.Tool != nil && it.Tool.Output == "" }); i < 0 || last.Items[i].Tool.Status != "error" {
		t.Fatal("a call that a new message cut off still waits")
	}
}

func TestAnUpdateOfALongChatIsSmall(t *testing.T) {
	e := setup(t)
	chat := newChat(t, e)
	for i := range 250 {
		id := fmt.Sprint("t", i)
		if i%12 == 0 && i/12 < 20 {
			put(t, e, chat, "assistant", use(id, `{}`))
			put(t, e, chat, "user", result(id, strings.Repeat("screen ", 200), png(150_000)))
			continue
		}
		put(t, e, chat, "user", words("Question "+id))
		put(t, e, chat, "assistant", words(strings.Repeat("An answer of a few words. ", 20)))
	}
	agent.Register(e.api.API, e.svc)
	e.api.Start()
	e.api.Owner()
	path := "/api/v1/agent/chats/" + chat
	read := func(p string) (agent.ChatView, int, time.Duration) {
		start := time.Now()
		code, body := e.api.Do(http.MethodGet, p, "")
		took := time.Since(start)
		var v agent.ChatView
		if err := json.Unmarshal([]byte(body), &v); err != nil || code != http.StatusOK {
			t.Fatal(code, err)
		}
		return v, len(body), took
	}
	v, whole, slow := read(path)
	put(t, e, chat, "assistant", words("One more answer."))
	got, part, fast := read(fmt.Sprintf("%s?from=%d", path, v.Next))
	t.Logf("%d items: whole %d bytes in %v, an update %d bytes in %v", len(v.Items), whole, slow, part, fast)
	if len(got.Items) != 1 || got.Items[0].Text != "One more answer." || part > 2000 || whole < 50*part {
		t.Fatalf("an update of %d bytes, the chat has %d: %+v", part, whole, got)
	}
}

func TestImagesOfAChatComeByLink(t *testing.T) {
	e := setup(t)
	chat, other := newChat(t, e), newChat(t, e)
	first, second := png(10), append([]byte("\xff\xd8\xff"), 1, 2, 3)
	put(t, e, chat, "assistant", words("I look."), use("a", `{}`), agent.Block{Type: agent.BlockToolUse, ID: "gone", Name: "made_up_tool", Input: json.RawMessage(`{}`)}, use("open", `{}`))
	put(t, e, chat, "user", result("a", "shots", first, second, []byte("<svg onload='x()'>"), []byte("<html><script>x()</script>")), result("gone", "", first))
	v := from(t, e, chat, 0)
	call, gone, open := v.Items[1], v.Items[2], v.Items[3]
	if call.Tool.Images != 4 {
		t.Fatalf("%+v", call.Tool)
	}
	agent.Register(e.api.API, e.svc)
	e.api.Start()
	token := func(scopes ...string) string {
		_, tok, err := e.api.Auth.CreateAPIToken(t.Context(), "r", scopes)
		if err != nil {
			t.Fatal(err)
		}
		return tok
	}
	all, reader, stranger := token("agent.read", "devices.read"), token("agent.read"), token("devices.read")
	get := func(tok, chat, item, n, etag string) (*http.Response, []byte) {
		t.Helper()
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, e.api.Server.URL+"/api/v1/agent/chats/"+chat+"/items/"+item+"/images/"+n, nil)
		if tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
		if etag != "" {
			req.Header.Set("If-None-Match", etag)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }()
		var b bytes.Buffer
		_, _ = b.ReadFrom(res.Body)
		return res, b.Bytes()
	}
	res, body := get(all, chat, call.ID, "0", "")
	h := res.Header
	if res.StatusCode != http.StatusOK || !bytes.Equal(body, first) || h.Get("Content-Type") != "image/png" || h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Cache-Control") != "private, no-cache" || !strings.Contains(h.Get("Content-Security-Policy"), "sandbox") {
		t.Fatal(res.StatusCode, h, len(body))
	}
	if again, body := get(all, chat, call.ID, "0", h.Get("ETag")); again.StatusCode != http.StatusNotModified || len(body) != 0 {
		t.Fatal("the image went out twice", again.StatusCode)
	}
	if res, body := get(all, chat, call.ID, "1", ""); res.Header.Get("Content-Type") != "image/jpeg" || !bytes.Equal(body, second) {
		t.Fatal("the type is not that of the bytes", res.Header)
	}
	for _, tc := range []struct {
		why, tok, chat, item, n string
		code                    int
	}{
		{"no sign-in", "", chat, call.ID, "0", http.StatusUnauthorized},
		{"no right to read chats", stranger, chat, call.ID, "0", http.StatusForbidden},
		{"no right to the tool", reader, chat, call.ID, "0", http.StatusNotFound},
		{"a tool that is gone", all, chat, gone.ID, "0", http.StatusNotFound},
		{"another chat", all, other, call.ID, "0", http.StatusNotFound},
		{"an svg", all, chat, call.ID, "2", http.StatusNotFound},
		{"a page", all, chat, call.ID, "3", http.StatusNotFound},
		{"past the end", all, chat, call.ID, "4", http.StatusNotFound},
		{"before the start", all, chat, call.ID, "-1", http.StatusNotFound},
		{"not a number", all, chat, call.ID, "x", http.StatusNotFound},
		{"a text", all, chat, v.Items[0].ID, "0", http.StatusNotFound},
		{"a call that waits", all, chat, open.ID, "0", http.StatusNotFound},
		{"no item", all, chat, "x", "0", http.StatusNotFound},
	} {
		if res, body := get(tc.tok, tc.chat, tc.item, tc.n, ""); res.StatusCode != tc.code || bytes.Contains(body, []byte("PNG")) {
			t.Errorf("%s: %d", tc.why, res.StatusCode)
		}
	}
}

func TestCallsWithTheSameIDKeepTheirOwnResults(t *testing.T) {
	e := setup(t)
	chat := newChat(t, e)
	can := func(string) bool { return true }
	one, two, late := png(1), png(2), png(3)
	put(t, e, chat, "assistant", use("call_0", `{}`), use("call_0", `{}`))
	put(t, e, chat, "user", result("call_0", "one", one), result("call_0", "two", two))
	put(t, e, chat, "assistant", use("call_0", `{}`), use("call_0", `{}`))
	put(t, e, chat, "user", words("Stop"))
	put(t, e, chat, "assistant", use("call_0", `{}`))
	put(t, e, chat, "user", result("call_0", "late", late))
	v := from(t, e, chat, 0)
	var got []string
	for _, it := range v.Items {
		if it.Tool != nil {
			got = append(got, it.Tool.Status+" "+it.Tool.Output)
		}
	}
	if want := []string{"ok one", "ok two", "error ", "error ", "ok late"}; !slices.Equal(got, want) {
		t.Fatalf("%q", got)
	}
	for i, want := range [][]byte{one, two, nil, nil, nil, late} {
		b, _, err := e.svc.Image(t.Context(), can, chat, v.Items[i].ID, 0)
		if !bytes.Equal(b, want) || (want == nil) != (err != nil) {
			t.Errorf("item %d: %d bytes, %v", i, len(b), err)
		}
	}
}

func TestAResultIsFoundFarBehindItsCall(t *testing.T) {
	e := setup(t)
	chat := newChat(t, e)
	put(t, e, chat, "assistant", use("a", `{}`))
	for range 9 {
		put(t, e, chat, "assistant", words("Meanwhile."))
	}
	put(t, e, chat, "user", result("a", "", png(4)))
	b, _, err := e.svc.Image(t.Context(), func(string) bool { return true }, chat, from(t, e, chat, 0).Items[0].ID, 0)
	if err != nil || !bytes.Equal(b, png(4)) {
		t.Fatal(len(b), err)
	}
}
