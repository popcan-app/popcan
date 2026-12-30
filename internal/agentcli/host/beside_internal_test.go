package host

import (
	"strings"
	"testing"
)

func TestAListOfFilesFitsBesideAnAnswer(t *testing.T) {
	long := make([]string, 200)
	for i := range long {
		long[i] = "skills/com-example/" + strings.Repeat("a", 60)
	}
	if s := few(long); len(s) > Beside-250 || !strings.Contains(s, "and 1") {
		t.Fatalf("%d bytes: %s", len(s), s)
	}
	if s := few([]string{"a.ts", "b.ts"}); s != "a.ts\nb.ts" {
		t.Fatal(s)
	}
}
