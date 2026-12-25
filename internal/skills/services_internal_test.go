package skills

import "testing"

func TestAServiceAndItsFolderGoTogether(t *testing.T) {
	t.Parallel()
	service, other := Meta{Service: &ServiceMeta{}}, Meta{}
	for _, tc := range []struct {
		dir  string
		meta Meta
		good bool
	}{{"services/x", service, true}, {"services/x", other, false}, {"workflows/x", service, false}, {"workflows/x", other, true}} {
		if ps := misplaced(tc.dir, tc.meta); (len(ps) == 0) != tc.good {
			t.Errorf("%s: %+v", tc.dir, ps)
		}
	}
}
