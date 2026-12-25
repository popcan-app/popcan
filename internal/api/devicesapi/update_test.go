package devicesapi

import (
	"net/http"
	"testing"
)

func TestAppsInstallOnlyThroughTheirJobs(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.running()
	for _, id := range []string{"popcan-apk-file_a", "a"} {
		if code, body := e.Do(http.MethodPut, "/api/v1/device/packages/uploads/"+id+"?name=a.apk", "abc"); code != http.StatusNotFound && code != http.StatusMethodNotAllowed {
			t.Fatal(code, body)
		}
		if code, body := e.Do(http.MethodPost, "/api/v1/device/packages", `{"uploads":["`+id+`"]}`); code != http.StatusNotFound && code != http.StatusMethodNotAllowed {
			t.Fatal(code, body)
		}
	}
}
