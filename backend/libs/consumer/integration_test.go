package consumer

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/jerrywei17/twitterlike/backend/libs/kafkax"
	"github.com/jerrywei17/twitterlike/backend/libs/outbox"
	"github.com/jerrywei17/twitterlike/backend/libs/testutil/kafkatest"
)

// 對真 Kafka：消費、暫時性錯誤重試、略過無法處理的事件、提交 offset、關閉不會卡住、重啟後不重複消費。
func TestConsumerWithKafka(t *testing.T) {
	broker := kafkatest.New(t)
	kcfg := kafkax.Config{Brokers: []string{broker}, AutoCreateTopics: true}
	ctx := context.Background()
	const topic = "test.events.v1"

	prod, err := kafkax.NewClient(ctx, kcfg, "test-producer")
	if err != nil {
		t.Fatal(err)
	}
	defer prod.Close()
	produce := func(id int, typ string, headers bool) {
		r := &kgo.Record{Topic: topic, Key: []byte("k"), Value: []byte(strconv.Itoa(id))}
		if headers {
			r.Headers = []kgo.RecordHeader{
				{Key: outbox.HeaderEventID, Value: []byte(strconv.Itoa(id))},
				{Key: outbox.HeaderEventType, Value: []byte(typ)},
			}
		}
		if err := prod.ProduceSync(ctx, r).FirstErr(); err != nil {
			t.Fatal(err)
		}
	}

	var (
		mu       sync.Mutex
		got      []int64
		failOnce atomic.Bool
	)
	failOnce.Store(true)
	handlers := map[string]Handler{
		"t.A": func(_ context.Context, e Event) error {
			if e.ID == 2 && failOnce.CompareAndSwap(true, false) {
				return errors.New("transient")
			}
			mu.Lock()
			got = append(got, e.ID)
			mu.Unlock()
			return nil
		},
		"t.Bad": func(context.Context, Event) error { return Permanent(errors.New("cannot decode")) },
	}
	start := func() (*Consumer, context.CancelFunc, chan error) {
		c, err := New(ctx, kcfg, "test-consumer", Config{
			Group: "g1", Topics: []string{topic}, Handlers: handlers, MinBackoff: 10 * time.Millisecond,
		})
		if err != nil {
			t.Fatal(err)
		}
		rctx, cancel := context.WithCancel(ctx)
		done := make(chan error, 1)
		go func() { done <- c.Run(rctx) }()
		return c, cancel, done
	}
	waitFor := func(n int) {
		t.Helper()
		deadline := time.Now().Add(30 * time.Second)
		for time.Now().Before(deadline) {
			mu.Lock()
			l := len(got)
			mu.Unlock()
			if l >= n {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %d events, got %v", n, got)
	}
	stop := func(c *Consumer, cancel context.CancelFunc, done chan error) {
		t.Helper()
		cancel()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		closed := make(chan struct{})
		go func() { c.Close(); close(closed) }()
		select {
		case <-closed:
		case <-time.After(15 * time.Second):
			t.Fatal("Close hung")
		}
	}

	produce(1, "t.A", true)
	produce(2, "t.A", true)       // 第一次失敗，重試後成功
	produce(3, "t.Bad", true)     // permanent：略過
	produce(4, "t.Unknown", true) // 未註冊類型：略過
	produce(5, "", false)         // 沒有 headers：略過
	produce(6, "t.A", true)

	c, cancel, done := start()
	waitFor(3)
	time.Sleep(500 * time.Millisecond) // 讓 offset 提交
	stop(c, cancel, done)

	mu.Lock()
	if len(got) != 3 || got[0] != 1 || got[1] != 2 || got[2] != 6 {
		t.Fatalf("got %v, want [1 2 6] in order", got)
	}
	got = nil
	mu.Unlock()

	// 重新啟動：已提交的不重送，只收到新的
	produce(7, "t.A", true)
	c, cancel, done = start()
	waitFor(1)
	time.Sleep(500 * time.Millisecond)
	stop(c, cancel, done)
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 1 || got[0] != 7 {
		t.Fatalf("after restart got %v, want [7]", got)
	}
}
