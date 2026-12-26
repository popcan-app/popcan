package deviceerr_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/deviceerr"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/devices"
)

func TestMap(t *testing.T) {
	t.Parallel()
	for code, want := range map[string]error{
		"excluded": agenttools.ErrKept, "no_editor": agenttools.ErrNoField, "reading_off": agenttools.ErrReadingOff, "not_found": agenttools.ErrNotFound, "bad_params": agenttools.ErrInvalid, "invalid_params": agenttools.ErrInvalid,
		"too_large": agenttools.ErrTooLarge, "unsupported": agenttools.ErrUnsupported, "unknown_method": agenttools.ErrUnsupported, "disabled": agenttools.ErrUnsupported,
		"rejected": agenttools.ErrRejected, "too_many_windows": agenttools.ErrRejected, "timeout": agenttools.ErrUnavailable, "internal": agenttools.ErrUnavailable, "unreachable": agenttools.ErrUnavailable, "new_code": agenttools.ErrUnavailable,
	} {
		err := fmt.Errorf("call: %w", &deviceapi.Error{Code: code})
		if got := deviceerr.Map(err); !errors.Is(got, want) || errors.Is(got, agenttools.ErrUnavailable) != errors.Is(want, agenttools.ErrUnavailable) {
			t.Errorf("%s: %v", code, got)
		}
		if got := deviceerr.Element(err); code != "timeout" && !errors.Is(got, want) {
			t.Errorf("element, %s: %v", code, got)
		}
	}
	if got := deviceerr.Element(&deviceapi.Error{Code: "timeout"}); !errors.Is(got, agenttools.ErrNotFound) || errors.Is(got, agenttools.ErrUnavailable) {
		t.Errorf("an element that never came: %v", got)
	}
	for err, want := range map[error]error{
		devices.ErrNotFound:      agenttools.ErrNotFound,
		deviceapi.ErrInvalid:     agenttools.ErrInvalid,
		context.DeadlineExceeded: context.DeadlineExceeded,
		context.Canceled:         context.Canceled,
		agenttools.ErrLease:      agenttools.ErrLease,
	} {
		if got := deviceerr.Map(err); !errors.Is(got, want) {
			t.Errorf("%v: %v", err, got)
		}
		if got := deviceerr.Element(err); !errors.Is(got, want) {
			t.Errorf("element, %v: %v", err, got)
		}
	}
	if deviceerr.Map(nil) != nil || deviceerr.Element(nil) != nil {
		t.Error("no error became one")
	}
}

func TestRefusedNamesTheCover(t *testing.T) {
	t.Parallel()
	err := deviceerr.Map(&deviceapi.Error{Code: "rejected", Obscured: &deviceapi.Obscured{UID: 10090, Package: "com.example.bubble"}})
	if !errors.Is(err, agenttools.ErrRejected) || !strings.Contains(err.Error(), "a window of com.example.bubble (uid 10090) covers that point") {
		t.Fatal(err)
	}
}
