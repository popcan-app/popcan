package app

import (
	"net/http"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/inbox"
)

func TestAQuestionAboutClearingACopyNamesItsProfile(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	_, token, _ := e.a.Auth.CreateAPIToken(t.Context(), "Claude", []string{"*"})
	e.asksFirst()
	e.dev.Update(func(s *deviceapitest.State) {
		s.Profiles = []deviceapi.AndroidProfile{{User: 0, Name: "Owner"}, {User: 10, Name: "Work"}}
	})
	if c, b := e.do(token, http.MethodPost, "/api/v1/device/apps/"+shopApp+"/clear-data?user=10", ""); c != http.StatusForbidden || !strings.Contains(b, "Inbox") {
		t.Fatal(c, b)
	}
	if it := e.answer(inbox.Deny); !strings.Contains(it.Title, "in the Android profile “Work” (10)") || !strings.Contains(it.Body, "other profiles") {
		t.Fatalf("%q %q", it.Title, it.Body)
	}
}

func TestAnAgentThatResumesARunNamesItsFunction(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	r := e.run(t.Context(), "text", map[string]any{"texts": []string{"a"}}, "")
	if ref := e.a.runRef(t.Context(), r.ID); ref != r.Ref || ref == "" {
		t.Fatal(ref)
	}
	if ref := e.a.runRef(t.Context(), "run_gone"); ref != "" {
		t.Fatal(ref)
	}
}
