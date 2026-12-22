//go:build apitest

package apitest

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/jerrywei17/twitterlike/backend/apitest/harness"
	notificationv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/notification/v1"
	timelinev1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/timeline/v1"
	tweetv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/tweet/v1"
)

func TestPostAppearsInFollowerHome(t *testing.T) {
	f := harness.Feature(t, "貼文", "發文出現在追蹤者的首頁")
	var alice, bob *harness.User
	var tweet *tweetv1.Tweet
	f.Step("建立 alice、bob", func(s *harness.S) { alice, bob = s.NewUser("alice"), s.NewUser("bob") })
	f.Step("bob 追蹤 alice", func(s *harness.S) { s.Follow(bob, alice) })
	f.Step("alice 發文", func(s *harness.S) {
		resp, err := s.As(alice).Tweet.CreateTweet(s.Ctx(), &tweetv1.CreateTweetRequest{Text: "hello, followers"})
		s.Must(err, "發文")
		tweet = resp.GetTweet()
	})
	f.Step("貼文出現在 bob 的首頁", func(s *harness.S) {
		s.Eventually(10*time.Second, "貼文出現在 bob 的首頁", func() (bool, string) {
			resp, err := s.As(bob).Timeline.GetHomeTimeline(s.Ctx(), &timelinev1.GetHomeTimelineRequest{PageSize: 20})
			s.Must(err, "讀取首頁")
			return slices.ContainsFunc(resp.GetItems(), func(it *timelinev1.TimelineItem) bool {
				return it.GetTweet().GetId() == tweet.GetId()
			}), fmt.Sprintf("首頁有 %d 則，沒有這則", len(resp.GetItems()))
		})
	})
}

func TestReplyNotifiesAuthor(t *testing.T) {
	f := harness.Feature(t, "貼文", "回覆會通知原作者並出現在回覆串")
	var alice, bob *harness.User
	var original, reply *tweetv1.Tweet
	f.Step("建立 alice、bob", func(s *harness.S) { alice, bob = s.NewUser("alice"), s.NewUser("bob") })
	f.Step("alice 發文", func(s *harness.S) {
		resp, err := s.As(alice).Tweet.CreateTweet(s.Ctx(), &tweetv1.CreateTweetRequest{Text: "有人在嗎？"})
		s.Must(err, "發文")
		original = resp.GetTweet()
	})
	f.Step("bob 回覆", func(s *harness.S) {
		resp, err := s.As(bob).Tweet.CreateTweet(s.Ctx(), &tweetv1.CreateTweetRequest{Text: "在！", InReplyToTweetId: original.GetId()})
		s.Must(err, "回覆")
		reply = resp.GetTweet()
	})
	f.Step("回覆出現在回覆串", func(s *harness.S) {
		resp, err := s.Anon().Tweet.ListReplies(s.Ctx(), &tweetv1.ListRepliesRequest{TweetId: original.GetId(), PageSize: 20})
		s.Must(err, "讀取回覆")
		if !slices.ContainsFunc(resp.GetTweets(), func(t *tweetv1.Tweet) bool { return t.GetId() == reply.GetId() }) {
			s.Fatalf("回覆串中沒有 bob 的回覆（%d 則）", len(resp.GetTweets()))
		}
	})
	f.Step("alice 收到回覆通知", func(s *harness.S) {
		waitNotification(s, alice, notificationv1.NotificationType_NOTIFICATION_TYPE_REPLY, bob)
	})
}

func TestLikeAndRetweetNotifyAuthor(t *testing.T) {
	f := harness.Feature(t, "貼文", "按讚與轉推會更新計數並通知原作者")
	var alice, bob *harness.User
	var tweet *tweetv1.Tweet
	f.Step("建立 alice、bob", func(s *harness.S) { alice, bob = s.NewUser("alice"), s.NewUser("bob") })
	f.Step("alice 發文", func(s *harness.S) {
		resp, err := s.As(alice).Tweet.CreateTweet(s.Ctx(), &tweetv1.CreateTweetRequest{Text: "按個讚吧"})
		s.Must(err, "發文")
		tweet = resp.GetTweet()
	})
	f.Step("bob 按讚並轉推", func(s *harness.S) {
		_, err := s.As(bob).Tweet.LikeTweet(s.Ctx(), &tweetv1.LikeTweetRequest{TweetId: tweet.GetId()})
		s.Must(err, "按讚")
		_, err = s.As(bob).Tweet.Retweet(s.Ctx(), &tweetv1.RetweetRequest{TweetId: tweet.GetId()})
		s.Must(err, "轉推")
	})
	f.Step("貼文的讚數與轉推數為 1", func(s *harness.S) {
		resp, err := s.As(bob).Tweet.GetTweet(s.Ctx(), &tweetv1.GetTweetRequest{Id: tweet.GetId()})
		s.Must(err, "讀取貼文")
		got := resp.GetTweet()
		if got.GetLikeCount() != 1 || got.GetRetweetCount() != 1 || !got.GetLiked() || !got.GetRetweeted() {
			s.Fatalf("like_count=%d retweet_count=%d liked=%v retweeted=%v", got.GetLikeCount(), got.GetRetweetCount(), got.GetLiked(), got.GetRetweeted())
		}
	})
	f.Step("alice 收到按讚與轉推通知", func(s *harness.S) {
		waitNotification(s, alice, notificationv1.NotificationType_NOTIFICATION_TYPE_LIKE, bob)
		waitNotification(s, alice, notificationv1.NotificationType_NOTIFICATION_TYPE_RETWEET, bob)
	})
}

func TestEditTweetKeepsHistory(t *testing.T) {
	f := harness.Feature(t, "貼文", "編輯貼文並保留編輯紀錄")
	var alice *harness.User
	var tweet *tweetv1.Tweet
	f.Step("建立 alice", func(s *harness.S) { alice = s.NewUser("alice") })
	f.Step("alice 發文", func(s *harness.S) {
		resp, err := s.As(alice).Tweet.CreateTweet(s.Ctx(), &tweetv1.CreateTweetRequest{Text: "有錯字的貼文"})
		s.Must(err, "發文")
		tweet = resp.GetTweet()
	})
	f.Step("編輯貼文", func(s *harness.S) {
		resp, err := s.As(alice).Tweet.EditTweet(s.Ctx(), &tweetv1.EditTweetRequest{TweetId: tweet.GetId(), Text: "沒有錯字的貼文"})
		s.Must(err, "編輯")
		if resp.GetTweet().GetEditCount() != 1 {
			s.Fatalf("edit_count = %d，預期 1", resp.GetTweet().GetEditCount())
		}
	})
	f.Step("讀到的是新內容", func(s *harness.S) {
		resp, err := s.Anon().Tweet.GetTweet(s.Ctx(), &tweetv1.GetTweetRequest{Id: tweet.GetId()})
		s.Must(err, "讀取貼文")
		if resp.GetTweet().GetText() != "沒有錯字的貼文" {
			s.Fatalf("text = %q", resp.GetTweet().GetText())
		}
	})
	f.Step("編輯紀錄有兩個版本", func(s *harness.S) {
		resp, err := s.Anon().Tweet.ListTweetEdits(s.Ctx(), &tweetv1.ListTweetEditsRequest{TweetId: tweet.GetId()})
		s.Must(err, "讀取編輯紀錄")
		if n := len(resp.GetVersions()); n != 2 {
			s.Fatalf("有 %d 個版本，預期 2", n)
		}
	})
}

// waitNotification 等待 u 收到 actor 觸發的 typ 通知。
func waitNotification(s *harness.S, u *harness.User, typ notificationv1.NotificationType, actor *harness.User) {
	s.T().Helper()
	s.Eventually(10*time.Second, u.Name+" 收到 "+typ.String(), func() (bool, string) {
		resp, err := s.As(u).Notification.ListNotifications(s.Ctx(), &notificationv1.ListNotificationsRequest{PageSize: 50})
		s.Must(err, "讀取通知")
		var seen []string
		for _, n := range resp.GetNotifications() {
			if n.GetType() == typ && n.GetActor().GetUserId() == actor.ID {
				return true, ""
			}
			seen = append(seen, n.GetType().String())
		}
		return false, fmt.Sprintf("目前的通知：%v", seen)
	})
}
