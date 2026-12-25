package publicpage

import (
	"slices"
	"testing"
)

func TestFieldsForSecretsAreFound(t *testing.T) {
	t.Parallel()
	for source, want := range map[string]bool{
		`<input type="password" />`:                     true,
		`<input type={"password"} />`:                   true,
		`<input {...{ type: 'password' }} />`:           true,
		`<input autoComplete="cc-number" />`:            true,
		`<input autoComplete="section-a new-password">`: true,
		`<input autoComplete="current-password" />`:     true,
		`<p>Your password stays with you</p>`:           false,
		`<input type="text" placeholder="password" />`:  false,
	} {
		if got := secretFields.MatchString(source); got != want {
			t.Errorf("%s: %v", source, got)
		}
	}
}

func TestWhatAPageAsksForIsToldApart(t *testing.T) {
	t.Parallel()
	for code, want := range map[string][]string{
		`<input type="password" autoComplete="current-password" />`: {SecretPassword},
		`x("input",{autoComplete:"cc-csc"})`:                        {SecretCard},
		`{type:"password"},{autoComplete:"CC-Number"}`:              {SecretPassword, SecretCard},
		`<input type="text" />`:                                     {},
	} {
		if got := SecretKinds(code); !slices.Equal(got, want) {
			t.Errorf("%s: %v", code, got)
		}
	}
}
