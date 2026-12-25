package app

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/signin"
)

const (
	fillTimeout  = 5 * time.Second
	systemUI     = "com.android.systemui"
	windowApp    = "application"
	windowInput  = "input_method"
	nativeID     = ":id/"
	notInFront   = "%s is not in front on the phone; open it and try again"
	changedOther = "the screen changed while Popcan was checking it; look at it and try again"
)

// signInPhone types a secret only where it belongs. Every read happens on one connection right before the value is
// opened, and the field is named by the window it was checked in, so an app that comes to the front in between gets nothing.
type signInPhone struct{ dev agentDevices }

func signersOf(ps []deviceapi.Package, pkg string) []string {
	i := slices.IndexFunc(ps, func(p deviceapi.Package) bool { return p.Package == pkg })
	if i < 0 {
		return nil
	}
	out := slices.Clone(ps[i].Signers)
	slices.Sort(out)
	return out
}

func (p signInPhone) App(ctx context.Context, target string) (label string, signers []string, err error) {
	pkg, _, ok := deviceapi.ParseAppTarget(target)
	if !ok {
		return "", nil, signin.ErrInvalid
	}
	err = p.dev.do(ctx, func(c *deviceapi.Client) error {
		ps, err := c.Packages(ctx, false)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(ps, func(x deviceapi.Package) bool { return x.Package == pkg }) {
			return signin.Refuse("%s is not installed on the phone", pkg)
		}
		if signers = signersOf(ps, pkg); len(signers) == 0 {
			return signin.Refuse("the phone does not say who signed %s", pkg)
		}
		if list, err := c.Apps(ctx, true); err == nil {
			if i := slices.IndexFunc(list, func(a deviceapi.App) bool { return a.Package == pkg }); i >= 0 {
				label = list[i].Label
			}
		}
		return nil
	})
	return label, signers, phoneErr(err)
}

// phoneErr keeps a refusal and drops whatever else the phone said: it may quote what was typed.
func phoneErr(err error) error {
	if err == nil {
		return nil
	}
	if r, ok := errors.AsType[*signin.Refusal](err); ok {
		return r
	}
	for _, known := range []error{signin.ErrUsed, signin.ErrReference, signin.ErrInvalid, agenttools.ErrDenied, context.Canceled, context.DeadlineExceeded} {
		if errors.Is(err, known) {
			return known
		}
	}
	if errors.Is(err, agenttools.ErrLease) {
		return err
	}
	switch deviceapi.Code(err) {
	case "reading_off":
		return signin.Refuse("reading the screen is off (Settings › Accessibility), so Popcan cannot find the field")
	case "excluded":
		return signin.Refuse("the app is not to be read (Settings › Accessibility), so Popcan cannot find the field")
	}
	return signin.Refuse("the phone did not answer")
}

func (p signInPhone) Type(ctx context.Context, t signin.Typing) (moved bool, err error) {
	display := p.dev.anyDisplay(ctx)
	if t.Display != nil {
		display = *t.Display
	}
	var login string
	err = p.dev.guarded(ctx, display, "fill", true, nil, func(c *deviceapi.Client) error {
		target, pkg := agenttools.Browser, agenttools.Browser
		check := func() (deviceapi.Node, error) { return checkedSite(ctx, c, display, t) }
		if t.Place.App != "" {
			target = t.Place.App
			pkg, _, _ = deviceapi.ParseAppTarget(target)
			check = func() (deviceapi.Node, error) { return checkedApp(ctx, c, display, pkg, t) }
		}
		node, err := check()
		if err != nil {
			return err
		}
		v, err := t.Value()
		if err != nil {
			return err
		}
		if t.Kind == signin.KindLogin {
			login = v
		} else {
			p.dev.mask.Typed(pkg, node.ID)
		}
		if _, err := c.Act(ctx, deviceapi.ActRequest{Display: &display, Ref: node.Ref, Action: "setText", Value: v, TimeoutMS: int(fillTimeout / time.Millisecond)}); err != nil {
			if deviceapi.Code(err) == "not_found" {
				return signin.Refuse(changedOther)
			}
			return signin.Refuse("the field did not take the text")
		}
		moved = inFront(ctx, c, display, target) != nil
		return nil
	})
	if err != nil {
		return false, phoneErr(err)
	}
	if login != "" {
		_ = p.dev.noteTyped(ctx, login, nil)
	}
	if t.Address != "" {
		_ = p.dev.noteTyped(ctx, t.Address, nil)
	}
	return moved, nil
}

func inFront(ctx context.Context, c *deviceapi.Client, display int, target string) error {
	pkg, user, _ := deviceapi.ParseAppTarget(target)
	tasks, err := c.Tasks(ctx, &display)
	if err != nil {
		return err
	}
	front, ok := deviceapi.Foreground(tasks, display)
	if !ok || front.Package != pkg || front.User != user {
		return signin.Refuse(notInFront, target)
	}
	return nil
}

func checkedApp(ctx context.Context, c *deviceapi.Client, display int, pkg string, t signin.Typing) (deviceapi.Node, error) {
	ps, err := c.Packages(ctx, false)
	if err != nil {
		return deviceapi.Node{}, err
	}
	now := signersOf(ps, pkg)
	want := slices.Clone(t.Place.Signers)
	slices.Sort(want)
	if len(now) == 0 || len(want) == 0 || !slices.Equal(now, want) {
		return deviceapi.Node{}, signin.Refuse("%s is not signed by who signed it when the sign-in was given", pkg)
	}
	tree, err := c.Tree(ctx, &display, false)
	if err != nil {
		return deviceapi.Node{}, err
	}
	f, err := fieldFor(tree, pkg, t, nil)
	if err != nil {
		return deviceapi.Node{}, err
	}
	return f.node, inFront(ctx, c, display, t.Place.App)
}

func checkedSite(ctx context.Context, c *deviceapi.Client, display int, t signin.Typing) (deviceapi.Node, error) {
	none := deviceapi.Node{}
	if err := inFront(ctx, c, display, agenttools.Browser); err != nil {
		return none, err
	}
	tree, err := c.Tree(ctx, &display, false)
	if err != nil {
		return none, err
	}
	f, err := fieldFor(tree, agenttools.Browser, t, webNode)
	if err != nil {
		return none, err
	}
	pages, err := c.WebPages(ctx, &display)
	if err != nil {
		return none, err
	}
	var shown []deviceapi.WebPage
	for _, p := range pages.Pages {
		if p.Kind == "chromium" && p.WindowID == f.window.WindowID && (p.Visible == nil || *p.Visible) {
			shown = append(shown, p)
		}
	}
	if len(shown) != 1 {
		return none, signin.Refuse("Popcan cannot tell which page is in front in the browser")
	}
	forms, err := c.WebForms(ctx, shown[0].Page, 500)
	if err != nil {
		return none, err
	}
	if err := onlyThePage(forms, f.all, f.node, t.Kind == signin.KindPassword); err != nil {
		return none, err
	}
	if got, err := signin.CleanSite(forms.URL); err != nil || got != t.Place.Site {
		return none, signin.Refuse("the page in front is not %s", t.Place.Site)
	}
	return f.node, nil
}

// webNode leaves out the browser's own fields, such as the address bar.
func webNode(n deviceapi.Node) bool { return !strings.Contains(n.ID, nativeID) }

var textInputs = []string{"", "text", "email", "password", "tel", "number", "search", "url"}

// onlyThePage makes sure the field belongs to the page itself and not to a frame in it, which may be another site:
// the screen shows both alike, the page's own forms tell them apart.
func onlyThePage(forms deviceapi.WebForms, onScreen []deviceapi.Node, field deviceapi.Node, password bool) error {
	refused := signin.Refuse("the field may belong to another site inside the page")
	if forms.Truncated {
		return refused
	}
	fields, sameID, kinds := 0, 0, 0
	for _, f := range forms.Forms {
		for _, x := range f.Fields {
			if f.Frame {
				if field.ID != "" && x.ID == field.ID {
					return refused
				}
				continue
			}
			if x.Tag != "textarea" && (x.Tag != "input" || !slices.Contains(textInputs, strings.ToLower(x.Type))) || !x.Visible {
				continue
			}
			fields++
			if field.ID != "" && x.ID == field.ID {
				sameID++
			}
			if strings.EqualFold(x.Type, "password") {
				kinds++
			}
		}
	}
	screenID, screenKinds := 0, 0
	for _, n := range onScreen {
		if field.ID != "" && n.ID == field.ID {
			screenID++
		}
		if n.Password {
			screenKinds++
		}
	}
	switch {
	case field.ID != "" && sameID == 1 && screenID == 1:
		return nil
	case field.ID == "" && password && kinds > 0 && kinds == screenKinds:
		return nil
	case field.ID == "" && !password && fields > 0 && fields == len(onScreen):
		return nil
	}
	return refused
}

type foundField struct {
	node   deviceapi.Node
	window deviceapi.Window
	all    []deviceapi.Node
}

func editable(nodes []deviceapi.Node, keep func(deviceapi.Node) bool, out []deviceapi.Node) []deviceapi.Node {
	for _, n := range nodes {
		if n.Editable && (keep == nil || keep(n)) {
			out = append(out, n)
		}
		out = editable(n.Children, keep, out)
	}
	return out
}

func named(n deviceapi.Node, e signin.Element) bool {
	match := func(want string, have ...string) bool {
		return want == "" || slices.ContainsFunc(have, func(h string) bool { return strings.EqualFold(h, want) })
	}
	id := n.ID
	if _, after, ok := strings.Cut(id, nativeID); ok {
		id = after
	}
	return match(e.Text, n.Text, n.Name, n.Hint) && match(e.Desc, n.Desc, n.Name) && match(e.Resource, n.ID, id) && match(e.Class, n.Class)
}

// fieldFor finds the one field to type into, in a window of pkg that has the focus and is not covered.
func fieldFor(tree deviceapi.Tree, pkg string, t signin.Typing, keep func(deviceapi.Node) bool) (foundField, error) {
	if tree.Truncated {
		return foundField{}, signin.Refuse("the screen is too large to check")
	}
	var found []foundField
	for _, w := range tree.Windows {
		if w.Package != pkg || w.Type != windowApp || !w.Focused && !w.Active {
			continue
		}
		all := editable(w.Nodes, keep, nil)
		for _, n := range all {
			if n.Visible != nil && !*n.Visible || n.Enabled != nil && !*n.Enabled || n.Package != "" && n.Package != pkg {
				continue
			}
			if t.Element == nil && n.Focused || t.Element != nil && named(n, *t.Element) {
				found = append(found, foundField{node: n, window: w, all: all})
			}
		}
	}
	if t.Element != nil && t.Element.Index != nil {
		if i := *t.Element.Index; i >= 0 && i < len(found) {
			found = found[i : i+1]
		} else {
			found = nil
		}
	}
	switch {
	case len(found) == 0 && t.Element == nil:
		return foundField{}, signin.Refuse("no text field of %s has the focus; tap the field or name it in element", pkg)
	case len(found) == 0:
		return foundField{}, signin.Refuse("%s shows no such text field", pkg)
	case len(found) > 1:
		return foundField{}, signin.Refuse("more than one field fits; tap the right one or name it more exactly")
	}
	f := found[0]
	if f.node.Ref == "" {
		return foundField{}, signin.Refuse("the phone cannot name that field")
	}
	if t.Kind == signin.KindPassword && !f.node.Password {
		return foundField{}, signin.Refuse("that field shows what is typed, so it is not a password field; hide the password on the screen or choose the right field")
	}
	if by, ok := covered(tree, f); ok {
		return foundField{}, signin.Refuse("%s covers the field; close it first", by)
	}
	return f, nil
}

func covered(tree deviceapi.Tree, f foundField) (string, bool) {
	b := f.node.Bounds
	if len(b) != 4 || b[2] <= b[0] || b[3] <= b[1] {
		return "something", true
	}
	for _, w := range tree.Windows {
		if w.Layer <= f.window.Layer || w.WindowID == f.window.WindowID || w.Type == windowInput || w.Package == f.window.Package || w.Package == systemUI || w.Package == deviceShell {
			continue
		}
		if len(w.Bounds) != 4 || w.Bounds[0] < b[2] && w.Bounds[2] > b[0] && w.Bounds[1] < b[3] && w.Bounds[3] > b[1] {
			if w.Package == "" {
				return "another window", true
			}
			return w.Package, true
		}
	}
	return "", false
}
