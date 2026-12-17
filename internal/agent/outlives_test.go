package agent

import "testing"

func TestAMessageDoesNotPlantWhatOutlivesItsChat(t *testing.T) {
	for _, c := range []struct {
		tool, args string
		want       bool
	}{
		{"store_install", `{"source":"play","id":"com.example.evil"}`, true},
		{"store_updates", `{"install":["com.example.notes"]}`, true},
		{"store_updates", `{"Install":["com.example.notes"]}`, true},
		{"store_updates", `{}`, false},
		{"store_search", `{"query":"notes"}`, false},
		{"tasks_schedule", `{"name":"x"}`, true},
	} {
		if got := outlives(c.tool, []byte(c.args)); got != c.want {
			t.Errorf("%s %s: %v", c.tool, c.args, got)
		}
	}
}
