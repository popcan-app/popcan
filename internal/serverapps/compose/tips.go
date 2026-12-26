package compose

// MaxTips is the longest text Tips answers, in characters.
const MaxTips = 2000

// Tips is what a catalogue file says to whoever installs it (x-casaos.tips.before_install): a stranger's plain text without
// hidden characters. It is in no plan.
func Tips(_ []byte) string { return "" }
