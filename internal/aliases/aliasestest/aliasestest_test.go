package aliasestest

import (
	"net/http"
	"testing"
)

func TestARequestWithoutTheKeyIsRefused(t *testing.T) {
	t.Parallel()
	c := New(t)
	for url, header := range map[string]string{"https://app.simplelogin.io/api/v2/setting/domains": "Authentication", "https://app.addy.io/api/v1/domain-options": "Authorization"} {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set(header, "another")
		res, err := c.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode != http.StatusUnauthorized {
			t.Fatal(url, res.StatusCode)
		}
	}
	if len(c.Calls()) != 2 || len(c.Calls()) != 0 {
		t.Fatal("calls")
	}
}
