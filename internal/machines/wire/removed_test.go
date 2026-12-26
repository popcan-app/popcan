package wire

import (
	"crypto/rand"
	"testing"
)

func TestOnlyTheMainMachineSaysThatAMachineWasRemoved(t *testing.T) {
	t.Parallel()
	main, helper, stranger := key(t, 1), key(t, 2), key(t, 3)
	ask, err := helper.AskRemoved(main.Public(), rand.Reader)
	if err != nil || ask.Check() != nil || !main.Asks(ask) {
		t.Fatalf("%+v %v", ask, err)
	}
	said := main.SayRemoved(ask, 7)
	if said.Check() != nil || !helper.WasRemoved(main.Public(), ask, said) {
		t.Fatalf("%+v", said)
	}
	later, err := helper.AskRemoved(main.Public(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	higher, echo := said, Removed{Term: 7, Proof: ask.Proof}
	higher.Term = 8
	for what, ok := range map[string]bool{
		"an answer to another question":   helper.WasRemoved(main.Public(), later, said),
		"another term":                    helper.WasRemoved(main.Public(), ask, higher),
		"the question sent back":          helper.WasRemoved(main.Public(), ask, echo),
		"an answer of a stranger":         helper.WasRemoved(main.Public(), ask, stranger.SayRemoved(ask, 7)),
		"an answer for another machine":   stranger.WasRemoved(main.Public(), ask, said),
		"nothing":                         helper.WasRemoved(main.Public(), ask, Removed{Term: 7}),
		"a question for another Popcan":   stranger.Asks(ask),
		"a question in the name of other": main.Asks(AskRemoved{Key: stranger.Public(), Nonce: ask.Nonce, Proof: ask.Proof}),
	} {
		if ok {
			t.Errorf("believed: %s", what)
		}
	}
}
