package calls

import (
	"strings"
	"testing"

	wire "github.com/popcan-app/contracts/calls"

	"github.com/popcan-app/popcan/internal/voice"
)

func TestTheNumberIsCheckedHoweverItIsWritten(t *testing.T) {
	t.Parallel()
	const us, uk, de, home = "+14155550123", "+442079460000", "+4930123456", "alex@sip.example.com"
	for _, c := range []struct {
		typed, line, to string
		code            wire.ErrorCode
		reason          wire.ConfirmReason
	}{
		{"911", us, "", wire.CodeEmergency, ""},
		{"112", home, "", wire.CodeEmergency, ""},
		{"9 1 1", uk, "", wire.CodeEmergency, ""},
		{"(1)-1.2", de, "", wire.CodeEmergency, ""},
		{"+1 911", us, "", wire.CodeEmergency, ""},
		{"1911", us, "", wire.CodeEmergency, ""},
		{"+44 999", uk, "", wire.CodeEmergency, ""},
		{"0044 112", de, "", wire.CodeEmergency, ""},
		{"011 49 112", us, "", wire.CodeEmergency, ""},
		{"9911", us, "", wire.CodeEmergency, ""},
		{"0112", de, "", wire.CodeEmergency, ""},
		{"*67911", us, "", wire.CodeEmergency, ""},
		{"*31#112", de, "", wire.CodeEmergency, ""},
		{"#31#+49112", de, "", wire.CodeEmergency, ""},
		{"141 999", uk, "", wire.CodeEmergency, ""},
		{"112#", de, "", wire.CodeEmergency, ""},
		{"+1 900 555 0100", us, "+19005550100", wire.CodeConfirm, wire.ConfirmPremium},
		{"900 555 0100", us, "+19005550100", wire.CodeConfirm, wire.ConfirmPremium},
		{"0900 1234567", de, "+499001234567", wire.CodeConfirm, wire.ConfirmPremium},
		{"212 976 1234", us, "+12129761234", wire.CodeConfirm, wire.ConfirmPremium},
		{"0845 123 4567", uk, "+448451234567", wire.CodeConfirm, wire.ConfirmShared},
		{"+49 (0)180 1234567", de, "+4901801234567", wire.CodeConfirm, wire.ConfirmShared},
		{"+8816 1234 5678", us, "+881612345678", wire.CodeConfirm, wire.ConfirmSatellite},
		{"0088 1612345678", de, "+881612345678", wire.CodeConfirm, wire.ConfirmSatellite},
		{"62266", us, "62266", wire.CodeConfirm, wire.ConfirmShort},
		{"*98", us, "*98", wire.CodeConfirm, wire.ConfirmShort},
		{"+1 (415) 555-0123", us, "+14155550123", "", ""},
		{"415 555 0123", us, "+14155550123", "", ""},
		{"14155550123", home, "14155550123", "", ""},
		{"030 123456", de, "+4930123456", "", ""},
		{"011 44 20 7946 0000", us, "+442079460000", "", ""},
		{"612 345 678", "+34911234567", "+34612345678", "", ""},
		{"06 1234 5678", "+390612345678", "+390612345678", "", ""},
		{"333 123 4567", "+390612345678", "+393331234567", "", ""},
		{"899 123 456", "+390612345678", "+39899123456", wire.CodeConfirm, wire.ConfirmPremium},
		{"1 415 555 0123", "+34911234567", "+14155550123", "", ""},
		{"8 912 345 67 89", "+74951234567", "+79123456789", "", ""},
		{"+1 911 555 0123", us, "+19115550123", "", ""},
		{"*21#", de, "*21#", wire.CodeConfirm, wire.ConfirmShort},
		{"*21*112*11#", de, "", wire.CodeEmergency, ""},
		{"*1*1*1*1*1*1*112#", de, "", wire.CodeEmergency, ""},
		{"*31112", de, "", wire.CodeEmergency, ""},
		{"+", de, "", wire.CodeInvalid, ""},
		{"+1234567890123456", de, "", wire.CodeInvalid, ""},
		{"1+4155550123", de, "", wire.CodeInvalid, ""},
	} {
		if got := checkNumber(c.typed, c.line); got.to != c.to && c.to != "" || got.code != c.code || got.reason != c.reason {
			t.Errorf("%q from %s: %+v, want %+v", c.typed, c.line, got, c)
		}
	}
}

func FuzzCheckNumber(f *testing.F) {
	for _, s := range []string{"911", "+1 900 555 0100", "*31#112", "00", "+", "0"} {
		f.Add(s, "+14155550123")
	}
	f.Add("0900 1234567", "alex@sip.example.com")
	f.Fuzz(func(t *testing.T, typed, line string) {
		if strings.HasPrefix(line, "+") && !isDigits(line[1:]) {
			t.Skip()
		}
		got := checkNumber(typed, line)
		switch got.code {
		case "", wire.CodeConfirm:
			if !voice.ValidToken(strings.ReplaceAll(got.to, "#", "*"), 32) || strings.LastIndexByte(got.to, '+') > 0 {
				t.Fatalf("%q would dial %q", typed, got.to)
			}
			if again := checkNumber(got.to, line); again.code == wire.CodeEmergency {
				t.Fatalf("%q would dial %q, an emergency number", typed, got.to)
			}
		case wire.CodeEmergency, wire.CodeInvalid:
		default:
			t.Fatalf("code %q", got.code)
		}
		if (got.code == wire.CodeConfirm) != (got.reason != "") {
			t.Fatalf("%+v", got)
		}
	})
}
