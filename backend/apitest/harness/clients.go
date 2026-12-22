package harness

import (
	"context"

	"connectrpc.com/connect"

	"github.com/jerrywei17/twitterlike/backend/gen/twitterlike/auth/v1/authv1connect"
	"github.com/jerrywei17/twitterlike/backend/gen/twitterlike/graph/v1/graphv1connect"
	"github.com/jerrywei17/twitterlike/backend/gen/twitterlike/notification/v1/notificationv1connect"
	"github.com/jerrywei17/twitterlike/backend/gen/twitterlike/timeline/v1/timelinev1connect"
	"github.com/jerrywei17/twitterlike/backend/gen/twitterlike/tweet/v1/tweetv1connect"
	"github.com/jerrywei17/twitterlike/backend/gen/twitterlike/user/v1/userv1connect"
)

// Clients 是經 gateway 的 API client；每個呼叫帶上步驟的 traceparent，以及使用者的 access token（如果有）。
type Clients struct {
	Auth         authv1connect.AuthServiceClient
	Tweet        tweetv1connect.TweetServiceClient
	Graph        graphv1connect.GraphServiceClient
	Timeline     timelinev1connect.TimelineServiceClient
	Notification notificationv1connect.NotificationServiceClient
	User         userv1connect.UserServiceClient
}

// As 回傳以 u 的身分呼叫的 client。
func (s *S) As(u *User) *Clients { return newClients(u.Token) }

// Anon 回傳未登入的 client。
func (s *S) Anon() *Clients { return newClients("") }

func newClients(token string) *Clients {
	base := envOr(EnvGateway, "http://localhost:8080")
	opt := connect.WithInterceptors(connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			if s, ok := ctx.Value(stepKey{}).(*S); ok {
				req.Header().Set("traceparent", s.traceparent())
			}
			if token != "" {
				req.Header().Set("Authorization", "Bearer "+token)
			}
			return next(ctx, req)
		}
	}))
	return &Clients{
		Auth:         authv1connect.NewAuthServiceClient(httpClient, base, opt),
		Tweet:        tweetv1connect.NewTweetServiceClient(httpClient, base, opt),
		Graph:        graphv1connect.NewGraphServiceClient(httpClient, base, opt),
		Timeline:     timelinev1connect.NewTimelineServiceClient(httpClient, base, opt),
		Notification: notificationv1connect.NewNotificationServiceClient(httpClient, base, opt),
		User:         userv1connect.NewUserServiceClient(httpClient, base, opt),
	}
}
