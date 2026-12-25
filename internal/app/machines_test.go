package app

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/store"
)

func TestEveryOperationOfMachinesIsOff(t *testing.T) {
	t.Parallel()
	a, err := Build(t.Context(), config.Config{DataDir: t.TempDir(), Listen: ":0"}, ":memory:", store.NopLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	owner := apitest.SetUp(t, a.Store)
	var seen []string
	for path, item := range a.API.API.OpenAPI().Paths {
		for method, op := range map[string]*huma.Operation{
			http.MethodGet: item.Get, http.MethodPost: item.Post, http.MethodPut: item.Put, http.MethodPatch: item.Patch, http.MethodDelete: item.Delete,
		} {
			if op == nil || !slices.Contains(op.Tags, "Servers") {
				continue
			}
			seen = append(seen, op.OperationID)
			r := httptest.NewRequest(method, "http://localhost"+pathParam.ReplaceAllString(path, "1"), strings.NewReader("{}"))
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set(api.CSRFHeader, "1")
			r.AddCookie(&http.Cookie{Name: api.SessionCookie, Value: owner})
			w := httptest.NewRecorder()
			a.Handler().ServeHTTP(w, r)
			if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), `"code":"off"`) {
				t.Errorf("%s: %d %s", op.OperationID, w.Code, w.Body)
			}
		}
	}
	slices.Sort(seen)
	want := []string{
		"machines-check", "machines-code-create", "machines-code-drop", "machines-code-get", "machines-exit-put", "machines-get", "machines-hello", "machines-list",
		"machines-remove", "machines-rename", "machines-update", "machines-uses", "phone-logins", "phone-logins-put", "phone-place", "phone-place-put",
	}
	if !slices.Equal(seen, want) {
		t.Errorf("the operations are %s", strings.Join(seen, ", "))
	}
}
