package deviceapi

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	FeaturePackageSigners = "packageSigners"

	maxInfoPermissions = 1000
	maxInfoABIs        = 16
	maxInfoProblems    = 16
)

// DecodePackageInfo reads what the phone found in an uploaded file. The file's author wrote most of it.
func DecodePackageInfo(raw []byte) (PackageInfo, error) {
	var in PackageInfo
	if json.Unmarshal(raw, &in) != nil || !ValidPackage(in.Package) {
		return PackageInfo{}, ErrProtocol
	}
	in.Label, in.VersionName = textcap.Line(in.Label, 200), textcap.Line(in.VersionName, 64)
	in.Format = infoWord(in.Format)
	in.VersionCode, in.Bytes = max(in.VersionCode, 0), max(in.Bytes, 0)
	in.MinSDK, in.TargetSDK = max(in.MinSDK, 0), max(in.TargetSDK, 0)
	in.ABIs = infoList(in.ABIs, maxInfoABIs, 32, "-_")
	in.Permissions = infoList(in.Permissions, maxInfoPermissions, 256, "._")
	in.Signers = cleanSigners(in.Signers)
	if in.Installed != nil {
		in.Installed.VersionCode = max(in.Installed.VersionCode, 0)
		in.Installed.VersionName = textcap.Line(in.Installed.VersionName, 64)
	}
	var ps []PackageProblem
	for _, p := range in.Problems {
		if len(ps) == maxInfoProblems {
			break
		}
		if p.Code = infoWord(p.Code); p.Code != "" {
			ps = append(ps, p)
		}
	}
	in.Problems = ps
	return in, nil
}

func infoWord(s string) string {
	if len(s) > 32 || strings.Trim(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_-") != "" {
		return ""
	}
	return s
}

func infoList(in []string, most, size int, marks string) []string {
	var out []string
	for _, s := range in {
		if s == "" || len(s) > size || strings.Trim(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"+marks) != "" {
			continue
		}
		out = append(out, s)
		if len(out) == most {
			break
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}
