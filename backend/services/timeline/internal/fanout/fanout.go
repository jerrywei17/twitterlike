// Package fanout 消費發文、追蹤與帳號事件，維護 Redis 中的首頁 timeline。
//
// 一致性：發文時先寫作者近期貼文，再向 graph 查追蹤者；追蹤時回填作者近期貼文。
// 因此「同時追蹤與發文」時，追蹤者若沒被推送，回填一定讀得到該貼文，不會漏。
package fanout

import (
	"context"
	"fmt"
	"log/slog"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"

	eventsv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/events/v1"
	graphv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/graph/v1"
	"github.com/jerrywei17/twitterlike/backend/libs/consumer"
	"github.com/jerrywei17/twitterlike/backend/services/timeline/internal/rebuild"
	"github.com/jerrywei17/twitterlike/backend/services/timeline/internal/store"
)

const (
	TopicTweetEvents = "tweet.events.v1"
	TopicGraphEvents = "graph.events.v1"
	TopicAuthEvents  = "auth.events.v1"

	followersPageSize = 200 // graph ListFollowers 上限
)

// Graph 是 fanout 需要的 graph 服務 API（graphv1connect.GraphServiceClient 滿足此介面）。
type Graph interface {
	rebuild.Graph
	GetFollowCounts(context.Context, *graphv1.GetFollowCountsRequest) (*graphv1.GetFollowCountsResponse, error)
	ListFollowerIds(context.Context, *graphv1.ListFollowerIdsRequest) (*graphv1.ListFollowerIdsResponse, error)
}

type Config struct {
	// 追蹤者數 >= 此值的作者不推送，由 timeline 讀取時合併。須與 timeline 設定相同。
	CelebrityThreshold int64
	// 追蹤時回填的貼文數。
	BackfillCount int64
}

type Fanout struct {
	store   *store.Store
	graph   Graph
	rebuild *rebuild.Rebuilder
	cfg     Config
}

func New(st *store.Store, graph Graph, rb *rebuild.Rebuilder, cfg Config) *Fanout {
	return &Fanout{store: st, graph: graph, rebuild: rb, cfg: cfg}
}

// TweetCreated 推送新貼文給作者的追蹤者（大帳號除外）。
func (f *Fanout) TweetCreated(ctx context.Context, authorID, tweetID int64) error {
	if err := f.store.AddTweet(ctx, authorID, tweetID); err != nil {
		return fmt.Errorf("add tweet: %w", err)
	}
	counts, err := f.graph.GetFollowCounts(ctx, &graphv1.GetFollowCountsRequest{UserId: authorID})
	if connect.CodeOf(err) == connect.CodeNotFound {
		return nil // graph 還不認識此使用者 → 不可能有追蹤者
	}
	if err != nil {
		return fmt.Errorf("get follow counts: %w", err)
	}
	if counts.GetFollowersCount() >= f.cfg.CelebrityThreshold {
		return nil
	}
	pushed := 0
	for token := ""; ; {
		page, err := f.graph.ListFollowerIds(ctx, &graphv1.ListFollowerIdsRequest{UserId: authorID, PageSize: followersPageSize, PageToken: token})
		if connect.CodeOf(err) == connect.CodeNotFound {
			break // 作者在推送途中被刪除
		}
		if err != nil {
			return fmt.Errorf("list followers: %w", err) // 重試時整批重推，ZADD 冪等
		}
		if err := f.store.PushToHomes(ctx, page.GetUserIds(), tweetID); err != nil {
			return fmt.Errorf("push: %w", err)
		}
		pushed += len(page.GetUserIds())
		if token = page.GetNextPageToken(); token == "" {
			break
		}
	}
	slog.DebugContext(ctx, "fanout", "tweet_id", tweetID, "author_id", authorID, "followers", pushed)
	return nil
}

// Handlers 回傳事件處理函式。所有 Redis 操作都是冪等的，不需要 inbox 去重。
func Handlers(f *Fanout) map[string]consumer.Handler {
	return map[string]consumer.Handler{
		name(&eventsv1.TweetCreated{}): decode(func(ctx context.Context, ev *eventsv1.TweetCreated) error {
			if ev.GetInReplyToTweetId() != 0 {
				return nil // 回覆不進首頁 timeline，只出現在討論串與個人頁面的回覆分頁
			}
			return f.TweetCreated(ctx, ev.GetAuthorId(), ev.GetTweetId())
		}),
		name(&eventsv1.TweetDeleted{}): decode(func(ctx context.Context, ev *eventsv1.TweetDeleted) error {
			return f.store.RemoveTweet(ctx, ev.GetAuthorId(), ev.GetTweetId())
		}),
		// 回填與移除都依賴作者近期貼文，先確保它是完整的（Redis 遺失資料時從 tweet 服務重建）。
		name(&eventsv1.UserFollowed{}): decode(func(ctx context.Context, ev *eventsv1.UserFollowed) error {
			if err := f.rebuild.EnsureUserLists(ctx, ev.GetFolloweeId()); err != nil {
				return err
			}
			return f.store.Backfill(ctx, ev.GetFollowerId(), ev.GetFolloweeId(), f.cfg.BackfillCount)
		}),
		name(&eventsv1.UserUnfollowed{}): decode(func(ctx context.Context, ev *eventsv1.UserUnfollowed) error {
			if err := f.rebuild.EnsureUserLists(ctx, ev.GetFolloweeId()); err != nil {
				return err
			}
			return f.store.RemoveAuthor(ctx, ev.GetFollowerId(), ev.GetFolloweeId())
		}),
		name(&eventsv1.UserDeleted{}): decode(func(ctx context.Context, ev *eventsv1.UserDeleted) error {
			return f.store.DeleteUser(ctx, ev.GetUserId())
		}),
	}
}

func decode[T any, PT interface {
	*T
	proto.Message
}](fn func(context.Context, PT) error) consumer.Handler {
	return func(ctx context.Context, e consumer.Event) error {
		ev := PT(new(T))
		if err := proto.Unmarshal(e.Payload, ev); err != nil {
			return consumer.Permanent(fmt.Errorf("decode %s: %w", e.Type, err))
		}
		return fn(ctx, ev)
	}
}

func name(m proto.Message) string { return string(proto.MessageName(m)) }
