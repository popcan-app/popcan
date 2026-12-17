package deviceapi

import (
	"encoding/json"
	"testing"
)

func TestAnyNamedFrameCounts(t *testing.T) {
	for in, want := range map[string]bool{
		`{}`: false, `{"frame":null}`: false, `{"frame":false}`: false, `{"frame":""}`: false,
		`{"frame":true}`: true, `{"frame":"https://pay.example"}`: true, `{"frame":0}`: true, `{"frame":{"id":"x"}}`: true, `{"frame":" "}`: true,
	} {
		var f WebForm
		if err := json.Unmarshal([]byte(in), &f); err != nil || bool(f.Frame) != want {
			t.Errorf("%s: %v %v", in, f.Frame, err)
		}
	}
}
