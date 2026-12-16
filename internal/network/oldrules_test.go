package network

import (
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/routing"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
)

func TestRulesThatNamedADeviceStayUsable(t *testing.T) {
	ctx := t.Context()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	s, err := New(ctx, st.Q, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	const dev = `{"kind":"device","value":"dold"}`
	const app = `{"kind":"app","value":"com.example.shop"}`
	old := `{"default":"direct","rules":[
	  {"id":"plain","enabled":true,"conditions":[` + app + `],"exit":"direct"},
	  {"id":"shop","enabled":true,"conditions":[` + dev + `,` + app + `],"exit":"block"},
	  {"id":"leak","enabled":true,"conditions":[` + app + `,` + dev + `],"exit":"direct"},
	  {"id":"all-direct","enabled":true,"conditions":[` + dev + `],"exit":"direct"},
	  {"id":"all-off","enabled":false,"conditions":[` + dev + `],"exit":"block"},
	  {"id":"all","enabled":true,"conditions":[` + dev + `],"exit":"block"}]}`
	if err := st.Q.PutNetworkConfig(ctx, db.PutNetworkConfigParams{Key: "rules", Value: old, UpdatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	v, err := s.Rules(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := routing.Check(v.Rules, nil); err != nil {
		t.Fatalf("no plan compiles from %+v", v.Rules)
	}
	enabled := map[string]bool{}
	for _, r := range v.Rules.Rules {
		enabled[r.ID] = r.Enabled
	}
	if len(enabled) != 3 || !enabled["plain"] || !enabled["shop"] || enabled["leak"] {
		t.Fatalf("%+v", v.Rules)
	}
	if v.Default != routing.ExitBlock {
		t.Fatalf("the rule for the whole device is gone: default %s", v.Default)
	}
	if _, err := s.SetRules(ctx, v.Rules, v.Version); err != nil {
		t.Fatalf("the owner cannot save the rules: %v", err)
	}
}
