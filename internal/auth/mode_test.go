package auth

import (
	"errors"
	"testing"
)

func TestTokenModes(t *testing.T) {
	ctx := t.Context()
	s, _ := ownerSvc(t)
	id, tok, _, err := s.CreateOwnerToken(ctx, "phone", []string{"*"}, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.Authenticate(ctx, tok)
	if err != nil || !p.Lite() || p.ChatRights != ChatToken || p.Name != "phone" {
		t.Fatalf("%+v %v", p, err)
	}
	for scope, can := range map[string]bool{"wallet.read": true, "mcp.use": true, "agent.chat": true, "devices.control": false, "skills.write": false, "traffic.read": false, "data.read": false, "settings.write": false, "codes.read": false, "made.up": false} {
		if p.Can(scope) != can || !p.Holds(scope) {
			t.Errorf("%s: can %t, holds %t", scope, p.Can(scope), p.Holds(scope))
		}
	}
	if narrow := (Principal{Kind: "token", Mode: ModeLite, Scopes: []string{"wallet.read"}}); narrow.Can("wallet.write") || narrow.Holds("wallet.write") {
		t.Error("the mode gave a scope the token does not have")
	}
	if err := s.SetMode(ctx, id, ModeDev); err != nil {
		t.Fatal(err)
	}
	if err := s.SetChatRights(ctx, id, ChatAgent); err != nil {
		t.Fatal(err)
	}
	if p, _ := s.Authenticate(ctx, tok); p.Lite() || !p.Can("devices.control") || p.ChatRights != ChatAgent {
		t.Fatalf("%+v", p)
	}
	if s.SetMode(ctx, id, "root") == nil || s.SetChatRights(ctx, id, "root") == nil {
		t.Error("an unknown mode was stored")
	}
	if err := s.SetMode(ctx, "tok_none", ModeDev); !errors.Is(err, ErrBadToken) {
		t.Error(err)
	}
	if _, _, _, err := s.CreateOwnerToken(ctx, "x", nil, 0, "root"); err == nil {
		t.Error("a token with an unknown mode was made")
	}
	if _, old, _ := s.CreateAPIToken(ctx, "old", []string{"*"}); old != "" {
		if p, _ := s.Authenticate(ctx, old); p.Lite() {
			t.Error("a token made by the server itself is lite")
		}
	}
	if (Principal{Kind: "owner", Mode: ModeLite}).Lite() {
		t.Error("the owner is lite")
	}
}
