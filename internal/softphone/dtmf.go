package softphone

const dtmfDigits = "0123456789*#ABCD"

func parseDTMF(payload []byte) (rune, bool) {
	if len(payload) < 4 || int(payload[0]) >= len(dtmfDigits) {
		return 0, false
	}
	return rune(dtmfDigits[payload[0]]), true
}

type dtmfDedupe struct {
	seen      bool
	timestamp uint32
	digit     rune
}

func (d *dtmfDedupe) fresh(timestamp uint32, digit rune) bool {
	if d.seen && d.timestamp == timestamp && d.digit == digit {
		return false
	}
	d.seen, d.timestamp, d.digit = true, timestamp, digit
	return true
}
