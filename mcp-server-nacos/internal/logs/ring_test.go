package logs

import (
	"fmt"
	"testing"
)

func TestRingCapacityAndOrder(t *testing.T) {
	r := NewRing(200)
	var seen []Entry
	r.OnAdd(func(e Entry) { seen = append(seen, e) })

	for i := 1; i <= 250; i++ {
		r.Add(Entry{
			Connection: "db1",
			Tool:       "query",
			ElapsedMs:  int64(i),
			Success:    true,
			Summary:    fmt.Sprintf("call-%d", i),
		})
	}
	list := r.List()
	if len(list) != 200 {
		t.Fatalf("expected 200 entries, got %d", len(list))
	}
	if list[0].Summary != "call-250" || list[199].Summary != "call-51" {
		t.Fatalf("unexpected order: first=%q last=%q", list[0].Summary, list[199].Summary)
	}
	if len(seen) != 250 {
		t.Fatalf("expected 250 callback invocations, got %d", len(seen))
	}

	r.Clear()
	if len(r.List()) != 0 {
		t.Fatalf("expected empty ring after Clear")
	}
}
