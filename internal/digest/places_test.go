package digest

import (
	"fmt"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agenttools"
)

const shopApp = "com.greenleaf.example"

func at(n agenttools.UINode, x, y, w, h int) agenttools.UINode {
	n.Bounds = [4]int{x, y, x + w, y + h}
	if n.Resource != "" {
		n.Resource = shopApp + ":id/" + n.Resource
	}
	return n
}

func box(id string, tap bool, x, y, w, h int, in ...agenttools.UINode) agenttools.UINode {
	n := at(agenttools.UINode{Class: "android.view.ViewGroup", Resource: id, Enabled: true, Clickable: tap}, x, y, w, h)
	n.Children = in
	return n
}

func count(n agenttools.UINode) int {
	all := 1
	for _, ch := range n.Children {
		all += count(ch)
	}
	return all
}

func tabs(on int) agenttools.UINode {
	bar := box("bottom_navigation", false, 0, 2200, 1080, 200)
	for i, l := range []string{"Home", "Offers", "Card", "Orders", "Profile"} {
		icon := node("ImageView", "", "navigation_bar_item_icon_view")
		tab := box("tab_"+strings.ToLower(l), true, i*216, 2200, 216, 200, box("navigation_bar_item_icon_container", false, i*216+60, 2220, 96, 96, at(icon, i*216+70, 2230, 76, 76)), box("navigation_bar_item_labels_group", false, i*216, 2320, 216, 60, at(node("TextView", l, "navigation_bar_item_large_label_view"), i*216+40, 2330, 136, 40)))
		tab.Checked = i == on
		bar.Children = append(bar.Children, tab)
	}
	return bar
}

func shopHome(scroll, liked int) *agenttools.UINode {
	grid := box("product_grid", false, 0, 300, 1080, 1900)
	grid.Class = "androidx.recyclerview.widget.RecyclerView"
	for i := range 10 {
		x, y := i%2*540, 320+i/2*420-scroll
		heart := at(agenttools.UINode{Class: "android.widget.ImageButton", Desc: "Add to favourites", Resource: "favourite", Enabled: true, Clickable: true, Checked: i < liked}, x+440, y+10, 80, 80)
		grid.Children = append(grid.Children, box("product_card", true, x, y, 540, 410,
			box("image_container", false, x, y, 540, 250, at(node("ImageView", "", "product_image"), x+10, y+10, 520, 240), heart),
			at(node("TextView", fmt.Sprintf("Oat milk number %d, 1 litre", i), "product_name"), x+20, y+260, 500, 50),
			at(node("TextView", fmt.Sprintf("%d.49 EUR", i+1), "product_price"), x+20, y+320, 200, 50),
			at(node("TextView", "-20%", "discount_badge"), x+300, y+320, 100, 40),
		))
	}
	search := box("search_bar", true, 20, 100, 1040, 120, at(node("ImageView", "", "search_icon"), 40, 120, 80, 80), at(node("TextView", "Search in Greenleaf", "search_hint"), 140, 130, 600, 60))
	return screen(shopApp, "Greenleaf", box("root", false, 0, 0, 1080, 2400, box("content", false, 0, 0, 1080, 2200, search, grid), tabs(0)))
}

func shopCoupons() *agenttools.UINode {
	list := box("coupon_list", false, 0, 300, 1080, 1900)
	for i := range 14 {
		y := 300 + i*135
		list.Children = append(list.Children, box("coupon_row", true, 0, y, 1080, 130,
			at(node("ImageView", "", "coupon_image"), 20, y+10, 110, 110),
			box("coupon_texts", false, 150, y, 700, 130, at(node("TextView", fmt.Sprintf("%d%% off coffee and cake", 5+i), "coupon_title"), 150, y+10, 700, 50), at(node("TextView", fmt.Sprintf("Valid until %d January", i+1), "coupon_until"), 150, y+70, 700, 40)),
			at(agenttools.UINode{Class: "android.widget.Button", Text: "Activate", Resource: "coupon_activate", Enabled: true, Clickable: true}, 870, y+30, 190, 70),
		))
	}
	return screen(shopApp, "Coupons", box("root", false, 0, 0, 1080, 2400, at(node("TextView", "My coupons", "title"), 40, 100, 600, 80), list, tabs(1)))
}

func shopSettings(push bool) *agenttools.UINode {
	page := box("settings", false, 0, 0, 1080, 2200, at(node("TextView", "Settings", "title"), 40, 100, 600, 80))
	for i, l := range []string{"Push notices", "Letters", "Location", "Dark look", "Fingerprint", "Receipts by mail", "Save data"} {
		y := 220 + i*160
		sw := at(node("Switch", "", "switch_widget"), 900, y+40, 140, 80)
		sw.Checked = i == 0 && push
		page.Children = append(page.Children, box("row", true, 0, y, 1080, 160, box("texts", false, 40, y, 800, 160, at(node("TextView", l, "android_title"), 40, y+20, 800, 60), at(node("TextView", "Change it whenever you like", "android_summary"), 40, y+90, 800, 50)), box("widget_frame", false, 880, y, 200, 160, sw)))
	}
	return screen(shopApp, "Settings", box("root", false, 0, 0, 1080, 2400, page, tabs(4)))
}

func TestAWholeScreenIsShortAndKeepsWhatAnAgentActsOn(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		tree *agenttools.UINode
		max  int
		want []string
	}{
		{"home", shopHome(0, 1), 2000, []string{
			`button "Search in Greenleaf" id=search_bar @540,160`,
			`button "Oat milk number 0, 1 litre" "1.49 EUR" "-20%" @270,525`,
			`button "Add to favourites" checked @480,370`,
			`button "Home" id=tab_home checked @108,2300`,
		}},
		{"coupons", shopCoupons(), 2000, []string{`text "My coupons" id=title @340,140`, `button "5% off coffee and cake" "Valid until 1 January" @540,365`, `button "Activate" @965,365`}},
		{"settings", shopSettings(true), 1000, []string{`button "Push notices" "Change it whenever you like" switch checked @540,300`, `button "Letters" "Change it whenever you like" switch @540,460`}},
	} {
		c0 := &Cursor{shapes: map[string]string{}}
		out := c0.Report(Input{Tree: c.tree, Text: true}, Full)
		t.Logf("%s: %d nodes, %d bytes", c.name, count(*c.tree), len(out))
		if n := count(*c.tree); n < 50 || n > 150 {
			t.Errorf("%s: %d nodes are not a real screen", c.name, n)
		}
		for _, w := range c.want {
			if !strings.Contains(out, w+"\n") {
				t.Errorf("%s: %q missing", c.name, w)
			}
		}
		if len(out) > c.max || strings.Contains(out, "viewgroup") || strings.Contains(out, "image") {
			t.Errorf("%s: %d bytes\n%s", c.name, len(out), out)
		}
	}
}

func TestAScreenSeenBeforeIsToldByWhatChanged(t *testing.T) {
	t.Parallel()
	c := &Cursor{shapes: map[string]string{}}
	tell := func(tree *agenttools.UINode, want ...string) string {
		t.Helper()
		out := c.Report(Input{Tree: tree, Text: true}, Full)
		for _, w := range want {
			if !strings.Contains(out, w) {
				t.Errorf("%q missing:\n%s", w, out)
			}
		}
		return out
	}
	tell(shopHome(0, 0), "screen s1: ")
	tell(shopCoupons(), "screen s2: ")
	if out := tell(shopHome(0, 0), "screen s1, unchanged"); len(out) > 200 {
		t.Error(out)
	}
	out := tell(shopHome(0, 1), "screen s1 as you last saw it", `+ button "Add to favourites" checked @480,370`, `− button "Add to favourites"`, "device_ui_tree with full")
	if len(out) > 400 {
		t.Errorf("%d bytes\n%s", len(out), out)
	}
	tell(shopHome(0, 1), "screen s1, unchanged")
	tell(shopSettings(false), "screen s3: ")
	tell(shopSettings(true), "screen s3 as", `+ button "Push notices" "Change it whenever you like" switch checked`)
	tell(shopHome(30, 1), "screen s4: ")
	for i := range 40 {
		if out = tell(shopSettings(i%2 == 0)); strings.Contains(out, ": what has a text") {
			break
		}
	}
	if !strings.Contains(out, ": what has a text") {
		t.Error("changes upon changes never end in a whole screen")
	}
	c.Report(Input{Tree: shopCoupons(), Text: true, Display: 2}, Full)
	if out := c.Report(Input{Tree: shopCoupons(), Text: true, Display: 3}, Full); !strings.Contains(out, ": what has a text") {
		t.Error("the screen of one display stands for another's", out)
	}
}

func TestPlacesWithoutTextKeepTheIDs(t *testing.T) {
	t.Parallel()
	out := strings.Join(Places(*shopCoupons(), false), "\n")
	if strings.Contains(out, "coffee") || !strings.Contains(out, "text id=title") || !strings.Contains(out, "button @965,365") {
		t.Error(out)
	}
}

func TestAScreenKeepsWhatAnAgentMustSee(t *testing.T) {
	t.Parallel()
	el := func(role, text string, y int) agenttools.UINode {
		return at(agenttools.UINode{Class: "android.view.View", Role: role, Text: text, Enabled: true}, 0, y, 100, 20)
	}
	pay := el("button", "Pay", 100)
	pay.Enabled = false
	filled := el("textbox", "Kim", 200)
	filled.Name, filled.Focused = "First name", true
	empty := el("textbox", "", 300)
	empty.Name = "Last name"
	card := box("", true, 0, 400, 100, 20, el("text", "Coffee", 400), el("text", "5.00", 400), el("text", "1 piece", 400))
	card.Text = "Coffee for 15.00"
	tab := el("text", "Offers", 500)
	tab.Clickable, tab.Selected = true, true
	below := el("text", "Terms", 600)
	below.Hidden = true
	scrolled := el("text", "More", 700)
	scrolled.Bounds[3] = scrolled.Bounds[1]
	long := strings.Repeat("If you go on, all points are lost. ", 4)
	home := screen(shopApp, "Greenleaf", pay, filled, empty, card, tab, below, scrolled, el("progressbar", "", 800))
	dialog := agenttools.UINode{Class: "window", Package: shopApp, Text: "Warning", Children: []agenttools.UINode{el("text", long, 900), el("text", strings.Repeat("x", 300), 950), el("button", "Delete", 1000)}}
	home.Children = append([]agenttools.UINode{dialog}, home.Children...)
	out := "\n" + strings.Join(Places(*home, true), "\n") + "\n"
	for _, want := range []string{
		`text "` + strings.TrimSpace(long) + `" @50,910`, strings.Repeat("x", 200) + `…" @`, `button "Delete" @50,1010`,
		"other window " + shopApp + ` "Greenleaf" @`,
		`button "Pay" disabled @50,110`, `textbox "Kim" "First name" focused @50,210`, `textbox "Last name" @50,310`,
		`button "Coffee for 15.00" "5.00" "1 piece" @50,410`, `"Offers" selected @50,510`, `text "Terms" off screen`, `text "More" off screen`, `progressbar @50,810`,
	} {
		if !strings.Contains(out, want+"\n") && !strings.HasSuffix(want, "@") || !strings.Contains(out, want) {
			t.Errorf("%q missing:\n%s", want, out)
		}
	}
}

func TestOneOfSeveralAlikeIsNamedByItsPlace(t *testing.T) {
	t.Parallel()
	add := func(y int) string { return fmt.Sprintf(`button "Add" @50,%d`, y) }
	got := strings.Join(changed([]string{add(1), add(2), add(3), `text "Total" @1,1`, `text "Old" @2,2`}, []string{add(1), add(4), `text "Total" @1,9`}), "\n")
	want := "~ " + add(4) + " (was @50,2)\n~ text \"Total\" @1,9\n− " + add(3) + "\n− text \"Old\""
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}
