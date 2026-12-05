package shell

import (
	"context"
	"testing"
)

func TestStatus(t *testing.T) {
	r := New(t.TempDir(), "dev", func(context.Context) string { return "lab" })
	r.Add(SourceFunc(func(_ context.Context, s *Status) {
		s.Devices, s.Running = 3, 2
		s.Counts["inbox"] = 4
		s.Activity.Live = append(s.Activity.Live, Run{ID: "b"}, Run{ID: "a"})
	}))
	st := r.Status(context.Background(), "x.example")
	if st.ServerName != "lab" || st.Devices != 3 || st.Counts["inbox"] != 4 || st.FreeBytes <= 0 {
		t.Fatalf("%+v", st)
	}
	if st.Activity.Live[0].ID != "a" {
		t.Fatal("live runs not ordered")
	}
}
