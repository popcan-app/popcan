package deviceapi_test

import (
	"errors"
	"testing"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
)

func twoCopies(st *deviceapitest.State) {
	note := deviceapi.Notification{Key: "0|n", Package: "com.example.notes", Clearable: true, Actions: []deviceapi.NotificationAction{{Title: "Done"}}}
	copied := note
	copied.Key, copied.User = "10|n", 10
	st.Notifications = []deviceapi.Notification{note, copied}
	for i := range st.Packages {
		if st.Packages[i].Package == note.Package {
			st.Packages[i].Users = []int{0, 10}
		}
	}
}

func TestACallAboutANotificationNamesItsUser(t *testing.T) {
	t.Parallel()
	c, srv := settingsClient(t)
	ctx := t.Context()
	srv.Update(twoCopies)
	calls := map[string]func(user int) error{
		"open":    func(u int) error { return c.OpenNotification(ctx, "10|n", u) },
		"action":  func(u int) error { return c.NotificationAction(ctx, "10|n", u, 0, nil) },
		"dismiss": func(u int) error { return c.DismissNotification(ctx, "10|n", u) },
	}
	for name, call := range calls {
		if err := call(10); deviceapi.Code(err) != "unsupported" {
			t.Errorf("%s on an image that knows no users: %v", name, err)
		}
		if err := call(1000); !errors.Is(err, deviceapi.ErrInvalid) {
			t.Errorf("%s of no user: %v", name, err)
		}
	}
	srv.Update(func(s *deviceapitest.State) { s.Features = append(s.Features, deviceapi.FeatureNotificationUsers) })
	c, err := deviceapi.New(ctx, srv.Pipe(), deviceapi.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	if err := c.OpenNotification(ctx, "10|n", 0); deviceapi.Code(err) != "not_found" {
		t.Fatalf("a copy's notification without its user: %v", err)
	}
	if err := c.NotificationAction(ctx, "10|n", 10, 0, nil); err != nil {
		t.Fatal(err)
	}
	if err := c.DismissNotifications(ctx); err != nil || len(srv.State().Notifications) != 0 {
		t.Fatalf("not every user's are cleared: %+v %v", srv.State().Notifications, err)
	}
	if _, err := deviceapi.DecodeNotification([]byte(`{"key":"k","package":"com.example.notes","user":-1}`)); err == nil {
		t.Fatal("a user that cannot be")
	}
	if n, err := deviceapi.DecodeNotification([]byte(`{"key":"k","package":"com.example.notes","user":10}`)); err != nil || n.Target() != "com.example.notes@10" {
		t.Fatalf("%+v %v", n, err)
	}
}

func TestSettingsOfACopy(t *testing.T) {
	t.Parallel()
	c, srv := settingsClient(t)
	ctx := t.Context()
	srv.Update(twoCopies)
	const pkg = "com.example.notes"
	on := true
	set := deviceapi.AppAccessSet{Overlay: &on}
	calls := map[string]func() error{
		"read permissions": func() error { _, err := c.AppPermissions(ctx, pkg, 10); return err },
		"set a permission": func() error { _, err := c.SetAppPermission(ctx, pkg, 10, "camera", "deny"); return err },
		"size":             func() error { _, err := c.AppSize(ctx, pkg, 10); return err },
		"read access":      func() error { _, err := c.AppAccess(ctx, pkg, 10); return err },
		"set access":       func() error { _, err := c.SetAppAccess(ctx, pkg, 10, set); return err },
	}
	for name, call := range calls {
		if err := call(); deviceapi.Code(err) != "unsupported" {
			t.Errorf("%s on an image that knows no users: %v", name, err)
		}
	}
	if st := srv.State(); len(st.Permissions) != 0 || len(st.Access) != 0 {
		t.Fatalf("the main app was changed instead: %+v %+v", st.Permissions, st.Access)
	}
	srv.Update(func(s *deviceapitest.State) { s.Features = append(s.Features, deviceapi.FeatureAppUsers) })
	c, err := deviceapi.New(ctx, srv.Pipe(), deviceapi.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	for name, call := range calls {
		if err := call(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if p, err := c.AppPermissions(ctx, pkg, 0); err != nil || p.Permissions[0].Level != "ask" {
		t.Fatalf("the main app changed with its copy: %+v %v", p, err)
	}
	if a, err := c.AppAccess(ctx, pkg, 0); err != nil || a.Overlay {
		t.Fatalf("the main app changed with its copy: %+v %v", a, err)
	}
	if _, err := c.SetAppAccess(ctx, pkg, 10, deviceapi.AppAccessSet{}); !errors.Is(err, deviceapi.ErrInvalid) {
		t.Fatalf("nothing to change: %v", err)
	}
	if _, err := c.AppPermissions(ctx, pkg, 11); deviceapi.Code(err) != "not_found" {
		t.Fatalf("a profile without the app: %v", err)
	}
}

func TestPolicyNamesItsUsers(t *testing.T) {
	t.Parallel()
	for user, ok := range map[string]bool{"10": true, "0": false, "010": false, "-1": false, "1000": false, "x": false, "": false} {
		p := deviceapi.PermissionPolicy{Mode: "all", Users: map[string]deviceapi.PolicyChoices{user: {}}}
		if p.Valid() != ok {
			t.Errorf("%q: %v", user, !ok)
		}
	}
	bad := deviceapi.PolicyChoices{Apps: map[string]map[string]string{"com.example.notes": {"camera": "root"}}}
	if (deviceapi.PermissionPolicy{Mode: "all", Users: map[string]deviceapi.PolicyChoices{"10": bad}}).Valid() {
		t.Error("a level that is none")
	}
}
