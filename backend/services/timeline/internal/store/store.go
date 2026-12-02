// Package store 是 timeline 在 Redis 中的資料：每位使用者的首頁 timeline 與每位作者的近期貼文。
//
// 兩者都是只存貼文 ID 的 sorted set。Snowflake ID 超過 2^53，放進 float64 score 會失去精度，
// 因此所有成員 score 皆為 0，成員為 19 位數補零的 ID：字典序即時間順序，以 BYLEX 精確分頁。
package store

import (
	"context"
	"fmt"
	"slices"
	"strconv"

	"github.com/redis/go-redis/v9"
)

const (
	DefaultHomeCap = 800 // 首頁 timeline 保留則數
	DefaultUserCap = 200 // 作者近期貼文保留則數（追蹤時回填、大帳號讀取時合併）
)

type Store struct {
	rdb              redis.UniversalClient
	homeCap, userCap int64
}

func New(rdb redis.UniversalClient) *Store {
	return &Store{rdb: rdb, homeCap: DefaultHomeCap, userCap: DefaultUserCap}
}

// WithCaps 調整保留則數（測試用）。
func (s *Store) WithCaps(home, user int64) *Store {
	s.homeCap, s.userCap = home, user
	return s
}

func HomeKey(userID int64) string { return "tl:home:" + strconv.FormatInt(userID, 10) }
func UserKey(userID int64) string { return "tl:user:" + strconv.FormatInt(userID, 10) }

func member(id int64) string { return fmt.Sprintf("%019d", id) }

func addTrim(ctx context.Context, p redis.Pipeliner, key string, capacity int64, members ...string) {
	zs := make([]redis.Z, len(members))
	for i, m := range members {
		zs[i] = redis.Z{Member: m}
	}
	p.ZAdd(ctx, key, zs...)
	p.ZRemRangeByRank(ctx, key, 0, -(capacity + 1)) // 只留最新的 capacity 則
}

// AddTweet 把新貼文寫入作者的近期貼文與作者自己的首頁。
func (s *Store) AddTweet(ctx context.Context, authorID, tweetID int64) error {
	p := s.rdb.Pipeline()
	addTrim(ctx, p, UserKey(authorID), s.userCap, member(tweetID))
	addTrim(ctx, p, HomeKey(authorID), s.homeCap, member(tweetID))
	_, err := p.Exec(ctx)
	return err
}

// PushToHomes 把貼文推入多位使用者的首頁。
func (s *Store) PushToHomes(ctx context.Context, userIDs []int64, tweetID int64) error {
	if len(userIDs) == 0 {
		return nil
	}
	p := s.rdb.Pipeline()
	for _, u := range userIDs {
		addTrim(ctx, p, HomeKey(u), s.homeCap, member(tweetID))
	}
	_, err := p.Exec(ctx)
	return err
}

// Backfill 把 followee 最近 n 則貼文放進 follower 的首頁（剛追蹤時）。
func (s *Store) Backfill(ctx context.Context, followerID, followeeID int64, n int64) error {
	ms, err := s.rdb.ZRevRange(ctx, UserKey(followeeID), 0, n-1).Result()
	if err != nil || len(ms) == 0 {
		return err
	}
	p := s.rdb.Pipeline()
	addTrim(ctx, p, HomeKey(followerID), s.homeCap, ms...)
	_, err = p.Exec(ctx)
	return err
}

// RemoveAuthor 從 follower 的首頁移除 followee 的貼文（取消追蹤時）。
// 只能移除仍在 followee 近期貼文中的那些；更舊的會隨首頁上限自然淘汰。
func (s *Store) RemoveAuthor(ctx context.Context, followerID, followeeID int64) error {
	ms, err := s.rdb.ZRange(ctx, UserKey(followeeID), 0, -1).Result()
	if err != nil || len(ms) == 0 {
		return err
	}
	args := make([]any, len(ms))
	for i, m := range ms {
		args[i] = m
	}
	return s.rdb.ZRem(ctx, HomeKey(followerID), args...).Err()
}

// RemoveTweet 從作者的近期貼文與首頁移除已刪除的貼文。
// 追蹤者首頁中的副本不逐一移除（可能上萬筆），讀取時 hydrate 會略過。
func (s *Store) RemoveTweet(ctx context.Context, authorID, tweetID int64) error {
	p := s.rdb.Pipeline()
	p.ZRem(ctx, UserKey(authorID), member(tweetID))
	p.ZRem(ctx, HomeKey(authorID), member(tweetID))
	_, err := p.Exec(ctx)
	return err
}

// DeleteUser 刪除使用者的首頁與近期貼文。
func (s *Store) DeleteUser(ctx context.Context, userID int64) error {
	return s.rdb.Del(ctx, HomeKey(userID), UserKey(userID)).Err()
}

// Page 合併多個 key，回傳早於 beforeID（0 表示不限）的最新 limit 則貼文 ID（去重、由新到舊）。
func (s *Store) Page(ctx context.Context, keys []string, beforeID int64, limit int64) ([]int64, error) {
	upper := "+"
	if beforeID > 0 {
		upper = "(" + member(beforeID)
	}
	p := s.rdb.Pipeline()
	cmds := make([]*redis.StringSliceCmd, len(keys))
	for i, k := range keys {
		// REV 時 go-redis 不交換參數：Start 是上界、Stop 是下界。
		cmds[i] = p.ZRangeArgs(ctx, redis.ZRangeArgs{Key: k, Start: upper, Stop: "-", ByLex: true, Rev: true, Count: limit})
	}
	if _, err := p.Exec(ctx); err != nil && err != redis.Nil {
		return nil, err
	}
	seen := make(map[int64]bool)
	var ids []int64
	for _, c := range cmds {
		for _, m := range c.Val() {
			id, err := strconv.ParseInt(m, 10, 64)
			if err != nil || seen[id] {
				continue
			}
			seen[id] = true
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	slices.Reverse(ids)
	if int64(len(ids)) > limit {
		ids = ids[:limit]
	}
	return ids, nil
}
