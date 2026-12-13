package fleet

import "testing"

func TestStatusFeaturesNeverNil(t *testing.T) {
	_, features := (&conn{}).status()
	if features == nil {
		t.Fatal("features is nil; the panel expects a list")
	}
}
