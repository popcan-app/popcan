package desk

import (
	"context"
	"testing"

	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

func TestANewBucketIsWarnedOfWhatItsPlanLacks(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	home := r.home("Home")
	r.provider("Cloud")
	r.change = func(o *Options) {
		o.New = func(_ context.Context, app string, c spec.Copies, _ string) objects.Warning {
			if app != "notes" || c.When != "daily" {
				t.Error(app, c)
			}
			return objects.SameDisk
		}
	}
	r.again()
	all, err := r.Offers(t.Context(), "notes", spec.Copies{When: "daily"}, 1)
	r.must(err)
	for _, o := range all {
		if is := o.Warning; o.ID == home && is != objects.SameDisk || o.ID != home && is != objects.NoBackup {
			t.Fatal(all)
		}
	}
}
