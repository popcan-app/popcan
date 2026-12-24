package skills

import (
	"context"
	"errors"
	"testing"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/scripthost"
)

type liveRows struct {
	args    []any
	profile int
}

func (l *liveRows) Query(_ context.Context, _ string, profile int, _, _ string, args []any, _ int) (agenttools.AppRows, error) {
	l.args = args
	l.profile = profile
	return agenttools.AppRows{Columns: []string{"token"}, Rows: [][]any{{"tok"}}, PossiblyIncomplete: true}, nil
}

func (l *liveRows) Summary(_ context.Context, _ string, profile int) (string, error) {
	l.profile = profile
	return "summary", nil
}

func (l *liveRows) Grep(context.Context, string, int, string, string) ([]agenttools.AppHit, error) {
	return nil, nil
}

func (l *liveRows) Diff(context.Context, string, int, string) (agenttools.AppDiff, error) {
	return agenttools.AppDiff{}, nil
}

func TestAppDataNeedsAndModule(t *testing.T) {
	t.Parallel()
	for need, valid := range map[string]bool{"appdata:com.example.notes": true, "appdata:*": false, "appdata:../x": false, "appdata:": false} {
		if ValidNeed(need) != valid {
			t.Errorf("%s: want %v", need, valid)
		}
	}
	if NeedScope("appdata:com.example.notes") != "devices.read" {
		t.Fatal("scope")
	}
	ctx := t.Context()
	l := &liveRows{}
	query := func(granted []string, pkg string) (any, error) {
		return appDataModule(l, granted, 0)["query"].Call(ctx, []any{pkg, "notes.db", "select token from s where id = ?", []any{float64(1)}, map[string]any{"profile": 10}})
	}
	for _, tc := range []struct {
		name    string
		granted []string
		pkg     string
		err     error
	}{
		{"granted", []string{"appdata:com.example.notes"}, "com.example.notes", nil},
		{"other app", []string{"appdata:com.example.notes"}, "com.example.other", scripthost.ErrCapability},
		{"apps need is not enough", []string{"apps:com.example.notes"}, "com.example.notes", scripthost.ErrCapability},
		{"bad package", []string{"*"}, "../x", scripthost.ErrScript},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, err := query(tc.granted, tc.pkg)
			if !errors.Is(err, tc.err) {
				t.Fatalf("%v", err)
			}
			if err == nil {
				m := out.(map[string]any)
				if m["possiblyIncomplete"] != true || len(l.args) != 1 || l.profile != 10 {
					t.Fatalf("%v %v %d", m, l.args, l.profile)
				}
			}
		})
	}
	if _, err := appDataModule(nil, []string{"*"}, 0)["summary"].Call(ctx, []any{"com.example.notes"}); !errors.Is(err, scripthost.ErrScript) {
		t.Fatalf("unwired: %v", err)
	}
}
