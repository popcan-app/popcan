package folders

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestANameAnAppSees(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"Bill.pdf": "Bill.pdf", "../../etc/passwd": "etcpasswd", ".hidden.pdf": "hidden.pdf", "a\x00\nb.pdf": "ab.pdf", "": "file", "...": "file", " x .pdf": "x .pdf",
		"\u202efdp.exe": "fdp.exe", "Счёт 7.pdf": "Счёт 7.pdf",
	} {
		if got := HandName(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	long := HandName(strings.Repeat("ю", 400) + ".pdf")
	if len(long) > maxHandName || !utf8.ValidString(long) || !strings.HasSuffix(long, "ю.pdf") {
		t.Errorf("%d bytes: %q", len(long), long)
	}
	if cut := HandName(strings.Repeat("a", maxHandName-1) + " " + strings.Repeat("b", 400)); HandName(cut) != cut {
		t.Errorf("not one form: %q", cut)
	}
	if HandName(long) != long || handTry("a.pdf", 2) != "a (2).pdf" {
		t.Error("not one form", handTry("a.pdf", 2))
	}
}
