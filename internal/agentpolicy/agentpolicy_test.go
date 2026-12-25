package agentpolicy

import (
	"errors"
	"maps"
	"testing"
)

func answers(over map[string]string) Policy {
	m := map[string]string{
		KeyWork: "true", KeyRead: ReadCodes, KeyPhone: Yes, KeySignIn: Ask, KeySend: Ask, KeySpend: Ask, KeyDelete: Ask,
		KeyPayLimit: "20", KeyPayDayLimit: "50", KeyPayCurrency: "EUR",
	}
	maps.Copy(m, over)
	return From(func(k string) string { return m[k] })
}

func TestWhatEachAnswerMeans(t *testing.T) {
	for _, tc := range []struct {
		key, value string
		act        Act
		want       Level
	}{
		{KeyRead, ReadNothing, ReadSome, Refuse},
		{KeyRead, ReadCodes, ReadSome, Go},
		{KeyRead, ReadCodes, ReadPeople, Refuse},
		{KeyRead, ReadAll, ReadPeople, Go},
		{KeyPhone, PhoneLook, Drive, Refuse},
		{KeyPhone, Yes, Drive, Go},
		{KeySignIn, Never, SignIn, Refuse},
		{KeySignIn, Ask, SignIn, AskOwner},
		{KeySignIn, SignInSaved, SignIn, Go},
		{KeySend, Never, Send, Refuse},
		{KeySend, Ask, Send, AskOwner},
		{KeySend, Limit, Send, Go},
		{KeySpend, Never, Pay, Refuse},
		{KeySpend, Ask, Pay, AskOwner},
		{KeySpend, Limit, Pay, Go},
		{KeyDelete, Never, Delete, Refuse},
		{KeyDelete, Ask, Delete, AskOwner},
		{KeyDelete, Yes, Delete, Go},
	} {
		if got := answers(map[string]string{tc.key: tc.value}).Decide(tc.act); got != tc.want {
			t.Errorf("%s %s: %s is %d, want %d", tc.key, tc.value, tc.act, got, tc.want)
		}
		for _, broken := range []string{"", "true", "auto", "LIMIT"} {
			if got := answers(map[string]string{tc.key: broken}).Decide(tc.act); got != Refuse {
				t.Errorf("%s %q: %s is %d", tc.key, broken, tc.act, got)
			}
		}
	}
}

func alone() map[string]string {
	return map[string]string{KeyRead: ReadAll, KeySignIn: SignInSaved, KeySend: Limit, KeySpend: Limit, KeyDelete: Yes}
}

func TestCallsAndPublishingAlwaysAsk(t *testing.T) {
	for _, over := range []map[string]string{nil, alone()} {
		for _, act := range []Act{Call, Publish} {
			if got := answers(over).Decide(act); got != AskOwner {
				t.Errorf("%s: %d", act, got)
			}
		}
	}
	if got := answers(alone()).Decide(Step); got != Go {
		t.Error(got)
	}
	if got := answers(nil).Decide(Step); got != AskOwner {
		t.Error(got)
	}
}

func TestTheSwitchStopsEverything(t *testing.T) {
	for _, off := range []string{"false", "", "yes"} {
		over := alone()
		over[KeyWork] = off
		for _, act := range append([]Act{"made up"}, Acts...) {
			if p := answers(over); p.Decide(act) != Refuse || !errors.Is(p.May(act), ErrPaused) {
				t.Errorf("%q: %s goes on", off, act)
			}
		}
	}
}

func TestWhatIsNotListedIsRefused(t *testing.T) {
	p := answers(alone())
	if p.Decide("made up") != Refuse || p.MayScope("made.up") == nil {
		t.Fatal("an unknown act goes ahead")
	}
	for scope := range scopes {
		if err := p.MayScope(scope); err != nil {
			t.Errorf("%q: %v", scope, err)
		}
	}
}

func TestNoLimitMeansNoPaymentAlone(t *testing.T) {
	for _, v := range []string{"", "0", "-1", "many"} {
		for _, key := range []string{KeyPayLimit, KeyPayDayLimit} {
			over := alone()
			over[key] = v
			if got := answers(over).Decide(Pay); got != AskOwner {
				t.Errorf("%s %q: %d", key, v, got)
			}
		}
	}
}

func TestStrictest(t *testing.T) {
	for _, tc := range [][3]Level{{Go, Go, Go}, {Go, AskOwner, AskOwner}, {AskOwner, Refuse, Refuse}, {Go, Refuse, Refuse}} {
		if Strictest(tc[0], tc[1]) != tc[2] || Strictest(tc[1], tc[0]) != tc[2] {
			t.Error(tc)
		}
	}
}
