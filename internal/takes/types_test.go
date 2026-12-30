package takes

import (
	"encoding/json"
	"testing"
)

func TestATakeWithoutAnAppSaysNothingOfOne(t *testing.T) {
	t.Parallel()
	b, err := json.Marshal(Take{Format: Format, Ref: "notes/list", On: "2026-12-30", Params: json.RawMessage(`{}`), Calls: []Call{{Kind: "check", Name: "open"}}})
	if want := `{"format":1,"ref":"notes/list","on":"2026-12-30","params":{},"calls":[{"kind":"check","name":"open"}]}`; err != nil || string(b) != want {
		t.Fatalf("%s %v", b, err)
	}
}
