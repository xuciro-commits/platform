package host

import (
	"fmt"
	build "platformserver/services/resources/authoring"
	"strconv"
	"sync"
	"testing"
)

func BenchmarkBuildSubmit(b *testing.B) {
	t := newInvariantTenant(b, "bench")
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		id := "folder" + strconv.Itoa(i)
		t.accept(b, build.FolderType+".create", build.FolderType, id, map[string]any{"name": id, "project": t.project})
	}
}

func BenchmarkIndependentWriteBurst(b *testing.B) {
	for _, workers := range []int{1, 16, 64} {
		b.Run(fmt.Sprint(workers), func(b *testing.B) {
			live := newInvariantTenant(b, "bench-independent")
			const typ = "invariantproject.item"
			live.accept(b, "build.object.create", build.ObjectType, "ITEM", invariantObject("item", "Item"))
			live.accept(b, "build.object.publish", build.ObjectType, "ITEM", nil)
			ids := make([]string, workers)
			for i := range ids {
				ids[i] = fmt.Sprintf("I%d", i)
				live.accept(b, typ+".create", typ, ids[i], map[string]any{"note": "initial"})
			}
			m := live.member(b)
			b.ReportAllocs()
			writes := 0
			for b.Loop() {
				var wg sync.WaitGroup
				for _, id := range ids {
					wg.Add(1)
					go func() {
						defer wg.Done()
						_, err := live.Submit(m, live.submission(typ+".edit", typ, id, map[string]any{"note": "edited"}), invariantClock)
						if err != nil {
							b.Error(err)
						}
					}()
				}
				wg.Wait()
				writes += workers
			}
			b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(writes), "ns/write")
		})
	}
}
