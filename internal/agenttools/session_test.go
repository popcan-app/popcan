package agenttools

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestASessionIsANameOrAnObject(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]Session{
		`null`:                            {},
		`""`:                              {},
		`"work"`:                          {Name: "work"},
		`{"name":"work"}`:                 {Name: "work"},
		`{"name":"work","keep":"run"}`:    {Name: "work", Keep: KeepRun},
		`{"name":"work","keep":"always"}`: {Name: "work", Keep: KeepAlways},
		`{"name":"work","keep":1}`:        {Name: "work", Keep: 1},
		`{"name":"work","keep":"365"}`:    {Name: "work", Keep: 365},
		`{"name":"work","keep":"7 days"}`: {Name: "work", Keep: 7},
		`{"name":"work","keep":null}`:     {Name: "work"},
	} {
		var s Session
		if err := json.Unmarshal([]byte(in), &s); err != nil || s != want {
			t.Errorf("%s: %+v %v", in, s, err)
		}
	}
	for _, in := range []string{
		`"display_0"`, `"DISPLAY_7"`, `"default"`, `"Shared"`, `"main"`, `"none"`, `"null"`, `"a b"`, `"../x"`, `"` + strings.Repeat("a", 33) + `"`, `7`, `[]`, `{}`, `{"keep":"run"}`,
		`{"name":"a","keep":0}`, `{"name":"a","keep":366}`, `{"name":"a","keep":-1}`, `{"name":"a","keep":1.5}`, `{"name":"a","keep":"forever"}`, `{"name":"a","slot":"b"}`,
	} {
		var s Session
		if err := json.Unmarshal([]byte(in), &s); !errors.Is(err, ErrInvalid) || s != (Session{}) {
			t.Errorf("%s was taken: %+v %v", in, s, err)
		}
	}
}

func TestTheFlatFormIsTheSame(t *testing.T) {
	t.Parallel()
	var f FlatSession
	if err := json.Unmarshal([]byte(`{"session":"work","keep":30}`), &f); err != nil {
		t.Fatal(err)
	}
	if s, err := f.Wish(); err != nil || s != (Session{Name: "work", Keep: 30}) {
		t.Fatalf("%+v %v", s, err)
	}
	if _, err := (FlatSession{Keep: KeepRun}).Wish(); !errors.Is(err, ErrInvalid) {
		t.Fatalf("keep without a session: %v", err)
	}
	if s, err := (FlatSession{}).Wish(); err != nil || s != (Session{}) {
		t.Fatalf("no session: %+v %v", s, err)
	}
}

func TestLonger(t *testing.T) {
	t.Parallel()
	order := []Keep{KeepRun, 1, 30, MaxKeepDays, KeepAlways}
	for i, a := range order {
		for j, b := range order {
			if a.Longer(b) != (i > j) {
				t.Errorf("%s longer than %s: %v", a, b, a.Longer(b))
			}
		}
		if KeepUnset.Longer(a) {
			t.Errorf("nothing asked is longer than %s", a)
		}
	}
}

func FuzzSession(f *testing.F) {
	for _, s := range []string{`"a"`, `{"name":"a","keep":"run"}`, `{"name":"display_1"}`, `{`} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		var s Session
		if s.UnmarshalJSON(b) == nil && s.Name != "" && !ValidSessionName(s.Name) {
			t.Fatalf("took %q", s.Name)
		}
	})
}
