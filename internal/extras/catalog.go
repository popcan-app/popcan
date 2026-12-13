package extras

import "slices"

const (
	MicroG = "microg"
	Aurora = "aurora"
)

type Extra struct {
	Name           string
	Repo           string
	Packages       []string
	Signer         string
	IndexSigner    string
	System         bool
	Spoof          bool
	Battery        []string
	InstallUnknown []string
	Warning        int
}

var catalog = []Extra{
	{
		Name:        MicroG,
		Repo:        "https://microg.org/fdroid/repo",
		Packages:    []string{"com.google.android.gms", "com.android.vending"},
		Signer:      "9bd06727e62796c0130eb6dab39b73157451582cbd138e86c468acc395d14165",
		IndexSigner: "f0fd6c5b410f25cb25c3b53346c8972fae30f8ee7411df910480ad6b2d60db83",
		System:      true,
		Spoof:       true,
		Battery:     []string{"com.google.android.gms"},
		Warning:     1,
	},
	{
		Name:           Aurora,
		Repo:           "https://f-droid.org/repo",
		Packages:       []string{"com.aurora.store"},
		Signer:         "5c83c7672b929955dc0a1db89a5e6ae4389e2eae7ec939956041694e5815f532",
		InstallUnknown: []string{"com.aurora.store"},
		Warning:        1,
	},
}

func (x Extra) listedBy(signer string) bool {
	return signer == x.Signer || x.IndexSigner != "" && signer == x.IndexSigner
}

func Lookup(name string) (Extra, bool) {
	i := slices.IndexFunc(catalog, func(x Extra) bool { return x.Name == name })
	if i < 0 {
		return Extra{}, false
	}
	return catalog[i], true
}

func Catalog() []Extra { return slices.Clone(catalog) }

func Warnings() map[string]int {
	out := map[string]int{}
	for _, x := range catalog {
		out[x.Name] = x.Warning
	}
	return out
}
