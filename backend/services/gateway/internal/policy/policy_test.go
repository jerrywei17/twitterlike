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
