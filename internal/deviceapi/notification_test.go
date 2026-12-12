package deviceapi_test

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/deviceapi"
)

func TestDecodeNotification(t *testing.T) {
	many := func(n int, item func(i int) any) []any {
		out := make([]any, n)
		for i := range out {
			out[i] = item(i)
		}
		return out
	}
	enc := func(v any) []byte {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	cases := []struct {
		name     string
		data     []byte
		err      bool
		messages int
		actions  int
		last     string
	}{
		{"messaging style", []byte(`{"key":"k","package":"app.example","title":"Ada","messages":[{"time":1,"sender":"Ada","text":"Lunch?"},{"time":2,"text":"Sure"}],"conversationTitle":"Lunch"}`), false, 2, 0, "Sure"},
		{"no key", []byte(`{"package":"app.example","messages":[]}`), true, 0, 0, ""},
		{"not json", []byte(`{"key":`), true, 0, 0, ""},
		{"wrong types", []byte(`{"key":"k","messages":"many"}`), true, 0, 0, ""},
		{
			"flood keeps the newest messages and the first actions",
			enc(map[string]any{
				"key":      "k",
				"messages": many(500, func(i int) any { return map[string]any{"sender": "s", "text": strconv.Itoa(i)} }),
				"actions":  many(100, func(i int) any { return map[string]any{"index": i, "title": "a"} }),
			}),
			false, deviceapi.MaxNotificationMessages, deviceapi.MaxNotificationActions, "499",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			n, err := deviceapi.DecodeNotification(tc.data)
			if tc.err {
				if !errors.Is(err, deviceapi.ErrProtocol) {
					t.Fatalf("want ErrProtocol, got %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(n.Messages) != tc.messages || len(n.Actions) != tc.actions {
				t.Fatalf("messages %d actions %d", len(n.Messages), len(n.Actions))
			}
			if tc.messages > 0 && n.Messages[len(n.Messages)-1].Text != tc.last {
				t.Fatalf("last message %q", n.Messages[len(n.Messages)-1].Text)
			}
		})
	}
}

func TestDecodeNotificationRemoved(t *testing.T) {
	long := strings.Repeat("k", 1025)
	for _, tc := range []struct {
		name string
		data string
		key  string
		err  bool
	}{
		{"key and reason", `{"key":"0|app.example|1|null|10123","reason":8}`, "0|app.example|1|null|10123", false},
		{"no key", `{"reason":2}`, "", true},
		{"not json", `{"key"`, "", true},
		{"key too long", `{"key":"` + long + `"}`, "", true},
		{"wrong type", `{"key":5}`, "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			k, err := deviceapi.DecodeNotificationRemoved([]byte(tc.data))
			if (err != nil) != tc.err || k != tc.key {
				t.Fatalf("got %q %v", k, err)
			}
		})
	}
}
