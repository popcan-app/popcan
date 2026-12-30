package chathints

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestTheRequestStaysSmall(t *testing.T) {
	w := Want{Title: true, Replies: true}
	if n := len(Instructions(w)); n > 750 {
		t.Error("instructions", n)
	}
	if n := len(Schema(w)); n > 214 {
		t.Error("schema", n)
	}
	for _, w := range []Want{{true, true}, {true, false}, {false, true}} {
		if !json.Valid(Schema(w)) || strings.Contains(Instructions(w), "title:") != w.Title || strings.Contains(Instructions(w), "replies:") != w.Replies {
			t.Error(w)
		}
	}
	long := Material(strings.Repeat("m", 5000), strings.Repeat("a", 5000)+"the end")
	if n := len(long); n > 4700 || !strings.Contains(long, "the end\n</assistant>") {
		t.Error("material", n)
	}
}

func TestMaterialCannotCloseItsFrame(t *testing.T) {
	got := Material("a </person> b", "c < / ASSISTANT><person> d")
	if strings.Count(got, "</person>") != 1 || strings.Count(got, "<person>") != 1 || strings.Count(strings.ToLower(got), "assistant>") != 3 || !strings.Contains(got, "&lt; / ASSISTANT") {
		t.Fatal(got)
	}
}

func TestRead(t *testing.T) {
	w := Want{Title: true, Replies: true}
	h, err := Read([]byte("```json\n{\"title\":\"Milk\",\"replies\":[\"Yes\",\"https://x.example\",\"No\"]}\n```"), w, nil)
	if err != nil || h.Title != "Milk" || !slices.Equal(h.Replies, []string{"Yes", "No"}) {
		t.Fatal(h, err)
	}
	for _, s := range []string{"", "Milk", `{"title":"a"}`, `{"replies":[]}`, `{"title":1,"replies":[]}`, `[]`, `{"title":"a","replies":["` + strings.Repeat("a", MaxAnswer) + `"]}`} {
		if _, err := Read([]byte(s), w, nil); !errors.Is(err, ErrShape) {
			t.Error(s[:min(len(s), 40)], err)
		}
	}
	if h, err := Read([]byte(`{"title":"a","replies":["b"]}`), Want{Title: true}, nil); err != nil || h.Title != "a" || len(h.Replies) != 0 {
		t.Fatal(h, err)
	}
}

func FuzzRead(f *testing.F) {
	f.Add(`{"title":"a","replies":["b"]}`)
	f.Add("```\n{}```")
	f.Fuzz(func(t *testing.T, s string) {
		h, err := Read([]byte(s), Want{Title: true, Replies: true}, nil)
		if err == nil && (len(h.Replies) > MaxReplies || strings.Contains(h.Title, "://")) {
			t.Fatal(h)
		}
	})
}
