package app

import (
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/traffic"
)

func TestFlowRecordSketchesDecryptedBodies(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		f        traffic.Flow
		endpoint string
		resp     []string
		absent   []string
	}{
		{
			name: "decrypted json",
			f: traffic.Flow{
				ID: 7, Method: "GET", Host: "api.example.com", URL: "/v2/promos/12345?page=2", Status: 200, Decrypted: true,
				RespHead: map[string]string{"content-type": "application/json"},
				RespBody: []byte(`{"items":[{"title":"Half off","token":"s3cr3t-value-1234567890"}]}`),
			},
			endpoint: "GET api.example.com/v2/promos/{id}?page",
			resp:     []string{"items", "Half off", "‹redacted›"},
			absent:   []string{"s3cr3t"},
		},
		{
			name:   "not decrypted",
			f:      traffic.Flow{ID: 8, Method: "CONNECT", Host: "pinned.example.com", RespBody: []byte(`{"a":1}`)},
			absent: []string{"endpoint", "resp", "req"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := flowRecord(tc.f)
			if tc.endpoint != "" && r["endpoint"] != tc.endpoint {
				t.Fatalf("endpoint %v", r["endpoint"])
			}
			resp, _ := r["resp"].(string)
			for _, w := range tc.resp {
				if !strings.Contains(resp, w) {
					t.Errorf("resp %q lacks %q", resp, w)
				}
			}
			for _, w := range tc.absent {
				if _, ok := r[w]; ok || strings.Contains(resp, w) {
					t.Errorf("%q leaked into %v", w, r)
				}
			}
		})
	}
}
