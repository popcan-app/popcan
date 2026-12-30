package fritzboxtest

import (
	"testing"
	"time"
)

func TestThreeFailedConfirmationsLockForAnHour(t *testing.T) {
	b := New(t)
	for range 3 {
		b.Begin()
		_ = b.Wait(t.Context(), Runs)
	}
	if b.Failed() != 3 {
		t.Fatal(b.Failed())
	}
	if _, refused := b.begin("x"); refused != "867" {
		t.Fatal(refused)
	}
	_ = b.Wait(t.Context(), time.Hour)
	if _, refused := b.begin("x"); refused != "" {
		t.Fatal(refused)
	}
	if _, refused := b.begin("y"); refused != "868" {
		t.Fatal(refused)
	}
}
