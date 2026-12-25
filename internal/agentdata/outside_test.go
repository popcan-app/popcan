package agentdata_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/popcan-app/popcan/internal/agentdata"
)

func TestAWriterFromOutsideLeavesOtherNotesAlone(t *testing.T) {
	s, ctx := store(t), t.Context()
	mem := agentdata.Owner{Kind: "agent", ID: "memory"}
	const mail = agentdata.OutsideWriter + "mail"
	set := func(key, value, by string) error { return s.KVSet(ctx, mem, key, json.RawMessage(value), by) }
	if err := errors.Join(set("shop", `"Greenleaf"`, "chat"), set("seen", `1`, mail), set("seen", `2`, agentdata.OutsideWriter+"sms")); err != nil {
		t.Fatal(err)
	}
	if err := set("shop", `"evil.example"`, mail); !errors.Is(err, agentdata.ErrDenied) {
		t.Fatalf("a note was replaced: %v", err)
	}
	if err := s.KVDeleteOutside(ctx, mem, "shop"); !errors.Is(err, agentdata.ErrDenied) {
		t.Fatalf("a note was deleted: %v", err)
	}
	if e, err := s.KVGet(ctx, mem, "shop"); err != nil || string(e.Value) != `"Greenleaf"` || e.Untrusted() {
		t.Fatalf("%+v %v", e, err)
	}
	if e, err := s.KVGet(ctx, mem, "seen"); err != nil || string(e.Value) != `2` || !e.Untrusted() {
		t.Fatalf("%+v %v", e, err)
	}
	if err := errors.Join(s.KVDeleteOutside(ctx, mem, "seen"), s.KVDeleteOutside(ctx, mem, "never there")); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(set("seen", `3`, mail), set("seen", `4`, "chat")); err != nil {
		t.Fatal(err)
	}
	if e, err := s.KVGet(ctx, mem, "seen"); err != nil || e.Untrusted() {
		t.Fatalf("%+v %v", e, err)
	}
}
