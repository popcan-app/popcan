package folders

import (
	"errors"
	"strings"
	"testing"
)

func TestTheDiskOfAJobIsTheOneMounted(t *testing.T) {
	t.Parallel()
	for want, here := range map[string][]mountLine{
		"":                  {{"8:2", "/", "/"}, {"8:2", "/shared", Shared}, {"0:50", "/apps/data", Apps}},
		"one app":           {{"0:50", "/apps/data/one", Apps + "/one"}},
		"!the main disk":    {{"8:2", "/data", Apps}},
		"!a part elsewhere": {{"0:50", "/apps/data/one", Apps + "/one"}, {"8:2", "/data/two", Apps + "/two"}},
		"!nothing":          {{"0:50", "/", "/"}},
	} {
		if err := lieOn("0:50", here); strings.HasPrefix(want, "!") != errors.Is(err, ErrAway) {
			t.Errorf("%s: %v", want, err)
		}
	}
}

func TestWho(t *testing.T) {
	t.Parallel()
	passwd := []byte("root:x:0:0:root:/root:/bin/sh\nbroken\nnode:x:1000:1001::/home/node:/bin/sh\nbad:x:-1:0::/:\nhuge:x:4294967295:0::/:\n")
	group := []byte("root:x:0:\nwww:x:33:\n")
	for name, want := range map[string][2]int{
		"": {0, 0}, "0": {0, 0}, "node": {1000, 1001}, "1000": {1000, 1001}, "1234": {1234, 0}, "node:www": {1000, 33}, "7:8": {7, 8},
	} {
		if u, g, err := who(name, passwd, group); err != nil || u != want[0] || g != want[1] {
			t.Errorf("%q: %d %d %v", name, u, g, err)
		}
	}
	for _, name := range []string{"nobody", "node:nobody", "bad", "huge", "4294967295", "-1"} {
		if u, g, err := who(name, passwd, group); !errors.Is(err, ErrUser) {
			t.Errorf("%q: %d %d %v", name, u, g, err)
		}
	}
}

func TestPathsClimbNowhere(t *testing.T) {
	t.Parallel()
	for _, p := range []string{"", "/", "/a", "a/", "a//b", "..", "a/../b", "./a", "a/.", "a\x00b"} {
		if got, err := parts(p); err == nil {
			t.Errorf("%q: %v", p, got)
		}
	}
	if got, err := parts("a/b c"); err != nil || len(got) != 2 {
		t.Error(got, err)
	}
	if got, err := parts("."); err != nil || got != nil {
		t.Error(got, err)
	}
}

func TestOnlyTheFolderOfThePlanIsMounted(t *testing.T) {
	t.Parallel()
	here := mounts([]byte("1 0 8:1 / / rw - ext4 /dev/a rw\n2 1 8:1 /lib/apps/data /apps/data rw shared:1 - ext4 /dev/a rw\n3 1 8:1 /lib/apps/shared /apps/shared rw - ext4 /dev/a rw\n"))
	there := func(root string) []mountLine {
		return mounts([]byte("9 1 0:5 / / rw - overlay overlay rw\n10 9 8:1 " + root + " /data rw - ext4 /dev/a rw\n"))
	}
	want := []Mounted{{Path: "one/my data"}}
	if err := same(want, here, there(`/lib/apps/data/one/my\040data`)); err != nil {
		t.Error(err)
	}
	for _, root := range []string{"/lib/apps/data/two", "/lib/apps/data/one", "/", "/lib/apps/shared/one/my\\040data"} {
		if err := same(want, here, there(root)); !errors.Is(err, ErrOther) {
			t.Errorf("%s: %v", root, err)
		}
	}
	if err := same([]Mounted{{Shared: true, Path: "."}}, here, there("/lib/apps/shared")); err != nil {
		t.Error(err)
	}
	if err := same(append(want, want...), here, there(`/lib/apps/data/one/my\040data`)); !errors.Is(err, ErrOther) {
		t.Errorf("one mount for two: %v", err)
	}
	for name, ms := range map[string][]mountLine{"nothing": nil, "another disk": mounts([]byte("10 9 8:2 /lib/apps/data/one/my\\040data /data rw - ext4 /dev/b rw\n"))} {
		if err := same(want, here, ms); !errors.Is(err, ErrOther) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestAResultSaysWhatWasWrong(t *testing.T) {
	t.Parallel()
	for _, err := range []error{ErrLink, ErrUser, ErrOther, ErrJob} {
		if got := (Result{Error: word(err)}).Fault(); !errors.Is(got, err) {
			t.Error(err, got)
		}
	}
	if (Result{}).Fault() != nil || (Result{Error: word(errors.New("x"))}).Fault() == nil {
		t.Error("nothing and something else")
	}
	if _, err := Decode(`{"make":[],"other":1}`); !errors.Is(err, ErrJob) {
		t.Error(err)
	}
}

func FuzzWho(f *testing.F) {
	f.Add("node:www", []byte("node:x:1:1:::\n"), []byte("www:x:3:\n"))
	f.Fuzz(func(t *testing.T, name string, passwd, group []byte) {
		if u, g, err := who(name, passwd, group); err == nil && (u < 0 || g < 0) {
			t.Fatal(u, g)
		}
	})
}
