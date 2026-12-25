package inbox

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/store"
)

func TestANoticeOfAPageSaysThatVisitorsWroteIt(t *testing.T) {
	t.Parallel()
	e := apitest.New(t)
	s := New(e.Store.Q, time.Now, store.NopLogger())
	Register(e.API, s)
	e.Start()
	e.Owner()
	for sender, marked := range map[string]bool{"page:poll": true, "skills:poll": false} {
		id, err := s.Post(t.Context(), Message{Kind: KindInfo, Source: "agent", Sender: "Poll", SenderKey: sender, Title: "A vote", Body: "From Sam"})
		if err != nil {
			t.Fatal(err)
		}
		if c, b := e.Do(http.MethodGet, "/api/v1/inbox/"+id, ""); c != http.StatusOK || strings.Contains(b, `"fromVisitors":true`) != marked {
			t.Errorf("%s: %d %s", sender, c, b)
		}
	}
	if c, b := e.Do(http.MethodGet, "/api/v1/inbox", ""); c != http.StatusOK || strings.Count(b, `"fromVisitors":true`) != 1 {
		t.Errorf("list: %d %s", c, b)
	}
}
