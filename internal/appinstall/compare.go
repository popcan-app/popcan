package appinstall

import (
	"slices"

	"github.com/popcan-app/popcan/internal/appupdates"
	"github.com/popcan-app/popcan/internal/deviceapi"
)

// Verdict is what installing a file would do to the app that is there.
type Verdict string

const (
	Fresh          Verdict = "new"
	Newer        Verdict = "update"
	Same         Verdict = "same"
	Older        Verdict = "older"
	OtherSigner  Verdict = "other-signer"
	OtherApp     Verdict = "other-app"
	Incompatible Verdict = "incompatible"
	Unreadable   Verdict = "unreadable"
)

// Installs says whether Popcan goes on. An older version never goes over the data of a newer one.
func (v Verdict) Installs() bool { return v == Fresh || v == Newer || v == Same }

const deviceSDK = 36

// Compare judges a file by what the phone read in it. expected is the app it was chosen for, if any.
func Compare(info deviceapi.PackageInfo, installed *deviceapi.Package, expected, arch string) Verdict {
	if info.Package == "" {
		return Unreadable
	}
	if expected != "" && info.Package != expected {
		return OtherApp
	}
	if info.MinSDK > deviceSDK || !appupdates.Runs(arch, info.ABIs) || problem(info, "incompatible") {
		return Incompatible
	}
	if installed == nil {
		if problem(info, "signature") {
			return OtherSigner
		}
		return Fresh
	}
	if otherSigner(info, installed.Signers) {
		return OtherSigner
	}
	switch {
	case info.VersionCode > installed.VersionCode:
		return Newer
	case info.VersionCode == installed.VersionCode:
		return Same
	}
	return Older
}

func problem(info deviceapi.PackageInfo, code string) bool {
	return slices.ContainsFunc(info.Problems, func(p deviceapi.PackageProblem) bool { return p.Code == code })
}

func otherSigner(info deviceapi.PackageInfo, signers []string) bool {
	if i := info.Installed; i != nil && i.SignatureMatch != nil {
		return !*i.SignatureMatch
	}
	if problem(info, "signature") {
		return true
	}
	return len(signers) > 0 && len(info.Signers) > 0 && !shared(signers, info.Signers)
}

func shared(a, b []string) bool {
	return slices.ContainsFunc(a, func(s string) bool { return slices.Contains(b, s) })
}
