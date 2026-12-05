package fake_test

import (
	"errors"
	"testing"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/agenttoolstest"
	"github.com/popcan-app/popcan/internal/agenttools/fake"
)

func TestConformance(t *testing.T) {
	agenttoolstest.Run(t, func(*testing.T) agenttools.Devices { return fake.New() })
}

func TestFake(t *testing.T) {
	d := fake.New()
	ctx := t.Context()
	if err := d.Act(ctx, "pixel-1", 0, agenttools.Selector{Text: "Open"}, agenttools.Action{Kind: "click"}); err != nil {
		t.Fatal(err)
	}
	if err := d.Act(ctx, "pixel-1", 0, agenttools.Selector{Text: "Missing"}, agenttools.Action{Kind: "click"}); !errors.Is(err, agenttools.ErrNotFound) {
		t.Fatal(err)
	}
	if err := d.LaunchApp(ctx, "pixel-1", 2, "com.greenleaf.example"); err != nil {
		t.Fatal(err)
	}
	if err := d.LaunchApp(ctx, "pixel-1", 2, "com.missing.example"); !errors.Is(err, agenttools.ErrNotFound) {
		t.Fatal(err)
	}
	img, err := d.Screenshot(ctx, "pixel-1", 2)
	if err != nil || img.Format != "png" || len(img.Data) == 0 {
		t.Fatal(err)
	}
	if got := d.Log(); len(got) != 2 {
		t.Fatalf("log %v", got)
	}
	p, err := fake.WebContent{}.Page(ctx, "pixel-1", 0, agenttools.PageOptions{Format: "markdown"})
	if err != nil || p.Markdown == "" {
		t.Fatal(err)
	}
}
