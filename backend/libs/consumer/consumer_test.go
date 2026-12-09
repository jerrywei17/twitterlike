package consumer

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
)

func TestParse(t *testing.T) {
	good := &kgo.Record{Topic: "t", Value: []byte("p"), Headers: []kgo.RecordHeader{
		{Key: "event-id", Value: []byte("42")}, {Key: "event-type", Value: []byte("x.Y")},
	}}
	e, err := parse(good)
	if err != nil || e.ID != 42 || e.Type != "x.Y" || string(e.Payload) != "p" {
		t.Fatalf("parse = %+v, %v", e, err)
	}
	for name, hs := range map[string][]kgo.RecordHeader{
		"no headers": nil,
		"bad id":     {{Key: "event-id", Value: []byte("abc")}, {Key: "event-type", Value: []byte("x.Y")}},
		"no type":    {{Key: "event-id", Value: []byte("1")}},
	} {
		if _, err := parse(&kgo.Record{Headers: hs}); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}

func TestRetry(t *testing.T) {
	ctx := context.Background()
	noop := func(error, int, time.Duration) {}

	calls := 0
	err := retry(ctx, time.Millisecond, 4*time.Millisecond, func() error {
		calls++
		if calls < 4 {
			return errors.New("transient")
		}
		return nil
	}, noop, func(error) { t.Fatal("unexpected skip") })
	if err != nil || calls != 4 {
		t.Fatalf("transient: calls=%d err=%v", calls, err)
	}

	skipped := false
	calls = 0
	err = retry(ctx, time.Millisecond, time.Millisecond, func() error {
		calls++
		return Permanent(errors.New("bad payload"))
	}, noop, func(error) { skipped = true })
	if err != nil || calls != 1 || !skipped {
		t.Fatalf("permanent: calls=%d skipped=%v err=%v", calls, skipped, err)
	}

	cctx, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
	defer cancel()
	err = retry(cctx, time.Millisecond, 2*time.Millisecond, func() error { return errors.New("down") }, noop, func(error) {})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("cancel: err = %v", err)
	}
}
