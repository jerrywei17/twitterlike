package service

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"google.golang.org/protobuf/proto"

	eventsv1 "github.com/twitterlike/backend/gen/twitterlike/events/v1"
	"github.com/twitterlike/backend/libs/idgen"
	"github.com/twitterlike/backend/libs/testutil/pgtest"
	"github.com/twitterlike/backend/services/tweet/internal/store"
	"github.com/twitterlike/backend/services/tweet/migrations"
)

func TestValidateText(t *testing.T) {
	tests := []struct {
		name string
		text string
		ok   bool
	}{
		{"normal", "hello", true},
		{"cjk at limit", strings.Repeat("字", MaxTextLen), true},
		{"empty", "", false},
		{"whitespace only", " \n\t", false},
		{"too long", strings.Repeat("a", MaxTextLen+1), false},
		{"invalid utf8", "\xff", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateText(tt.text)
			if tt.ok && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !tt.ok && !errors.Is(err, ErrInvalidArgument) {
				t.Fatalf("err = %v, want ErrInvalidArgument", err)
			}
		})
	}
}

func TestServiceIntegration(t *testing.T) {
	pool := pgtest.New(t, migrations.FS)
	ids, _ := idgen.New(1)
	svc := New(pool, ids)
	ctx := context.Background()

	created, err := svc.Create(ctx, 42, "第一則貼文")
	if err != nil {
		t.Fatal(err)
	}

	t.Run("get returns created tweet", func(t *testing.T) {
		got, err := svc.Get(ctx, created.ID)
		if err != nil {
			t.Fatal(err)
		}
		if diff := cmp.Diff(created, got); diff != "" {
			t.Errorf("mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("get missing", func(t *testing.T) {
		if _, err := svc.Get(ctx, 1); !errors.Is(err, ErrNotFound) {
			t.Fatalf("err = %v, want ErrNotFound", err)
		}
	})

	t.Run("outbox has event in same tx", func(t *testing.T) {
		var topic, eventType string
		var payload []byte
		err := pool.QueryRow(ctx, `SELECT topic, event_type, payload FROM outbox WHERE published_at IS NULL`).Scan(&topic, &eventType, &payload)
		if err != nil {
			t.Fatal(err)
		}
		if topic != TopicTweetEvents || eventType != "twitterlike.events.v1.TweetCreated" {
			t.Errorf("topic = %q, event_type = %q", topic, eventType)
		}
		var ev eventsv1.TweetCreated
		if err := proto.Unmarshal(payload, &ev); err != nil {
			t.Fatal(err)
		}
		if ev.GetTweetId() != created.ID || ev.GetAuthorId() != 42 {
			t.Errorf("event = %v", &ev)
		}
	})

	t.Run("batch get keeps request order and drops missing/duplicates", func(t *testing.T) {
		second, err := svc.Create(ctx, 7, "second")
		if err != nil {
			t.Fatal(err)
		}
		got, err := svc.BatchGet(ctx, []int64{second.ID, 1, created.ID, second.ID})
		if err != nil {
			t.Fatal(err)
		}
		if diff := cmp.Diff([]store.Tweet{second, created}, got); diff != "" {
			t.Errorf("mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("batch get too many", func(t *testing.T) {
		_, err := svc.BatchGet(ctx, make([]int64, MaxBatchSize+1))
		if !errors.Is(err, ErrInvalidArgument) {
			t.Fatalf("err = %v, want ErrInvalidArgument", err)
		}
	})

	t.Run("invalid text writes nothing", func(t *testing.T) {
		if _, err := svc.Create(ctx, 42, ""); !errors.Is(err, ErrInvalidArgument) {
			t.Fatalf("err = %v", err)
		}
		var n int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM tweets`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 2 {
			t.Errorf("tweets count = %d, want 2", n)
		}
	})
}
