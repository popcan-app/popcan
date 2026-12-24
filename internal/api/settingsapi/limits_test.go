package settingsapi_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/api/settingsapi"
	"github.com/popcan-app/popcan/internal/settings"
)

func TestALimitThatIsMissingIsRefused(t *testing.T) {
	t.Parallel()
	e := apitest.New(t)
	st := settings.New(e.Store.Q, time.Now, settings.Builtin)
	settingsapi.Register(e.API, st, func(context.Context) error { return nil })
	e.Start()
	e.Owner()
	for _, key := range []string{"numbers.stopAtCents", "numbers.stopAtMessages"} {
		if c, _ := e.Do(http.MethodPut, "/api/v1/settings/"+key, `{"value":"500"}`); c != 204 {
			t.Fatalf("%s: set: %d", key, c)
		}
		for _, body := range []string{``, `null`, `{}`, `{"value":null}`, `{"value":""}`, `{"value":" "}`, `{"value":0}`, `{"value":"undefined"}`, `{"value":"NaN"}`, `{"value":"-1"}`} {
			if c, _ := e.Do(http.MethodPut, "/api/v1/settings/"+key, body); c < 400 || c >= 500 {
				t.Errorf("%s: %s answered %d", key, body, c)
			}
		}
		if got := st.Get(context.Background(), key); got != "500" {
			t.Errorf("%s: the limit became %q", key, got)
		}
	}
}
