package agent

import (
	"encoding/json"
	"strings"
	"testing"
)

func FuzzAnthropicStream(f *testing.F) {
	f.Add(`{"type":"message_start","message":{"model":"m"}}
{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"a","name":"b","input":{}}}
{"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{"}}
{"type":"message_stop"}`)
	f.Add(`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":"a"}}
{"type":"content_block_delta","index":0,"delta":{"type":"citations_delta"}}
{"type":"content_block_start","index":1,"content_block":{"type":"fallback"}}
{"type":"message_stop"}`)
	f.Fuzz(func(t *testing.T, all string) {
		s := anthropicStream{said: func(int, string) {}}
		for e := range strings.SplitSeq(all, "\n") {
			if s.event([]byte(e)) != nil {
				return
			}
		}
		r, err := s.response()
		if err != nil {
			return
		}
		for _, b := range r.Content {
			if b.Type == BlockToolUse && (b.ID == "" || b.Name == "") {
				t.Fatal("tool use without id or name")
			}
		}
		if _, err := json.Marshal(r.Content); err != nil {
			t.Fatal(err)
		}
	})
}

func TestEveryCallInAHistoryIsAnswered(t *testing.T) {
	use := func(id string) Block { return Block{Type: BlockToolUse, ID: id, Name: "look"} }
	res := func(id string) Block { return Block{Type: BlockToolResult, ToolUseID: id} }
	text := Block{Type: BlockText, Text: "go on"}
	shape := func(h []Message) string {
		var out []string
		for _, m := range h {
			s := []string{m.Role}
			for _, b := range m.Content {
				failed := ""
				if b.IsError {
					failed = "!"
				}
				s = append(s, b.Type+b.ID+b.ToolUseID+failed)
			}
			out = append(out, strings.Join(s, " "))
		}
		return strings.Join(out, "; ")
	}
	for _, c := range []struct {
		in   []Message
		want string
	}{
		{[]Message{{"assistant", []Block{use("a"), use("b")}}, {"user", []Block{text}}}, "assistant tool_usea tool_useb; user tool_resulta! tool_resultb! text"},
		{[]Message{{"assistant", []Block{use("a")}}, {"assistant", []Block{use("b")}}, {"user", []Block{res("b")}}, {"user", []Block{res("a")}}, {"user", []Block{text}}}, "assistant tool_usea; assistant tool_useb; user tool_resultb; user tool_resulta; user text"},
		{[]Message{{"assistant", []Block{use("a")}}, {"user", []Block{res("a")}}, {"assistant", []Block{use("a")}}, {"user", []Block{text}}}, "assistant tool_usea; user tool_resulta; assistant tool_usea; user tool_resulta! text"},
		{[]Message{{"assistant", []Block{use("a")}}}, "assistant tool_usea; user tool_resulta!"},
	} {
		if got := shape(answered(c.in)); got != c.want {
			t.Errorf("got  %s\nwant %s", got, c.want)
		}
	}
}
