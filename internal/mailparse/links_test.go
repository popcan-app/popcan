package mailparse

import "testing"

func TestALinkKeepsWhatIsAfterTheHash(t *testing.T) {
	t.Parallel()
	const u = "https://app.example.com/#/verify?token=ab%2Fcd"
	l := HTMLLinks(`<a href="` + u + `">Verify</a><a href="https://app.example.com/#/other">Other</a>`)
	if len(l) != 2 || l[0].URL != u {
		t.Fatalf("%+v", l)
	}
	if got := ImageURL("https://cdn.example.com/a.png#x"); got != "https://cdn.example.com/a.png" {
		t.Fatal(got)
	}
}
