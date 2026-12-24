package traffic

import (
	"bytes"
	"strconv"
	"strings"
	"testing"
)

func heldBytes(r *Ring) int {
	n := 0
	for _, f := range r.buf {
		n += cap(f.ReqBody) + cap(f.RespBody) + len(f.URL)
		for _, h := range []map[string]string{f.ReqHead, f.RespHead} {
			for k, v := range h {
				n += len(k) + len(v)
			}
		}
	}
	return n
}

func TestTheRingIsCappedByBytes(t *testing.T) {
	big := make([]byte, BodyCap, 2*BodyCap)
	for name, f := range map[string]Flow{
		"bodies":  {ReqBody: big, RespBody: big},
		"headers": {RespHead: map[string]string{"X-Big": strings.Repeat("h", 60<<10)}, URL: "https://a.example/" + strings.Repeat("u", 60<<10)},
	} {
		t.Run(name, func(t *testing.T) {
			r := NewRing(RingSize)
			for range RingSize {
				r.Add(f)
			}
			got := heldBytes(r)
			t.Logf("%d flows hold %d MiB", len(r.buf), got>>20)
			if got > RingBytes {
				t.Errorf("%d flows hold %d MiB", len(r.buf), got>>20)
			}
			if newest := r.List(FlowFilter{Limit: 1}); len(newest) != 1 || newest[0].ID != RingSize {
				t.Error("the newest flow is not kept")
			}
			r.Clear()
			for i := range RingSize {
				r.Add(Flow{Host: strconv.Itoa(i)})
			}
			if n := len(r.buf); n != RingSize {
				t.Errorf("%d small flows are kept after big ones were cleared", n)
			}
		})
	}
}

func TestSmallFlowsStayBesideBigOnes(t *testing.T) {
	r := NewRing(RingSize)
	for i := range 100 {
		r.Add(Flow{Host: "small.example", RespBody: bytes.Repeat([]byte{'a'}, 1+i)})
	}
	for range 20 {
		r.Add(Flow{Host: "big.example", RespBody: make([]byte, BodyCap)})
	}
	if n := len(r.buf); n != 120 {
		t.Errorf("%d flows, want 120", n)
	}
}

func TestManySmallHeadersAreWeighedWithTheirMap(t *testing.T) {
	h := map[string]string{}
	for i := range 10000 {
		h[strconv.Itoa(i)] = ""
	}
	r := NewRing(RingSize)
	for range RingSize {
		r.Add(Flow{RespHead: h})
	}
	if n, most := len(r.buf), RingBytes/(len(h)*32); n > most {
		t.Errorf("%d flows with %d headers each are kept, at most %d fit", n, len(h), most)
	}
}

func BenchmarkRingAdd(b *testing.B) {
	r := NewRing(RingSize)
	f := Flow{Host: "a.example", RespBody: make([]byte, 4<<10)}
	b.ReportAllocs()
	for b.Loop() {
		r.Add(f)
	}
}
