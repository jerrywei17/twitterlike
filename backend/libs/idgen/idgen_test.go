package idgen

import (
	"sync"
	"testing"
	"time"
)

func TestNextIsUniqueAndIncreasing(t *testing.T) {
	g, err := New(7)
	if err != nil {
		t.Fatal(err)
	}
	var prev int64
	for i := range 100_000 {
		id, err := g.Next()
		if err != nil {
			t.Fatal(err)
		}
		if id <= prev {
			t.Fatalf("id %d at %d not greater than previous %d", id, i, prev)
		}
		prev = id
	}
}

func TestNextConcurrent(t *testing.T) {
	g, _ := New(1)
	const workers, per = 8, 5_000
	ids := make(chan int64, workers*per)
	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			for range per {
				id, err := g.Next()
				if err != nil {
					t.Error(err)
					return
				}
				ids <- id
			}
		})
	}
	wg.Wait()
	close(ids)
	seen := make(map[int64]bool, workers*per)
	for id := range ids {
		if seen[id] {
			t.Fatalf("duplicate id %d", id)
		}
		seen[id] = true
	}
}

func TestTimeRoundTrip(t *testing.T) {
	fixed := time.Date(2027, 3, 4, 5, 6, 7, 8_000_000, time.UTC)
	g, _ := New(MaxNode)
	g.now = func() time.Time { return fixed }
	id, err := g.Next()
	if err != nil {
		t.Fatal(err)
	}
	if got := Time(id); !got.Equal(fixed) {
		t.Fatalf("Time(id) = %v, want %v", got, fixed)
	}
	if lo, hi := MinID(fixed), MinID(fixed.Add(time.Millisecond)); id < lo || id >= hi {
		t.Fatalf("id %d not in [MinID(t), MinID(t+1ms)) = [%d, %d)", id, lo, hi)
	}
	if got := MinID(Epoch.Add(-time.Hour)); got != 0 {
		t.Fatalf("MinID before epoch = %d", got)
	}
}

func TestClockBackwards(t *testing.T) {
	now := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	g, _ := New(0)
	g.now = func() time.Time { return now }
	if _, err := g.Next(); err != nil {
		t.Fatal(err)
	}
	now = now.Add(-time.Second)
	if _, err := g.Next(); err != ErrClockBackwards {
		t.Fatalf("err = %v, want ErrClockBackwards", err)
	}
}

func TestNewRejectsBadNode(t *testing.T) {
	for _, n := range []int64{-1, MaxNode + 1} {
		if _, err := New(n); err == nil {
			t.Errorf("New(%d) succeeded, want error", n)
		}
	}
}
