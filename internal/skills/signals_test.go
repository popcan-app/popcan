package skills

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestASecretIsMaskedBehindItsEscapes(t *testing.T) {
	t.Parallel()
	hide := func(b []byte) []byte { return []byte(strings.ReplaceAll(string(b), `pa*ss_1`, "***")) }
	for in, want := range map[string]string{
		`{"blocks":[{"text":"It is pa\\*ss\\_1 \\[x\\]"}]}`:                              `{"blocks":[{"text":"It is *** [x]"}]}`,
		`{"blocks":[{"type":"text","text":"pa\\*ss\\_1 \\[pay\\](https://a.example)"}]}`: `{"blocks":[{"text":"\\*\\*\\* \\[pay\\](https://a.example)","type":"text"}]}`,
		`{"blocks":[{"text":"It is 2\\*3"}]}`:                                            `{"blocks":[{"text":"It is 2\\*3"}]}`,
		`{"blocks":[]}`:                                                                  `{"blocks":[]}`,
	} {
		if got := string(hideEscaped(json.RawMessage(in), hide)); got != want {
			t.Errorf("%s\n%s", got, want)
		}
	}
}

func TestClockAt(t *testing.T) {
	t.Parallel()
	c := ClockAt(time.Date(2027, 1, 15, 9, 5, 0, 0, time.FixedZone("Here", 3600)))
	if c.Date != "2027-01-15" || c.Time != "09:05" || c.Weekday != "fri" || c.Hour != 9 || c.Minute != 5 || c.Zone != "Here" {
		t.Fatalf("%+v", c)
	}
}
