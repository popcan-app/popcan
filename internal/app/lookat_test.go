package app

import (
	"net/http"
	"testing"
)

// lookAt opens the preview of a page, which publishing asks for.
func lookAt(t *testing.T, a *App, page string) {
	t.Helper()
	at, err := a.published.Preview(t.Context(), page)
	if err != nil {
		t.Fatal(err)
	}
	if code := (&door{t: t, a: a, h: a.PagesHandler()}).ask(http.MethodGet, at, "", nil).StatusCode; code != http.StatusOK {
		t.Fatal(code)
	}
}
