package app

import (
	"errors"
	"testing"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/skills"
)

func TestAnElementThatIsNotThereIsNoOutage(t *testing.T) {
	t.Parallel()
	ad, dev := startedPhone(t)
	for _, kind := range []string{"click", "longClick", "setText", "focus", "scroll"} {
		err := ad.Act(t.Context(), 0, agenttools.Selector{Text: "Gone"}, agenttools.Action{Kind: kind, Text: "x"})
		if !errors.Is(err, agenttools.ErrNotFound) || skills.ClassOf(err) != "" {
			t.Errorf("%s: %v, class %q", kind, err, skills.ClassOf(err))
		}
	}
	dev.Handle("ui.tree", func(*deviceapitest.Call) (any, error) { return nil, &deviceapi.Error{Code: "timeout"} })
	if _, err := ad.UITree(t.Context(), 0); !errors.Is(err, agenttools.ErrUnavailable) || skills.ClassOf(err) != skills.ClassTransient {
		t.Errorf("a phone that does not answer: %v, class %q", err, skills.ClassOf(err))
	}
	dev.Handle("ui.act", func(*deviceapitest.Call) (any, error) { return nil, &deviceapi.Error{Code: "bad_params"} })
	if err := ad.Act(t.Context(), 0, agenttools.Selector{Text: "Notes"}, agenttools.Action{Kind: "click"}); !errors.Is(err, agenttools.ErrInvalid) || skills.ClassOf(err) != "" {
		t.Errorf("a wrong call: %v, class %q", err, skills.ClassOf(err))
	}
}
