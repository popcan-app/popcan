package contentline_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/contentline"
)

var room = contentline.Limits{Bytes: 1 << 16, Lines: 100, LineBytes: 1000}

func written(ps []contentline.Prop) string {
	var b strings.Builder
	for _, p := range ps {
		b.WriteString(p.Raw())
	}
	return b.String()
}

func TestLinesComeBackAsTheyWere(t *testing.T) {
	t.Parallel()
	for _, in := range []string{
		"SUMMARY;LANGUAGE=en:A long\r\n  title\r\n\tthat goes on\r\n",
		"item1.x-odd;X-P=\"a;b:c\",d:v\r\nthis is no property\r\nEND:VCARD\r\n",
		"NOTE;ENCODING=QUOTED-PRINTABLE:one=0D=0A=\r\ntwo\r\nTEL:1\r\n",
		"PHOTO;ENCODING=BASE64;JPEG:AAAA\r\n BBBB\r\n\r\nTEL:1\r\n",
	} {
		ps, err := contentline.Read([]byte(in), room)
		if err != nil || written(ps) != in {
			t.Errorf("%q became %q, %v", in, written(ps), err)
		}
	}
	ps, err := contentline.Read([]byte("\xef\xbb\xbfA:1\n\nB:2"), room)
	if err != nil || written(ps) != "A:1\r\nB:2\r\n" {
		t.Errorf("%q %v", written(ps), err)
	}
}

func TestAPropertyChangesOnlyWhereAsked(t *testing.T) {
	t.Parallel()
	ps, err := contentline.Read([]byte("item1.DTSTART;X-A=\"1;2\";tzid=Europe/Riga;VALUE=DATE-TIME:20270104T190000\r\n"), room)
	if err != nil || len(ps) != 1 {
		t.Fatal(ps, err)
	}
	for want, got := range map[string]contentline.Prop{
		"item1.DTSTART;X-A=\"1;2\";VALUE=DATE-TIME;TZID=UTC:x\r\n":     ps[0].With("x", []string{"TZID"}, "TZID=UTC"),
		"DTSTART;X-A=\"1;2\";tzid=Europe/Riga;VALUE=DATE-TIME:x\r\n":   ps[0].With("x", nil).Grouped(""),
		"b.DTSTART;X-A=\"1;2\";tzid=Europe/Riga;VALUE=DATE-TIME:x\r\n": ps[0].With("x", nil).Grouped("b"),
	} {
		if got.Raw() != want {
			t.Errorf("%q, want %q", got.Raw(), want)
		}
	}
}

func TestQuotes(t *testing.T) {
	t.Parallel()
	for _, v := range []string{"plain", `Mara "M" Example`, "a^b;c\nd", "^n"} {
		line := contentline.NewProp("ATTENDEE;CN="+contentline.Quote(v), "mailto:mara@example.org")
		ps, err := contentline.Read([]byte(line.Raw()), room)
		if err != nil || len(ps) != 1 || !ps[0].Known {
			t.Fatal(v, ps, err)
		}
		if got := contentline.Unquote(ps[0].Params["CN"][0]); got != v {
			t.Errorf("%q became %q", v, got)
		}
	}
}

func TestReadHasLimits(t *testing.T) {
	t.Parallel()
	for name, in := range map[string]string{
		"bytes": strings.Repeat("A:1\n", 1<<15),
		"lines": strings.Repeat("A:1\n", 101),
		"line":  "A:" + strings.Repeat("x", 1001),
		"folds": "A:1\n" + strings.Repeat(" "+strings.Repeat("x", 99)+"\n", 11),
	} {
		if _, err := contentline.Read([]byte(in), room); !errors.Is(err, contentline.ErrTooLarge) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestQuotedPrintableComesBackAtEveryLength(t *testing.T) {
	t.Parallel()
	for n := range 200 {
		value := strings.Repeat("x", n%5) + strings.Repeat("=D0=B6 ", n)
		p := contentline.NewProp("FN;CHARSET=UTF-8;ENCODING=QUOTED-PRINTABLE", value)
		for l := range strings.SplitSeq(p.Raw(), "\r\n") {
			if len(l) > 76 {
				t.Fatalf("a line of %d bytes", len(l))
			}
		}
		ps, err := contentline.Read([]byte(p.Raw()+"TEL:1\r\n"), contentline.Limits{Bytes: 1 << 16, Lines: 100, LineBytes: 1 << 12})
		if err != nil || len(ps) != 2 || ps[0].Value != value {
			t.Fatalf("%d: %v %q", n, err, p.Raw())
		}
	}
}

func TestALineOfNoCharactersIsStillFolded(t *testing.T) {
	t.Parallel()
	line := strings.Repeat("\x80", 200)
	if got := strings.ReplaceAll(contentline.Fold(line), "\r\n ", ""); got != line+"\r\n" {
		t.Errorf("%q", got)
	}
}
