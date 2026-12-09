package live

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"
)

func TestHub(t *testing.T) {
	h := NewHub[int]()
	var mu sync.Mutex
	var first, last []int
	h.OnFirst = func(k int) { mu.Lock(); first = append(first, k); mu.Unlock() }
	h.OnLast = func(k int) { mu.Lock(); last = append(last, k); mu.Unlock() }

	a, cancelA := h.Subscribe(1, 2)
	b, cancelB := h.Subscribe(2)
	if !slices.Equal(first, []int{1, 2}) {
		t.Errorf("OnFirst = %v", first)
	}
	h.Notify(2)
	h.Notify(2) // 合併
	h.Notify(3) // 沒有訂閱者
	for name, ch := range map[string]<-chan struct{}{"a": a, "b": b} {
		select {
		case <-ch:
		default:
			t.Errorf("%s not signalled", name)
		}
		select {
		case <-ch:
			t.Errorf("%s signalled twice", name)
		default:
		}
	}
	h.Notify(1)
	select {
	case <-b:
		t.Error("b signalled for key 1")
	default:
	}
	<-a

	cancelA()
	cancelA() // 可重複呼叫
	if !slices.Equal(last, []int{1}) {
		t.Errorf("OnLast after a = %v", last)
	}
	h.NotifyAll()
	<-b
	cancelB()
	if !slices.Equal(last, []int{1, 2}) || len(h.Keys()) != 0 {
		t.Errorf("OnLast = %v, keys = %v", last, h.Keys())
	}
}

func TestWatch(t *testing.T) {
	sig := make(chan struct{}, 1)
	vals := []int{1, 1, 2}
	var calls int
	var sent []int
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error)
	go func() {
		done <- Watch(ctx, WatchConfig{}, sig,
			func(context.Context) (int, error) { v := vals[min(calls, len(vals)-1)]; calls++; return v, nil },
			func(v int) error {
				sent = append(sent, v)
				if len(sent) == 2 {
					cancel()
				}
				return nil
			})
	}()
	sig <- struct{}{} // 1：未改變，不送
	sig <- struct{}{} // 2：送出
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(sent, []int{1, 2}) {
		t.Errorf("sent = %v", sent)
	}
}

func TestWatchMaxDurationAndErrors(t *testing.T) {
	start := time.Now()
	err := Watch(context.Background(), WatchConfig{MaxDuration: 50 * time.Millisecond}, nil,
		func(context.Context) (int, error) { return 0, nil }, func(int) error { return nil })
	if err != nil || time.Since(start) > time.Second {
		t.Errorf("max duration: err=%v after %v", err, time.Since(start))
	}
	// 之後的失敗不結束串流
	sig := make(chan struct{}, 1)
	calls := 0
	var sent []int
	ctx, cancel := context.WithCancel(context.Background())
	go func() { sig <- struct{}{}; sig <- struct{}{} }()
	err = Watch(ctx, WatchConfig{}, sig,
		func(context.Context) (int, error) {
			calls++
			switch calls {
			case 2:
				return 0, errors.New("transient")
			case 3:
				cancel()
				return 7, nil
			}
			return 1, nil
		},
		func(v int) error { sent = append(sent, v); return nil })
	if err != nil || !slices.Equal(sent, []int{1}) || calls != 3 {
		t.Errorf("transient: err=%v sent=%v calls=%d", err, sent, calls)
	}

	boom := errors.New("boom")
	if err := Watch(context.Background(), WatchConfig{}, nil,
		func(context.Context) (int, error) { return 0, boom }, func(int) error { return nil }); !errors.Is(err, boom) {
		t.Errorf("compute error = %v", err)
	}
}
