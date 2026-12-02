package policy

import (
	"testing"

	"github.com/twitterlike/backend/gen/twitterlike/tweet/v1/tweetv1connect"
)

func TestInternalOnlyNotExposed(t *testing.T) {
	if _, ok := Routes()[tweetv1connect.TweetServiceBatchGetTweetsProcedure]; ok {
		t.Fatal("BatchGetTweets must not be exposed through the gateway")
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
		if r.Rate == RateWrite && r.Access != Verified {
			t.Errorf("%s: write route must use Verified access, got %v", p, r.Access)
		}
	}
}
