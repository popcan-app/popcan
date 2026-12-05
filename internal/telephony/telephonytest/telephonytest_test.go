package telephonytest

import (
	"testing"

	"github.com/popcan-app/popcan/internal/telephony"
)

func TestOne(t *testing.T) {
	m := one(t, []telephony.Event{{Message: &telephony.Message{Text: "x"}}})
	if m.Text != "x" {
		t.Fatal(m)
	}
}
