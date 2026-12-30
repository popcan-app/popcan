package sources

import (
	"fmt"
	"math/rand/v2"
	"runtime/metrics"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// BenchmarkALargeSource reads 1,900 packs of 250 MiB together, then one change, then one pack. peak-MiB is the most
// memory the Go runtime held from the system for its heap and stacks at any moment.
func BenchmarkALargeSource(b *testing.B) {
	root := b.TempDir()
	r := newRepo(b, root, "packs.git")
	rng := rand.New(rand.NewPCG(3, 4))
	words := strings.Fields("button order list basket total screen open close text label node bounds click name price store user open when")
	take := func(size int) string {
		var s strings.Builder
		for s.Len() < size {
			_, _ = fmt.Fprintf(&s, `{"kind":"call","name":"screen.%s","text":"%x","result":%d},`+"\n", words[rng.IntN(len(words))], rng.Uint32(), rng.IntN(1000))
		}
		return s.String()
	}
	for i := range 1900 {
		id := fmt.Sprintf("pack-%04d", i)
		a := take(44 << 10)
		r.write(pack(id, 1, "takes/a/one.1.json", a, "takes/a/one.2.json", a[:len(a)/2]+take(22<<10), "takes/a/two.1.json", take(44<<10)))
	}
	r.commit(nil)
	w := overHTTPS(b, root)
	for b.Loop() {
		var peak atomic.Uint64
		stop := make(chan struct{})
		done := make(chan struct{})
		go func() {
			defer close(done)
			m := []metrics.Sample{{Name: "/memory/classes/total:bytes"}, {Name: "/memory/classes/heap/released:bytes"}, {Name: "/memory/classes/heap/objects:bytes"}}
			for {
				metrics.Read(m)
				peak.Store(max(peak.Load(), m[0].Value.Uint64()-m[1].Value.Uint64()))
				select {
				case <-stop:
					return
				case <-time.After(2 * time.Millisecond):
				}
			}
		}()
		e := newBench(b, trusting(w))
		start := time.Now()
		s := e.addWeb(b, w, "packs.git")
		first := time.Since(start)
		if s.Packs != 1900 {
			b.Fatal(s.Packs)
		}
		r.commit(pack("pack-0001", int(time.Now().UnixNano()>>20)))
		start = time.Now()
		if s = e.look(b, s.ID); s.Error != "" {
			b.Fatal(s.Error)
		}
		second := time.Since(start)
		start = time.Now()
		if _, err := e.Pack(b.Context(), s.ID, "pack-1000"); err != nil {
			b.Fatal(err)
		}
		one := time.Since(start)
		close(stop)
		<-done
		b.ReportMetric(float64(peak.Load())/(1<<20), "peak-MiB")
		b.ReportMetric(first.Seconds(), "first-s")
		b.ReportMetric(second.Seconds(), "change-s")
		b.ReportMetric(float64(one.Milliseconds()), "pack-ms")
	}
}
