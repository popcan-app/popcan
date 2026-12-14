package extras

import (
	"context"
	"maps"
	"slices"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	choiceBattery        = "battery"
	choiceInstallUnknown = "installUnknown"
	choiceAllFiles       = "allFiles"
	choiceLinks          = "links"
	choiceOpenLinks      = "openLinks"
)

func missing(want Access, a deviceapi.AppAccess, chosen map[string]string) []deviceapi.AppAccessSet {
	on := true
	var out []deviceapi.AppAccessSet
	free := func(name string) bool { _, ok := chosen[name]; return !ok }
	if want.Battery != "" && free(choiceBattery) && a.Battery != want.Battery {
		out = append(out, deviceapi.AppAccessSet{Battery: want.Battery})
	}
	if want.InstallUnknown && free(choiceInstallUnknown) && a.InstallUnknownRequested && !a.InstallUnknown {
		out = append(out, deviceapi.AppAccessSet{InstallUnknown: &on})
	}
	if want.AllFiles && free(choiceAllFiles) && a.AllFiles != nil && a.AllFilesRequested && !*a.AllFiles {
		out = append(out, deviceapi.AppAccessSet{AllFiles: &on})
	}
	if want.Links && free(choiceLinks) && chosen[choiceOpenLinks] != "false" && a.Links != nil && len(a.Domains) > 0 && !*a.Links {
		out = append(out, deviceapi.AppAccessSet{Links: &on})
	}
	return out
}

func (s *Service) choices(ctx context.Context, pkg string) (map[string]string, error) {
	rows, err := s.o.Queries.AppAccessChoicesOf(ctx, db.AppAccessChoicesOfParams{DeviceID: fleet.PhoneID, Package: pkg})
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, r := range rows {
		out[r.Name] = r.Value
	}
	return out, nil
}

func (s *Service) access(ctx context.Context, c *deviceapi.Client, pkgs map[string]deviceapi.Package) (map[string][]deviceapi.AppAccessSet, error) {
	out := map[string][]deviceapi.AppAccessSet{}
	if !c.Hello().Has(deviceapi.FeatureAppAccess) {
		return out, nil
	}
	for _, x := range s.cat {
		for _, pkg := range slices.Sorted(maps.Keys(x.Access)) {
			if _, ok := pkgs[pkg]; !ok {
				continue
			}
			a, err := c.AppAccess(ctx, pkg)
			if err != nil {
				continue
			}
			chosen, err := s.choices(ctx, pkg)
			if err != nil {
				return nil, err
			}
			out[pkg] = missing(x.Access[pkg], a, chosen)
		}
	}
	return out, nil
}
