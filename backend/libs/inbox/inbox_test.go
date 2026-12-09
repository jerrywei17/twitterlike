package inbox

import (
	"context"
	"errors"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/jerrywei17/twitterlike/backend/libs/testutil/pgtest"
)

var schema = fstest.MapFS{"00001_init.sql": {Data: []byte(`
-- +goose Up
CREATE TABLE processed_events (
    consumer     TEXT        NOT NULL,
    event_id     BIGINT      NOT NULL,
    processed_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (consumer, event_id)
);
CREATE TABLE effects (n INT);
`)}}

func TestProcess(t *testing.T) {
	pool := pgtest.New(t, schema)
	ctx := context.Background()
	effect := func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO effects VALUES (1)`)
		return err
	}
	count := func() int {
		var n int
		_ = pool.QueryRow(ctx, `SELECT count(*) FROM effects`).Scan(&n)
		return n
	}

	ran, err := Process(ctx, pool, "c1", 100, effect)
	if err != nil || !ran {
		t.Fatalf("first: ran=%v err=%v", ran, err)
	}
	ran, err = Process(ctx, pool, "c1", 100, effect)
	if err != nil || ran {
		t.Fatalf("duplicate: ran=%v err=%v", ran, err)
	}
	if count() != 1 {
		t.Fatalf("effects = %d, want 1", count())
	}

	// 不同 consumer 各自處理同一個事件
	if ran, _ := Process(ctx, pool, "c2", 100, effect); !ran {
		t.Fatal("other consumer skipped")
	}

	// fn 失敗：不記錄，下次會重試
	boom := errors.New("boom")
	if _, err := Process(ctx, pool, "c1", 200, func(pgx.Tx) error { return boom }); !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
	if ran, err := Process(ctx, pool, "c1", 200, effect); err != nil || !ran {
		t.Fatalf("retry after failure: ran=%v err=%v", ran, err)
	}

	if _, err := pool.Exec(ctx, `UPDATE processed_events SET processed_at = now() - interval '10 days' WHERE event_id = 100`); err != nil {
		t.Fatal(err)
	}
	n, err := Cleanup(ctx, pool, 7*24*time.Hour)
	if err != nil || n != 2 {
		t.Fatalf("cleanup = %d, %v; want 2", n, err)
	}
}
