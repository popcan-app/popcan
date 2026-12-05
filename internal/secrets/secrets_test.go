package secrets

import "testing"

func TestKinds(t *testing.T) {
	if KindPassword == KindKey {
		t.Fatal("kinds collide")
	}
}
