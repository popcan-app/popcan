package signin

import (
	"strings"
	"testing"
	"time"
)

func TestStartShowsNoPartOfASecret(t *testing.T) {
	t.Parallel()
	now := time.Now()
	for _, value := range []string{"pa55-Wörd-77", "aXbaXb", "zzzz", "a&b<c d"} {
		m := NewMask(func() time.Time { return now })
		m.Add(value, now.Add(time.Hour))
		whole := "It says " + value + " here, and " + value
		for i := range whole {
			got := m.Start(whole[:i])
			for n := 1; n <= len(value); n++ {
				if strings.HasSuffix(got, value[:n]) {
					t.Fatalf("%q shows %d letters of the value", value, n)
				}
			}
			if strings.Contains(got, value) {
				t.Fatalf("%q is shown", value)
			}
		}
		if got := m.Start(whole + "."); !strings.HasPrefix(got, "It says "+Hidden+" here, and ") {
			t.Fatal(got)
		}
	}
	if got := (*Mask)(nil).Start("abc"); got != "abc" {
		t.Fatal(got)
	}
}

func TestStartShowsNoPartOfASecretThatBeginsWithAnother(t *testing.T) {
	t.Parallel()
	now := time.Now()
	m := NewMask(func() time.Time { return now })
	for _, v := range []string{"4711", "4711-xyz", "xy99zz"} {
		m.Add(v, now.Add(time.Hour))
	}
	whole := "It says 4711-xyz"
	for i := len("It says "); i < len(whole); i++ {
		if got := m.Start(whole[:i]); got != "It says " {
			t.Fatalf("%q", got)
		}
	}
	if got := m.Start(whole + "."); got != "It says "+Hidden+"." {
		t.Fatalf("%q", got)
	}
}
