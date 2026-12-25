package ical

import (
	"errors"
	"strings"
	"testing"
)

func TestACalendarWithoutEventsIsStillAFile(t *testing.T) {
	t.Parallel()
	got := string(Encode(Calendar{Name: "Popcan"}, nil))
	want := "BEGIN:VTIMEZONE\r\nTZID:UTC\r\nBEGIN:STANDARD\r\nDTSTART:19700101T000000\r\nTZOFFSETFROM:+0000\r\nTZOFFSETTO:+0000\r\nEND:STANDARD\r\nEND:VTIMEZONE\r\nEND:VCALENDAR\r\n"
	if !strings.HasSuffix(got, want) || strings.Contains(got, "VEVENT") {
		t.Fatalf("%q", got)
	}
	if _, err := Parse([]byte(got), nil); !errors.Is(err, ErrEmpty) {
		t.Fatal(err)
	}
}
