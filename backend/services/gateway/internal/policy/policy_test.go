package policy

import (
	"testing"

	"github.com/jerrywei17/twitterlike/backend/gen/twitterlike/dm/v1/dmv1connect"
	"github.com/jerrywei17/twitterlike/backend/gen/twitterlike/graph/v1/graphv1connect"
	"github.com/jerrywei17/twitterlike/backend/gen/twitterlike/list/v1/listv1connect"
	"github.com/jerrywei17/twitterlike/backend/gen/twitterlike/media/v1/mediav1connect"
	"github.com/jerrywei17/twitterlike/backend/gen/twitterlike/tweet/v1/tweetv1connect"
	"github.com/jerrywei17/twitterlike/backend/gen/twitterlike/user/v1/userv1connect"
)

func TestInternalOnlyNotExposed(t *testing.T) {
	for _, p := range []string{
		tweetv1connect.TweetServiceBatchGetTweetsProcedure,
		tweetv1connect.TweetServiceBatchListRecentTweetIdsProcedure,
		graphv1connect.GraphServiceListPopularFollowingProcedure,
		graphv1connect.GraphServiceFilterHiddenUsersProcedure,
		listv1connect.ListServiceBatchGetListsProcedure,
		userv1connect.UserServiceBatchGetProfilesByHandleProcedure,
		mediav1connect.MediaServiceGetMediaProcedure,
		mediav1connect.MediaServiceBatchGetMediaProcedure,
		dmv1connect.DirectMessageServiceGetDirectMessageProcedure,
		tweetv1connect.TweetServiceRemoveTweetProcedure,
	} {
		if _, ok := Routes()[p]; ok {
			t.Errorf("%s must not be exposed through the gateway", p)
		}
	}
}

func TestStreamsAreRoutes(t *testing.T) {
	for p := range Streams() {
		if _, ok := Routes()[p]; !ok {
			t.Errorf("stream %s is not an exposed route", p)
		}
	}
}

func TestRoutesComplete(t *testing.T) {
	for p, r := range Routes() {
		if r.Upstream == "" || r.Rate == "" {
			t.Errorf("%s: incomplete route %+v", p, r)
		}
	}
}

// 寫入操作必須要求已驗證 email（未驗證帳號只能讀）。
func TestWritesRequireVerifiedEmail(t *testing.T) {
	for p, r := range Routes() {
		if (r.Rate == RateWrite || r.Rate == RateTyping) && r.Access < Verified {
			t.Errorf("%s: write route must use Verified (or Admin) access, got %v", p, r.Access)
		}
	}
}
