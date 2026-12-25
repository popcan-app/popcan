package shell

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestStatus(t *testing.T) {
	r := New(t.TempDir(), "dev", func(context.Context) string { return "lab" })
	r.Add(SourceFunc(func(_ context.Context, s *Status) {
		s.Running = true
		s.Counts["inbox"] = 4
		s.Activity.Live = append(s.Activity.Live, Run{ID: "b", Profile: 10}, Run{ID: "a"})
	}))
	st := r.Status(context.Background(), "x.example")
	if st.ServerName != "lab" || !st.Running || st.Counts["inbox"] != 4 || st.FreeBytes <= 0 || st.DiskBytes < st.FreeBytes || st.Phone != "off" || st.Tasks == nil {
		t.Fatalf("%+v", st)
	}
	if st.Activity.Live[0].ID != "a" {
		t.Fatal("live runs not ordered")
	}
	b, _ := json.Marshal(st)
	if strings.Contains(string(b), `"devices"`) || !strings.Contains(string(b), `"profile":10`) {
		t.Fatalf("json: %s", b)
	}
}
