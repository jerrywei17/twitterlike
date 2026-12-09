// Package store 是 timeline 在 Redis 中的資料：每位使用者的首頁 timeline 與每位作者的近期貼文。
//
// 兩者都是只存貼文 ID 的 sorted set。Snowflake ID 超過 2^53，放進 float64 score 會失去精度，
// 因此所有成員 score 皆為 0，成員為 19 位數補零的 ID：字典序即時間順序，以 BYLEX 精確分頁。
//
// 完整標記：從資料來源（tweet、graph）重建過的 set 含有成員 "~"。它在字典序上大於所有數字，
// 不會被裁掉，分頁時也排除在外。沒有標記的 set 可能不完整（例如 Redis 資料遺失後只收到新的推送），
// 讀取前需重建（見 internal/rebuild）。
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

// 即時更新的 pub/sub channel（訊息內容為空，只表示「可能有新貼文」，見 WatchHomeTimeline）：
// HomeChannel 在貼文推入使用者首頁時發布；UserChannel 在作者發文時發布（大帳號不推送，追蹤者訂閱這個）。
func HomeChannel(userID int64) string { return "tl:ev:home:" + strconv.FormatInt(userID, 10) }
func UserChannel(userID int64) string { return "tl:ev:user:" + strconv.FormatInt(userID, 10) }

func member(id int64) string { return fmt.Sprintf("%019d", id) }

const complete = "~"

// 排除完整標記的上界。
const top = "(" + complete

func addTrim(ctx context.Context, p redis.Pipeliner, key string, capacity int64, members ...string) {
	zs := make([]redis.Z, len(members))
	for i, m := range members {
		zs[i] = redis.Z{Member: m}
	}
	p.ZAdd(ctx, key, zs...)
	trimScript.Eval(ctx, p, []string{key}, capacity)
}

// trimScript 只留最新的 ARGV[1] 則貼文；有完整標記時多留一個位置給它（它排在最後，不會被裁掉）。
var trimScript = redis.NewScript(`
local keep = tonumber(ARGV[1])
if redis.call('ZSCORE', KEYS[1], '` + complete + `') then keep = keep + 1 end
return redis.call('ZREMRANGEBYRANK', KEYS[1], 0, -(keep + 1))
`)

// AddTweet 把新貼文寫入作者的近期貼文與作者自己的首頁。
func (s *Store) AddTweet(ctx context.Context, authorID, tweetID int64) error {
	p := s.rdb.Pipeline()
	addTrim(ctx, p, UserKey(authorID), s.userCap, member(tweetID))
	addTrim(ctx, p, HomeKey(authorID), s.homeCap, member(tweetID))
	p.Publish(ctx, UserChannel(authorID), "")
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
		p.Publish(ctx, HomeChannel(u), "")
	}
	_, err := p.Exec(ctx)
	return err
}

// Backfill 把 followee 最近 n 則貼文放進 follower 的首頁（剛追蹤時）。
func (s *Store) Backfill(ctx context.Context, followerID, followeeID int64, n int64) error {
	ms, err := s.rdb.ZRangeArgs(ctx, redis.ZRangeArgs{Key: UserKey(followeeID), Start: top, Stop: "-", ByLex: true, Rev: true, Count: n}).Result()
	if err != nil || len(ms) == 0 {
		return err
	}
	p := s.rdb.Pipeline()
	addTrim(ctx, p, HomeKey(followerID), s.homeCap, ms...)
	p.Publish(ctx, HomeChannel(followerID), "")
	_, err = p.Exec(ctx)
	return err
}

// RemoveAuthor 從 follower 的首頁移除 followee 的貼文（取消追蹤時）。
// 只能移除仍在 followee 近期貼文中的那些；更舊的會隨首頁上限自然淘汰。
func (s *Store) RemoveAuthor(ctx context.Context, followerID, followeeID int64) error {
	ms, err := s.rdb.ZRangeArgs(ctx, redis.ZRangeArgs{Key: UserKey(followeeID), Start: top, Stop: "-", ByLex: true, Rev: true}).Result()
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

// Complete 回傳各 key 是否有完整標記。
func (s *Store) Complete(ctx context.Context, keys ...string) ([]bool, error) {
	p := s.rdb.Pipeline()
	cmds := make([]*redis.FloatCmd, len(keys))
	for i, k := range keys {
		cmds[i] = p.ZScore(ctx, k, complete)
	}
	if _, err := p.Exec(ctx); err != nil && err != redis.Nil {
		return nil, err
	}
	out := make([]bool, len(keys))
	for i, c := range cmds {
		out[i] = c.Err() == nil
	}
	return out, nil
}

// FillHome 以重建結果補齊首頁並標記為完整。與既有內容取聯集（不會蓋掉重建期間的新推送）。
func (s *Store) FillHome(ctx context.Context, userID int64, tweetIDs []int64) error {
	return s.fill(ctx, HomeKey(userID), s.homeCap, tweetIDs)
}

// FillUser 以重建結果補齊作者近期貼文並標記為完整。
func (s *Store) FillUser(ctx context.Context, authorID int64, tweetIDs []int64) error {
	return s.fill(ctx, UserKey(authorID), s.userCap, tweetIDs)
}

func (s *Store) fill(ctx context.Context, key string, capacity int64, ids []int64) error {
	ms := make([]string, 0, len(ids)+1)
	for _, id := range ids {
		ms = append(ms, member(id))
	}
	ms = append(ms, complete)
	p := s.rdb.TxPipeline()
	addTrim(ctx, p, key, capacity, ms...)
	_, err := p.Exec(ctx)
	return err
}

// DeleteUser 刪除使用者的首頁與近期貼文。
func (s *Store) DeleteUser(ctx context.Context, userID int64) error {
	return s.rdb.Del(ctx, HomeKey(userID), UserKey(userID)).Err()
}

// Page 合併多個 key，回傳早於 beforeID（0 表示不限）的最新 limit 則貼文 ID（去重、由新到舊）。
func (s *Store) Page(ctx context.Context, keys []string, beforeID int64, limit int64) ([]int64, error) {
	upper := top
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
