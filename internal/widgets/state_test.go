package widgets

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/popcan-app/popcan/internal/widgetdef"
)

func count(v float64) widgetdef.Blocks {
	return widgetdef.Blocks{&widgetdef.Counter{ID: "c", Label: "Cups", Value: v}}
}

func value(st state, maker float64) float64 {
	return st.with(count(maker), true)[0].(*widgetdef.Counter).Value
}

func press(st *state, maker, from, to float64, tap string, at int64) {
	st.set(change{Cell: "counter:c", Before: numText(from), After: numText(to), Count: true}, numText(maker), false, tap, at)
}

func TestMakerAndOwnerMeet(t *testing.T) {
	two := func() state {
		st := state{}
		press(&st, 2, 2, 3, "t1", 10)
		press(&st, 2, 3, 4, "t2", 11)
		return st
	}
	for _, c := range []struct {
		name  string
		write float64
		at    int64
		want  float64
	}{
		{"the maker repeats what it knew", 2, 12, 4},
		{"the maker has heard of everything", 4, 12, 4},
		{"the maker is one tap behind", 3, 12, 4},
		{"an old value long after is a new word", 3, 11 + 121, 3},
		{"the maker says something else", 9, 12, 9},
	} {
		if got := value(two().after(count(c.write), c.at), c.write); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
	st := two().after(count(4), 12)
	if got := value(st.after(count(2), 13), 2); got != 2 {
		t.Error("a settled value came back", got)
	}
}

func TestTwoItemsNeverShareACell(t *testing.T) {
	bs := widgetdef.Blocks{
		&widgetdef.Checklist{ID: "a#b", Items: []widgetdef.CheckItem{{ID: "c", Title: "One"}}},
		&widgetdef.Checklist{ID: "a", Items: []widgetdef.CheckItem{{ID: "b#c", Title: "Two"}}},
	}
	if got := written(bs); len(got) != 2 {
		t.Fatal("a tick shows on another list", got)
	}
}

func TestStateIsBounded(t *testing.T) {
	st := state{}
	for i := range 500 {
		press(&st, 0, float64(i), float64(i+1), fmt.Sprint("tap_", i), int64(i))
		st.answer(WidgetAnswer{Text: "x"})
	}
	c := st.Cells["counter:c"]
	if len(c.Past) != maxPast || len(c.Open) != maxOpen || len(st.Answers) != maxAnswers || len(st.Cells) != 1 {
		t.Fatalf("%+v", st)
	}
	if left := st.after(widgetdef.Blocks{}, 600); len(left.Cells) != 0 {
		t.Fatal("values of blocks that are gone stay", left.Cells)
	}
}

func TestOnlySoManyPanelsListen(t *testing.T) {
	var b bell
	var leave func()
	for range maxListeners {
		_, l, ok := b.listen()
		if !ok {
			t.Fatal("refused too early")
		}
		leave = l
	}
	if _, _, ok := b.listen(); ok {
		t.Fatal("no end of listeners")
	}
	leave()
	leave()
	c, _, ok := b.listen()
	if !ok {
		t.Fatal("a place is not given back")
	}
	for range 3 {
		b.ring()
	}
	<-c
	select {
	case <-c:
		t.Fatal("changes pile up")
	default:
	}
}

func FuzzState(f *testing.F) {
	st := state{}
	press(&st, 2, 2, 3, "t1", 10)
	f.Add(st.encode(), 3.0, int64(12), "t1")
	f.Add(`{"cells":{"counter:c":{"v":"NaN","b":"2","u":"1e999","p":[{}],"o":["",""]}}}`, 2.0, int64(0), "")
	f.Add(`{"cells":null,"answers":[{}]}`, -1.0, int64(-5), "x")
	f.Fuzz(func(t *testing.T, raw string, maker float64, at int64, tap string) {
		if _, ok := numOf(numText(maker)); !ok {
			return
		}
		st := readState(raw).after(count(maker), at)
		if len(st.Cells) > 1 {
			t.Fatal(st.Cells)
		}
		got := st.with(count(maker), true)[0].(*widgetdef.Counter)
		if _, ok := numOf(numText(got.Value)); !ok {
			t.Fatal(got.Value)
		}
		if _, err := json.Marshal(got); err != nil {
			t.Fatal(err)
		}
		st.takeBack(change{Cell: "counter:c", Before: "1", After: "2", Count: true}, tap)
		if back := readState(st.encode()); len(back.Cells) != len(st.Cells) {
			t.Fatal(back, st)
		}
	})
}
