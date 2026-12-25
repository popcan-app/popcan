package toolbox

import (
	"encoding/json"
	"slices"
	"testing"
)

func TestWithTrafficRecord(t *testing.T) {
	t.Parallel()
	body := func(s string) *string { return &s }
	const url = "https://api.shop.example/v2/offers"
	legacy := `[{"method":"POST","url":"` + url + `","status":200,"body":{"old":true}},{"method":"GET","url":"` + url + `","status":200,"body":{}}]`
	for _, tc := range []struct {
		name    string
		current string
		add     []trafficRecord
		want    []string
	}{
		{"a legacy entry is replaced", legacy, []trafficRecord{{Method: "POST", URL: url, ReqBody: body("sale=true"), Status: 200, Body: json.RawMessage(`{"new":1}`)}}, []string{"sale=true", "GET:"}},
		{"both bodies in one call", legacy, []trafficRecord{
			{Method: "POST", URL: url, ReqBody: body(""), Status: 200, Body: json.RawMessage(`{"all":1}`)},
			{Method: "POST", URL: url, ReqBody: body("sale=true"), Status: 200, Body: json.RawMessage(`{"sale":1}`)},
		}, []string{"", "GET:", "sale=true"}},
		{"an empty body is not a legacy entry", `[{"method":"POST","url":"` + url + `","reqBody":"","status":200,"body":{}}]`, []trafficRecord{
			{Method: "POST", URL: url, ReqBody: body("sale=true"), Status: 200, Body: json.RawMessage(`{}`)},
		}, []string{"", "sale=true"}},
		{"the same body is replaced", `[{"method":"POST","url":"` + url + `","reqBody":"sale=true","status":500,"body":{}}]`, []trafficRecord{
			{Method: "POST", URL: url, ReqBody: body("sale=true"), Status: 200, Body: json.RawMessage(`{}`)},
		}, []string{"sale=true"}},
	} {
		out, err := withTrafficRecord(tc.current, tc.add)
		if err != nil {
			t.Fatal(err)
		}
		var recs []trafficRecord
		if err := json.Unmarshal([]byte(out), &recs); err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, r := range recs {
			if r.ReqBody != nil {
				got = append(got, *r.ReqBody)
			} else {
				got = append(got, r.Method+":")
			}
			if r.Status == 500 || string(r.Body) == `{"old":true}` {
				t.Errorf("%s: a stale entry stayed: %s", tc.name, out)
			}
		}
		if !slices.Equal(got, tc.want) {
			t.Fatalf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}
