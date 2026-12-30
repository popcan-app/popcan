package cloudtest

import (
	"encoding/json"
	"net/http"
	"strconv"
	"sync"
)

// Auth is where a cloud gives its tokens. The owner's side of it are the methods.
type Auth struct {
	// Rotates gives another refresh token with each use, as Microsoft does.
	Rotates bool
	// Code is what the owner types, or what the page shows to be pasted.
	Code string

	mu      sync.Mutex
	n       int
	said    string
	refresh map[string]bool
	access  map[string]bool
	out     bool
	asked   int
}

// Allow is the owner who says yes, Deny who says no.
func (a *Auth) Allow() { a.say("yes") }
func (a *Auth) Deny()  { a.say("access_denied") }

func (a *Auth) say(s string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.said = s
}

// TakeBack is an owner who takes the right back at the cloud.
func (a *Auth) TakeBack() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.out, a.access = true, nil
}

// Expire lets every access token end now.
func (a *Auth) Expire() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.access = nil
}

// Grant is a refresh token of an owner who signed in before.
func (a *Auth) Grant() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.fresh()
}

func (a *Auth) fresh() string {
	a.n++
	if a.refresh == nil {
		a.refresh = map[string]bool{}
	}
	s := "refresh-" + strconv.Itoa(a.n)
	a.refresh[s] = true
	return s
}

// Asked is how often tokens were asked for.
func (a *Auth) Asked() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.asked
}

func (a *Auth) Good(r *http.Request) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.access[r.Header.Get("Authorization")]
}

func Answer(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// Token serves the address of the tokens. more is added to what it answers.
func (a *Auth) Token(w http.ResponseWriter, r *http.Request, more map[string]any) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.asked++
	no := func(word string) { Answer(w, http.StatusBadRequest, map[string]string{"error": word}) }
	if r.PostFormValue("client_id") == "" {
		no("invalid_client")
		return
	}
	switch r.PostFormValue("grant_type") {
	case "urn:ietf:params:oauth:grant-type:device_code":
		if r.PostFormValue("device_code") != "device" {
			no("invalid_grant")
			return
		}
		if a.said == "" {
			no("authorization_pending")
			return
		}
		if a.said != "yes" {
			no(a.said)
			return
		}
	case "authorization_code":
		if r.PostFormValue("code") != a.Code || r.PostFormValue("code_verifier") == "" {
			no("invalid_grant")
			return
		}
	case "refresh_token":
		if a.out || !a.refresh[r.PostFormValue("refresh_token")] {
			no("invalid_grant")
			return
		}
	default:
		no("unsupported_grant_type")
		return
	}
	a.n++
	token := "access-" + strconv.Itoa(a.n)
	if a.access == nil {
		a.access = map[string]bool{}
	}
	a.access["Bearer "+token] = true
	out := map[string]any{"access_token": token, "expires_in": 3600, "token_type": "bearer"}
	if a.Rotates || r.PostFormValue("grant_type") != "refresh_token" {
		out["refresh_token"] = a.fresh()
		a.out = false
	}
	for k, v := range more {
		out[k] = v
	}
	Answer(w, http.StatusOK, out)
}

// Device serves the address a sign-in begins at. page is the name of the field with the page.
func (a *Auth) Device(w http.ResponseWriter, r *http.Request, field, page string) {
	if r.PostFormValue("client_id") == "" || r.PostFormValue("scope") == "" {
		Answer(w, http.StatusUnauthorized, map[string]string{"error": "invalid_client"})
		return
	}
	Answer(w, http.StatusOK, map[string]any{"device_code": "device", "user_code": a.Code, field: page, "expires_in": 900, "interval": 5})
}
