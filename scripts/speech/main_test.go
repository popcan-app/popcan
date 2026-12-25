package main

import (
	"strings"
	"testing"
)

const run = `{"run":{"engine":"e","lang":"en","loadCpu":0.5,"peakMiB":130,"baseMiB":30,"diskMiB":40}}
`

func TestScore(t *testing.T) {
	t.Parallel()
	var words []string
	for range 2 {
		for _, w := range []string{"four", "eight", "two", "one", "again"} {
			words = append(words, `{"text":"`+w+`","start":0,"end":0,"conf":1}`)
		}
	}
	all := "[" + strings.Join(words, ",") + "]"
	in := run +
		`{"file":"a","lang":"en","code":"4821","times":2,"channel":"clean","begins":1,"ends":3,"seconds":5,"cpu":1,"words":` + all +
		`,"heard":[{"at":2,"took":0,"text":"four eight"},{"at":3.5,"took":0.25,"text":"four eight two one"}]}` + "\n" +
		`{"file":"b","lang":"en","code":"4827","times":2,"channel":"bad","seconds":5,"cpu":1,"words":` + all + "}\n"
	var out strings.Builder
	if err := score(strings.NewReader(in), &out, true); err != nil {
		t.Fatal(err)
	}
	if want := "| e | en | 2 | 87.5 | 50.0 | 100.0 / - / 0.0 | 50.0 | 1 | 0.75 | 0.200 | 0.5 | 100 | 40 |"; !strings.Contains(out.String(), want) {
		t.Errorf("got %s", out.String())
	}
	if !strings.Contains(out.String(), `code 4827 read "4821" sure true`) {
		t.Error("the miss is not listed")
	}
	for _, bad := range []string{"", run, "{", `{"code":"1"}`} {
		if score(strings.NewReader(bad), &out, false) == nil {
			t.Errorf("%q is accepted", bad)
		}
	}
}

func TestDistance(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		a, b string
		want int
	}{{"", "", 0}, {"482113", "482113", 0}, {"482113", "48213", 1}, {"482113", "4821134", 1}, {"4821", "", 4}, {"", "48", 2}, {"1234", "2234", 1}} {
		if got := distance(c.a, c.b); got != c.want {
			t.Errorf("%q %q: %d", c.a, c.b, got)
		}
	}
}
