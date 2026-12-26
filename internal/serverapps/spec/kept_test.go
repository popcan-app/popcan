package spec_test

import (
	"reflect"
	"slices"
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

func TestWhichPlacesOfAnImageGetAFolder(t *testing.T) {
	t.Parallel()
	own := func(target string) spec.Mount { return spec.Mount{Kind: spec.FromOwn, Name: "x", Target: target} }
	for name, x := range map[string]struct {
		mounts   []spec.Mount
		declared []string
		want     []string
	}{
		"nothing is named":             {nil, []string{"/var/opt/notes", "/cache/", "/cache"}, []string{"/cache", "/var/opt/notes"}},
		"the file names it":            {[]spec.Mount{own("/data")}, []string{"/data"}, nil},
		"the file has it in memory":    {[]spec.Mount{{Kind: spec.FromMemory, Target: "/data"}}, []string{"/data"}, nil},
		"the file has a file there":    {[]spec.Mount{{Kind: spec.FromConfig, Name: "c", Target: "/etc/app.conf"}}, []string{"/etc/app.conf"}, nil},
		"inside a folder of the file":  {[]spec.Mount{own("/config")}, []string{"/config/logs"}, nil},
		"inside one that is only read": {[]spec.Mount{{Kind: spec.FromOwn, Name: "x", Target: "/config", ReadOnly: true}}, []string{"/config/logs"}, []string{"/config/logs"}},
		"inside one in memory":         {[]spec.Mount{own("/config"), {Kind: spec.FromMemory, Target: "/config/run"}}, []string{"/config/run/db"}, []string{"/config/run/db"}},
		"above folders of the file":    {[]spec.Mount{own("/conf/data"), own("/conf/backup")}, []string{"/conf"}, []string{"/conf"}},
		"beside one that begins so":    {[]spec.Mount{own("/data")}, []string{"/database"}, []string{"/database"}},
		"one in another":               {nil, []string{"/a/b", "/a"}, []string{"/a", "/a/b"}},
		"no place for a folder":        {nil, []string{"/", "data", "/proc/x", "/dev/x", "/a:b", ""}, nil},
	} {
		if got := (spec.Service{Mounts: x.mounts}).Keeps(x.declared); !slices.Equal(got, x.want) {
			t.Errorf("%s: %q, want %q", name, got, x.want)
		}
	}
}

func TestAKeptPlaceIsAFolderOfThePlan(t *testing.T) {
	t.Parallel()
	was := spec.Plan{App: "demo", Services: []spec.Service{
		{Name: "web", User: "5", Mounts: []spec.Mount{{Kind: spec.FromOwn, Name: "backup", Target: "/conf/backup"}}}, {Name: "work"},
	}, Folders: []spec.Folder{{Kind: spec.Own, Name: "backup", From: "web"}}}
	places := map[string][]string{"web": {"/conf", "/var/my data"}, "work": {"/conf"}, "gone": {"/x"}}
	p := was.Keeping(places)
	if len(was.Folders) != 1 || len(was.Services[0].Mounts) != 1 {
		t.Fatal("the plan itself was changed")
	}
	want := map[string][]string{"web": {"/conf", "/var/my data"}, "work": {"/conf"}}
	if got := p.Kept(); !reflect.DeepEqual(got, want) || !reflect.DeepEqual(p.Keeping(places), p) {
		t.Errorf("%v", got)
	}
	if len(p.Folders) != 4 || p.Folders[1] != (spec.Folder{Kind: spec.Own, Name: ".popcan/web/conf", User: "5", From: "web"}) || p.Folders[3].Name != ".popcan/work/conf" {
		t.Errorf("two parts with one image share a folder: %+v", p.Folders)
	}
	if m := p.Services[0].Mounts; m[0].Target != "/conf" || m[1].Target != "/conf/backup" {
		t.Errorf("the folder of the file is not on top: %+v", m)
	}
	for name, ok := range map[string]bool{
		spec.KeptName("web", "/var/my data"): true, ".popcan/web/var/x": false, ".popcan/web/..": false, ".popcan/we b/x": false, ".popcan/web/proc": false, "data/web/x": false, ".popcan/web/a%2f%2e%2e": false,
	} {
		if _, _, is := spec.KeptPlace(name); is != ok {
			t.Errorf("%q: %v", name, is)
		}
	}
}
