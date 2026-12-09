package skills

import (
	"context"
	"errors"
	"testing"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/scripthost"
)

type liveRows struct{ args []any }

func (l *liveRows) Query(_ context.Context, _, _, _, _ string, args []any, _ int) (agenttools.AppRows, error) {
	l.args = args
	return agenttools.AppRows{Columns: []string{"token"}, Rows: [][]any{{"tok"}}, PossiblyIncomplete: true}, nil
}

func (l *liveRows) Summary(context.Context, string, string) (string, error) { return "summary", nil }

func (l *liveRows) Grep(context.Context, string, string, string, string) ([]agenttools.AppHit, error) {
	return nil, nil
}

func (l *liveRows) Diff(context.Context, string, string, string) (agenttools.AppDiff, error) {
	return agenttools.AppDiff{}, nil
}

func TestAppDataNeedsAndModule(t *testing.T) {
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
		return appDataModule(l, granted)["query"].Call(ctx, []any{"pixel-1", pkg, "notes.db", "select token from s where id = ?", []any{float64(1)}})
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
				if m["possiblyIncomplete"] != true || len(l.args) != 1 {
					t.Fatalf("%v %v", m, l.args)
				}
			}
		})
	}
	if _, err := appDataModule(nil, []string{"*"})["summary"].Call(ctx, []any{"pixel-1", "com.example.notes"}); !errors.Is(err, scripthost.ErrScript) {
		t.Fatalf("unwired: %v", err)
	}
}
