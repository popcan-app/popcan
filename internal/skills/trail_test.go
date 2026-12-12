package skills

import (
	"testing"

	"github.com/popcan-app/popcan/internal/agenttools/fake"
)

func TestTrailFollowsScreenshotCrops(t *testing.T) {
	tr := newTrail()
	devs := fake.New()
	shot, err := deviceModule(devs, fake.WebContent{}, []string{"*"}, tr)["screenshot"].Call(t.Context(), []any{"pixel-1"})
	if err != nil {
		t.Fatal(err)
	}
	data := shot.(map[string]any)["data"].(string)
	if o, ok := tr.find(data); !ok || o.crop || o.device != "pixel-1" || o.scale != 1 {
		t.Fatalf("screenshot not noted: %+v %v", o, ok)
	}
	img := imageModule(tr)
	out, err := img["crop"].Call(t.Context(), []any{data, 4.0, 10.0, 20.0, 30.0})
	if err != nil {
		t.Fatal(err)
	}
	o, ok := tr.find(out.(string))
	if !ok || !o.crop || o.w != 20 || o.h != 30 {
		t.Fatalf("crop not noted: %+v %v", o, ok)
	}
	again, err := img["crop"].Call(t.Context(), []any{out, 0.0, 0.0, 10.0, 10.0})
	if err != nil {
		t.Fatal(err)
	}
	if o, ok := tr.find(again.(string)); !ok || o.w != 10 {
		t.Fatalf("a crop of a crop: %+v %v", o, ok)
	}
	if _, ok := tr.find("aGVsbG8="); ok {
		t.Fatal("an unrelated image has an origin")
	}
	for i := range trailCap + 5 {
		tr.note(string(rune('a'+i)), origin{})
	}
	if len(tr.seen) != trailCap || len(tr.order) != trailCap {
		t.Fatalf("trail holds %d", len(tr.seen))
	}
}
