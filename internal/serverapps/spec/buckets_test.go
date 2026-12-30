package spec

import (
	"strings"
	"testing"
)

func TestTheNameOfABucketInTheBackups(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("a", 62)
	seen := map[string]bool{}
	for _, b := range []string{"notes-files", long + "b", long + "c"} {
		n := BucketOf(b)
		if !IsBucket(n) || !ValidCopied(n) || ValidApp(n) || len("app-"+n) > 50 || seen[n] {
			t.Errorf("%s: %s", b, n)
		}
		seen[n] = true
	}
	for _, n := range []string{"notes", "bucket-notes", SharedOf("")} {
		if IsBucket(n) {
			t.Errorf("%s is taken for a bucket", n)
		}
	}
}
