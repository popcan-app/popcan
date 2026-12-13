package extras

import (
	"maps"
	"slices"
)

const (
	MicroG = "microg"
	Aurora = "aurora"
)

type Access struct {
	Battery        string
	InstallUnknown bool
	AllFiles       bool
	Links          bool
}

type Extra struct {
	Name        string
	Repo        string
	Packages    []string
	Signer      string
	IndexSigner string
	Spoofed     string
	System      bool
	Spoof       bool
	Access      map[string]Access
	Warning     int
}

var catalog = []Extra{
	{
		Name:        MicroG,
		Repo:        "https://microg.org/fdroid/repo",
		Packages:    []string{"com.google.android.gms", "com.android.vending"},
		Signer:      "9bd06727e62796c0130eb6dab39b73157451582cbd138e86c468acc395d14165",
		IndexSigner: "f0fd6c5b410f25cb25c3b53346c8972fae30f8ee7411df910480ad6b2d60db83",
		Spoofed:     "f0fd6c5b410f25cb25c3b53346c8972fae30f8ee7411df910480ad6b2d60db83",
		System:      true,
		Spoof:       true,
		Access:      map[string]Access{"com.google.android.gms": {Battery: "unrestricted"}},
		Warning:     1,
	},
	{
		Name:     Aurora,
		Repo:     "https://f-droid.org/repo",
		Packages: []string{"com.aurora.store"},
		Signer:   "5c83c7672b929955dc0a1db89a5e6ae4389e2eae7ec939956041694e5815f532",
		Access:   map[string]Access{"com.aurora.store": {InstallUnknown: true, AllFiles: true, Links: true}},
		Warning:  1,
	},
}

func (x Extra) listedBy(signer string) bool {
	return signer == x.Signer || x.IndexSigner != "" && signer == x.IndexSigner
}

func (x Extra) installedBy(signers []string, overridden bool) bool {
	return slices.Contains(signers, x.Signer) || overridden && x.Spoofed != "" && slices.Contains(signers, x.Spoofed)
}

func spoofing(pkg string) (Extra, bool) {
	i := slices.IndexFunc(catalog, func(x Extra) bool { return x.Spoof && x.Spoofed != "" && slices.Contains(x.Packages, pkg) })
	if i < 0 {
		return Extra{}, false
	}
	return catalog[i], true
}

func Spoofs(pkg string) bool {
	_, ok := spoofing(pkg)
	return ok
}

func Signers(pkg string, reported []string, overridden bool) []string {
	x, ok := spoofing(pkg)
	if !ok || !overridden || !slices.Contains(reported, x.Spoofed) {
		return reported
	}
	var out []string
	for _, s := range reported {
		if s == x.Spoofed {
			s = x.Signer
		}
		if !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

func Lookup(name string) (Extra, bool) {
	i := slices.IndexFunc(catalog, func(x Extra) bool { return x.Name == name })
	if i < 0 {
		return Extra{}, false
	}
	return catalog[i], true
}

func Catalog() []Extra {
	out := slices.Clone(catalog)
	for i := range out {
		out[i].Access = maps.Clone(out[i].Access)
	}
	return out
}

func Warnings() map[string]int {
	out := map[string]int{}
	for _, x := range catalog {
		out[x.Name] = x.Warning
	}
	return out
}
