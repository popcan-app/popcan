package disks

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/machines/wire"
)

// shared are the examples of both files between root and the server. The tests of host read them too.
const shared = "../../host/testdata/disks"

var update = flag.Bool("update", false, "write the golden files")

func example(t testing.TB, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(shared, name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func compact(t *testing.T, b []byte) string {
	t.Helper()
	var out bytes.Buffer
	if err := json.Compact(&out, b); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func TestTheReportsOfRootAreRead(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"report", "report-one", "report-made", "report-going"} {
		text := example(t, name+".txt")
		d := Parse(text)
		if d == nil || d.Fit() == nil {
			t.Fatalf("%s: %+v", name, d)
		}
		got, err := json.MarshalIndent(d, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, '\n')
		golden := filepath.Join("testdata", name+".json")
		if *update {
			if err := os.WriteFile(golden, got, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if want, err := os.ReadFile(golden); err != nil || compact(t, got) != compact(t, want) {
			t.Errorf("%s: %v\n%s", name, err, got)
		}
		for line := range strings.Lines(string(text)) {
			f := strings.Fields(line)
			if f[0] == "format" {
				continue
			}
			// A line that is taken leaves something behind that is not there without it.
			rest := strings.Replace(string(text), line, "", 1)
			if without := Parse([]byte(rest)); len(f) != words[f[0]]+1 || reflect.DeepEqual(without, d) {
				t.Errorf("%s has a line that is passed over: %s", name, line)
			}
		}
	}
}

func TestWhatIsNoReport(t *testing.T) {
	t.Parallel()
	good := string(example(t, "report.txt"))
	for name, text := range map[string]string{
		"nothing": "", "another format": strings.Replace(good, "format 1", "format 2", 1), "no start": strings.Replace(good, "boot ", "root ", 1),
		"no time": strings.Replace(good, "\nat ", "\nto ", 1), "too long": good + strings.Repeat("#", maxReport),
	} {
		if Parse([]byte(text)) != nil {
			t.Errorf("%s is a report", name)
		}
	}
	if Read(func(string) ([]byte, error) { return nil, os.ErrNotExist }) != nil {
		t.Error("no file is a report")
	}
}

func TestALineInAnotherFormIsPassedOver(t *testing.T) {
	t.Parallel()
	print, id := strings.Repeat("a", 64), "0b1e7a52-3c4d-4e5f-8a9b-0c1d2e3f4a5b"
	const head = "format 1\nboot 1\nat 1\n"
	plain := Parse([]byte(head))
	for name, line := range map[string]string{
		"a short drive": "drive 1 " + print + " 1 sata 1 empty - -", "a long one": "drive 1 " + print + " 1 sata 1 empty - - - -", "two blanks": "drive 1 " + print + "  1 sata 1 empty - -",
		"a print": "drive 1 abc 1 sata 1 empty - - -", "a size": "drive 1 " + print + " -1 sata 1 empty - - -", "a huge size": "drive 1 " + print + " 99999999999999999999 sata 1 empty - - -",
		"a raw word": "drive 1 " + print + " 1 sata 1 empty <b> - -", "half an escape": "drive 1 " + print + " 1 sata 1 empty %4 - -", "a long word": "drive 1 " + print + " 1 sata 1 empty " + strings.Repeat("x", 65) + " - -",
		"a part of no drive": "part 1 1 1 ext4 - -", "an id": "disk ../../etc here 1 1 0 0 - -", "work nobody knows": "work " + id + " burn 1 1",
		"a folder of nobody": "folder Photos", "a wish nobody gave": "wish format 1", "no number": "wish look 0", "an end without a time": "ended ok soon -", "a word": "shell rm",
	} {
		if got := Parse([]byte(head + line + "\n")); !reflect.DeepEqual(got, plain) {
			t.Errorf("%s: %+v", name, got)
		}
	}
	d := Parse([]byte(head + "drive 1 " + print + " 1 warp 1 treasure a%0Ab%E2%80%AEc %FF%20 -\ndisk " + id + " melting 1 - 0 0 - -\nended odd 5 -\n"))
	if d.Drives[0].Contents != wire.DriveUnknown || d.Drives[0].Bus != "other" || d.Drives[0].Maker != "a b c" || d.Drives[0].Model != "?" || d.Disks[0].State != wire.DiskUnknown || d.Ended != "failed" {
		t.Errorf("%+v", d)
	}
}

func FuzzParse(f *testing.F) {
	for _, name := range []string{"report.txt", "report-one.txt", "report-made.txt", "report-going.txt"} {
		f.Add(example(f, name))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		if d := Parse(b); d != nil && d.Fit() == nil {
			t.Errorf("a report does not pass its own check: %+v", d)
		}
	})
}

// wishOf puts the words of a line where root looks for them.
func wishOf(line string) (w wire.DiskWish, ok bool) {
	f := strings.Split(line, " ")
	if len(f) < 2 {
		return w, false
	}
	n, err := strconv.ParseInt(f[1], 10, 64)
	w.Do, w.Number = wire.DiskDo(f[0]), n
	slots := map[wire.DiskDo][]*string{wire.DiskGuests: {&w.Print}, wire.DiskErase: {&w.Print, &w.Expect}}
	to, there := slots[w.Do]
	if !there {
		to = []*string{&w.Disk, &w.Expect}
	}
	if err != nil || len(f)-2 > len(to) {
		return w, false
	}
	for i, v := range f[2:] {
		*to[i] = v
	}
	return w, true
}

func TestTheWishesOfTheServer(t *testing.T) {
	t.Parallel()
	seen := map[wire.DiskDo]bool{}
	for line := range strings.Lines(string(example(t, "wishes.txt"))) {
		line = strings.TrimSuffix(line, "\n")
		w, ok := wishOf(line)
		if !ok || w.Check() != nil || w.Line() != line {
			t.Errorf("%q: %+v", line, w)
		}
		seen[w.Do] = true
	}
	if len(seen) != len(orders) {
		t.Errorf("examples of %d orders, there are %d", len(seen), len(orders))
	}
	for line := range strings.Lines(string(example(t, "wishes-refused.txt"))) {
		if w, ok := wishOf(strings.TrimSuffix(line, "\n")); ok && !errors.Is(w.Check(), wire.ErrMessage) {
			t.Errorf("%q is taken", line)
		}
	}
}

func TestWhatIsTypedBeforeAnErase(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		serial   string
		size     int64
		by, text string
	}{
		{"ZTT01234", 1, "serial", "1234"},
		{"wd-x9yz", 1, "serial", "x9yz"},
		{"", 4_000_787_030_016, "size", "4 TB"},
		{"123", 1_920_383_410_176, "size", "1.92 TB"},
		{"12 34", 500_107_862_016, "size", "500 GB"},
		{"ab\u00e4cd", 999_800_000_000, "size", "1 TB"},
		{"", 8_589_934_592, "size", "9 GB"},
	} {
		if by, text := confirms(tt.serial, tt.size); by != tt.by || text != tt.text {
			t.Errorf("%q %d: %s %q", tt.serial, tt.size, by, text)
		}
	}
	for typed, want := range map[string]bool{"X9yz": true, "x9 yz": true, "x9y": false, "": false, "xx9yz": false} {
		if confirmed(typed, "x9yz") != want {
			t.Errorf("%q", typed)
		}
	}
	if !confirmed("4tb", "4 TB") || confirmed("", "") {
		t.Error("a size")
	}
}

func TestTheExampleOfTheListIsOne(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile("testdata/list.json")
	if err != nil {
		t.Fatal(err)
	}
	var l DiskList
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(&l); err != nil {
		t.Fatal(err)
	}
	got, err := json.Marshal(l)
	if err != nil || string(got) != compact(t, b) {
		t.Errorf("%v\n%s", err, got)
	}
}
