package applive_test

import (
	"slices"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/applive"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
)

func TestKnownRemembersDatabasesReadLongAgo(t *testing.T) {
	t.Parallel()
	srv := deviceapitest.New(deviceapitest.Default())
	srv.PutAppData(pkg, "data/databases/main.db", shopDB(t))
	c, err := deviceapi.New(t.Context(), srv.Pipe(), deviceapi.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	now := time.Unix(1765263600, 0)
	s := applive.New(querier{c}, applive.Options{Now: func() time.Time { return now }})
	if got := s.Known(pkg); len(got) != 0 {
		t.Fatal(got)
	}
	if _, err := s.Query(t.Context(), pkg, 0, "main.db", "select title from promos", nil, 0, true); err != nil {
		t.Fatal(err)
	}
	now = now.AddDate(0, 0, 3)
	if got := s.Known(pkg); !slices.Equal(got, []string{"main.db"}) {
		t.Fatal(got)
	}
	if got := s.Known("com.other.example"); len(got) != 0 {
		t.Fatal(got)
	}
}
