//go:build network

package app

import (
	"net/http"
	"testing"

	"github.com/popcan-app/popcan/internal/blocklist"
)

func TestTheRealBlockLists(t *testing.T) {
	f := &blocklist.Fetcher{Client: &http.Client{Timeout: blocklistFetch, Transport: &http.Transport{}}, Sources: blocklistSources}
	f.FetchAll(t.Context(), func(id string, l blocklist.List, err error) {
		if err != nil || len(l.Domains) < 100 {
			t.Errorf("%s: %d domains, %v", id, len(l.Domains), err)
		}
	})
}
