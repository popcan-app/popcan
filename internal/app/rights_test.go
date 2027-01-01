package app

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/store"
)

// openOperations are all that work without a session or a token's scope. Everything else without a scope is the owner's.
var openOperations = []string{
	"help-claim", "help-visit", "machines-hello", "main-aside", "me-invite-begin", "me-invite-check", "me-invite-finish", "me-sign-in-begin", "me-sign-in-finish",
	"passkey-sign-in-begin", "passkey-sign-in-finish", "recover", "recover-code", "session-state", "setup", "setup-check", "setup-restore-clouds", "setup-restore-disks", "setup-restore-file",
	"setup-restore-get", "setup-restore-key", "setup-restore-look", "setup-restore-piece", "setup-restore-place", "setup-restore-restart",
	"setup-restore-show", "setup-restore-sign-in", "setup-restore-sign-in-code", "setup-restore-sign-in-get", "setup-restore-start", "setup-restore-stop", "setup-restore-upload", "sign-in", "widgets-picture", "widgets-render",
}

// ownerOperations have a scope that says what they are about, and still refuse every token.
var ownerOperations = []string{
	"device-stop", "devices-image-update", "upkeep-run",
}

var pathParam = regexp.MustCompile(`\{[^}]+\}`)

func TestTokensReachOnlyOperationsWithAScope(t *testing.T) {
	a, err := Build(t.Context(), config.Config{DataDir: t.TempDir(), Listen: ":0"}, ":memory:", store.NopLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	_, tok, err := a.Auth.CreateAPIToken(t.Context(), "all", []string{"*"})
	if err != nil {
		t.Fatal(err)
	}
	ask := func(method, path string) (int, string) {
		r := httptest.NewRequest(method, "http://localhost"+pathParam.ReplaceAllString(path, "1"), nil)
		r.Header.Set("Authorization", "Bearer "+tok)
		w := httptest.NewRecorder()
		a.Handler().ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	var open, seen []string
	for path, item := range a.API.API.OpenAPI().Paths {
		for method, op := range map[string]*huma.Operation{
			http.MethodGet: item.Get, http.MethodPost: item.Post, http.MethodPut: item.Put, http.MethodPatch: item.Patch, http.MethodDelete: item.Delete,
		} {
			if op == nil {
				continue
			}
			seen = append(seen, op.OperationID)
			if op.Metadata["public"] == true || op.Metadata["keyed"] == true {
				open = append(open, op.OperationID)
				continue
			}
			scope, _ := op.Metadata["scope"].(string)
			if scope != "" && !slices.Contains(ownerOperations, op.OperationID) {
				continue
			}
			if code, body := ask(method, path); code != http.StatusForbidden {
				t.Errorf("%s answers a token: %d %s", op.OperationID, code, body)
			}
		}
	}
	slices.Sort(open)
	if !slices.Equal(open, openOperations) {
		t.Errorf("open to anyone: %s", strings.Join(open, ", "))
	}
	for _, id := range ownerOperations {
		if !slices.Contains(seen, id) {
			t.Errorf("there is no %s", id)
		}
	}
}
