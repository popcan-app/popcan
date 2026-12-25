package runner

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/scripthost"
)

func TestWhatAPageSessionAnswersIsChecked(t *testing.T) {
	t.Parallel()
	const good = `"browser":"b","server":"s","meta":{"title":"x"}`
	for name, c := range map[string]struct {
		answer string
		want   error
	}{
		"a page":               {`{"kind":"done","value":{` + good + `,"functions":["ask","$b_2"],"bookings":{"calls":{}},"shared":["LIMIT"]}}`, nil},
		"packages to fetch":    {`{"kind":"done","value":{"browser":"","server":"s","packages":{"a":"1.0.0"}}}`, nil},
		"another tree":         {`{"kind":"done","value":{` + good + `,"packages":{"a":"1.0.0"}}}`, scripthost.ErrPanic},
		"no page at all":       {`{"kind":"done","value":{"browser":"","server":"s"}}`, scripthost.ErrPanic},
		"too many packages":    {`{"kind":"done","value":{"server":"s","packages":{"a":"` + strings.Repeat("1", maxPageMeta+1) + `"}}}`, scripthost.ErrTooLarge},
		"no answer":            {`{"kind":"done"}`, scripthost.ErrPanic},
		"another kind":         {`{"kind":"log","value":{` + good + `}}`, scripthost.ErrPanic},
		"packages for a page":  {`{"kind":"done","value":{"code":"x"}}`, scripthost.ErrPanic},
		"no server half":       {`{"kind":"done","value":{"browser":"b"}}`, scripthost.ErrPanic},
		"a function's path":    {`{"kind":"done","value":{` + good + `,"functions":["../ask"]}}`, scripthost.ErrPanic},
		"a name with markup":   {`{"kind":"done","value":{` + good + `,"shared":["<b>"]}}`, scripthost.ErrPanic},
		"a name in bookings":   {`{"kind":"done","value":{` + good + `,"bookings":{"a b":{}}}}`, scripthost.ErrPanic},
		"too much of bookings": {`{"kind":"done","value":{` + good + `,"bookings":{"a":"` + strings.Repeat("x", maxPageMeta) + `"}}}`, scripthost.ErrTooLarge},
		"too large a page":     {`{"kind":"done","value":{"server":"s","browser":"` + strings.Repeat("x", MaxBundleCode+1) + `"}}`, scripthost.ErrTooLarge},
		"a refusal":            {`{"kind":"done","err":{"text":"page: 1:2: no","kinds":["invalid"]}}`, ErrPage},
		"a crash":              {`{"kind":"done","err":{"text":"x","kinds":["panic"]}}`, scripthost.ErrUnavailable},
	} {
		var ans bundleAnswer
		if err := json.Unmarshal([]byte(c.answer), &ans); err != nil {
			t.Fatal(name, err)
		}
		if _, err := pageOf(ans, map[string]string{}); !errors.Is(err, c.want) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

func FuzzPageAnswer(f *testing.F) {
	f.Add([]byte(`{"kind":"done","value":{"browser":"b","server":"s","functions":["ask"],"bookings":{"a":{}},"shared":["b"]}}`))
	f.Add([]byte(`{"kind":"done","err":{"text":"page: 1:2: no","kinds":["invalid"]}}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		var ans bundleAnswer
		if json.Unmarshal(data, &ans) != nil {
			return
		}
		p, err := pageOf(ans, nil)
		if err != nil {
			return
		}
		for _, name := range append(p.Functions, p.Shared...) {
			if strings.ContainsAny(name, "/.<>\"' ") || name == "" {
				t.Fatalf("name %q", name)
			}
		}
	})
}
