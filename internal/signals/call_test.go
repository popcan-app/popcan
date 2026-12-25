package signals

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestACallCodeReachesOnlyTheWorkThatWaits(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	acc := Access{SMS: true}
	e.works.set(holding("w_1", nil), holding("w_2", []string{"line:tl_1"}, "com.example.shop"))
	if err := e.svc.Expect("w_2", acc, Query{Channel: ChannelCall}, time.Minute); err != nil {
		t.Fatal(err)
	}
	e.svc.FromCall(ctx, Call{Work: "w_1", Ref: "tc_1", Line: "tl_1", App: "com.example.shop", Code: "15550199"})
	if _, err := e.svc.Wait(ctx, "w_2", acc, Query{}, 0); !errors.Is(err, ErrTimeout) {
		t.Fatalf("another work got it: %v", err)
	}
	if l, err := e.svc.List(ctx, "w_2", acc); err != nil || len(l) != 0 {
		t.Fatalf("%+v %v", l, err)
	}
	l, err := e.svc.List(ctx, "w_1", acc)
	if err != nil || len(l) != 1 || l[0].Code != "" || l[0].CodeLength != 8 {
		t.Fatalf("%+v %v", l, err)
	}
	if s := l[0].From + l[0].To + l[0].Excerpt; strings.Contains(s, "0199") {
		t.Fatalf("the number shows before the claim: %s", s)
	}
	s, err := e.svc.Wait(ctx, "w_1", acc, Query{Channel: ChannelCall, App: "com.example.shop"}, 0)
	if err != nil || s.Code != "15550199" || s.Channel != ChannelCall {
		t.Fatalf("%+v %v", s, err)
	}
	if _, err := e.svc.Wait(ctx, "w_1", acc, Query{}, 0); !errors.Is(err, ErrTimeout) {
		t.Fatalf("claimed twice: %v", err)
	}
	if strings.Contains(strings.Join(e.traces, " "), "0199") {
		t.Fatal("the number is in the trace")
	}
}

func TestACallCodeForAnEndedWorkIsDropped(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.works.set(holding("w_2", []string{"line:tl_1"}))
	e.svc.FromCall(ctx, Call{Work: "w_1", Ref: "tc_1", Line: "tl_1", Code: "482913"})
	e.svc.FromCall(ctx, Call{Work: "", Ref: "tc_2", Line: "tl_1", Code: "482913"})
	if n, err := e.svc.q.SignalCount(ctx); err != nil || n != 0 {
		t.Fatalf("%d %v", n, err)
	}
}
