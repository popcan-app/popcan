package packfile

import "testing"

func TestThePartOfAHeaderSaysWhatThePackIsFor(t *testing.T) {
	t.Parallel()
	for want, h := range map[Kind]Header{Phone: {App: &PhoneApp{}}, Server: {Server: &ServerApp{}}, Other: {}} {
		if got := h.Kind(); got != want {
			t.Errorf("%s, want %s", got, want)
		}
	}
}
