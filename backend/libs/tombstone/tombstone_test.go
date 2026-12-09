package tombstone

import (
	"context"
	"errors"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/jerrywei17/twitterlike/backend/libs/testutil/pgtest"
)

var schema = fstest.MapFS{"00001_init.sql": {Data: []byte(`-- +goose Up
CREATE TABLE deleted_users (user_id BIGINT PRIMARY KEY, deleted_at TIMESTAMPTZ NOT NULL DEFAULT now());
CREATE TABLE items (user_id BIGINT NOT NULL);
-- +goose Down
DROP TABLE items;
DROP TABLE deleted_users;
`)}}

func TestBuryWaitsForInFlightWrites(t *testing.T) {
	pool := pgtest.New(t, schema)
	ctx := context.Background()

	// 進行中的寫入（已通過 Guard、尚未 commit）
	writer, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Rollback(ctx) //nolint:errcheck // 失敗時釋放連線，否則 pool.Close 會卡住
	if err := Guard(ctx, writer, 1, 2); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Exec(ctx, `INSERT INTO items VALUES (1)`); err != nil {
		t.Fatal(err)
	}

	buried := make(chan error, 1)
	go func() {
		buried <- pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { return Bury(ctx, tx, 1) })
	}()
	select {
	case err := <-buried:
		t.Fatalf("Bury did not wait for the in-flight write: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	if err := writer.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-buried; err != nil {
		t.Fatal(err)
	}

	// 墓碑之後的寫入被拒絕；其他使用者不受影響
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { return Guard(ctx, tx, 2, 1) })
	if !errors.Is(err, ErrUserDeleted) {
		t.Errorf("Guard after Bury: err = %v", err)
	}
	if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { return Guard(ctx, tx, 2) }); err != nil {
		t.Errorf("other user: %v", err)
	}
	if d, _ := IsDeleted(ctx, pool, 1); !d {
		t.Error("IsDeleted = false")
	}
	// 冪等
	if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { return Bury(ctx, tx, 1) }); err != nil {
		t.Error(err)
	}
}
