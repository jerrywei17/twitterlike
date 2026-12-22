//go:build apitest

package apitest

import (
	"testing"

	"github.com/jerrywei17/twitterlike/backend/apitest/harness"
	notificationv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/notification/v1"
	userv1 "github.com/jerrywei17/twitterlike/backend/gen/twitterlike/user/v1"
)

func TestFollowNotifiesTarget(t *testing.T) {
	f := harness.Feature(t, "追蹤", "追蹤會通知對方")
	var alice, bob *harness.User
	f.Step("建立 alice、bob", func(s *harness.S) { alice, bob = s.NewUser("alice"), s.NewUser("bob") })
	f.Step("bob 追蹤 alice", func(s *harness.S) { s.Follow(bob, alice) })
	f.Step("alice 收到追蹤通知", func(s *harness.S) {
		waitNotification(s, alice, notificationv1.NotificationType_NOTIFICATION_TYPE_FOLLOW, bob)
	})
	f.Step("bob 看得到 alice 的個人檔案", func(s *harness.S) {
		resp, err := s.As(bob).User.GetProfile(s.Ctx(), &userv1.GetProfileRequest{UserId: alice.ID})
		s.Must(err, "讀取個人檔案")
		if resp.GetProfile().GetUserId() != alice.ID {
			s.Fatalf("user_id = %d", resp.GetProfile().GetUserId())
		}
	})
}
