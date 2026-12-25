package audit_test

import (
	"net/http"
	"testing"
)

func TestOnlyTheNameOfACopyKeepsItsAt(t *testing.T) {
	t.Parallel()
	_, l, _, _ := env(t)
	for target, want := range map[string]string{
		"com.example.shop@10": "com.example.shop@10", "com.example.shop": "com.example.shop",
		"anna@example.com": "", "anna.b@example.com": "", "com.example.shop@10@11": "", "com.example.shop@x": "",
	} {
		if err := l.Record(t.Context(), "owner", "things-delete", target, http.StatusNoContent); err != nil {
			t.Fatal(err)
		}
		got, err := l.List(t.Context(), 0, 1)
		if err != nil || len(got) != 1 || got[0].Target != want {
			t.Errorf("%s: %+v %v", target, got, err)
		}
	}
}
